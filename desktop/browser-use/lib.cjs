'use strict';

const crypto = require('node:crypto');
const { fork } = require('node:child_process');
const fsp = require('node:fs/promises');
const http = require('node:http');
const net = require('node:net');
const path = require('node:path');
const { chromium } = require('playwright-core');
const { control, validPreviewInput: validPreviewInputShape, MAX_PREVIEW_INPUT_BYTES } = require('../browser_control.cjs');

const actionableSelector = [
  'button',
  'input',
  'textarea',
  'select',
  'a[href]',
  '[role="button"]',
  '[contenteditable="true"]',
  'canvas',
].join(', ');
const MAX_PREVIEW_BYTES = 1024 * 1024;
const MAX_PREVIEW_INPUTS = 8;
const PREVIEW_CAPTURE_TIMEOUT_MS = 3500;
// The owner launches and closes Chromium with two separate bounded 5s waits.
// Never kill its process group before those waits can call BrowserServer.kill.
const OWNER_TIMEOUT_MS = 12000;
const OWNER_KILL_GRACE_MS = 500;

// Only publish document text and semantic states. Input values, link URLs,
// iframe documents and Chromium node IDs do not belong to this read channel.
const documentRoles = new Set(['main', 'article', 'region', 'dialog', 'heading', 'paragraph',
  'list', 'listitem', 'table', 'grid', 'rowgroup', 'row', 'cell', 'gridcell', 'rowheader',
  'columnheader', 'checkbox', 'radio', 'switch', 'tab', 'tablist', 'tabpanel', 'option',
  'listbox', 'combobox', 'treeitem', 'DisclosureTriangle', 'image', 'link']);
const opaqueRoles = new Set(['Iframe', 'IframePresentational', 'textbox', 'searchbox',
  'spinbutton', 'button', 'InlineTextBox']);

async function readDocumentContent(page) {
  const client = await page.context().newCDPSession(page);
  try {
    const {nodes} = await client.send('Accessibility.getFullAXTree');
    const byId = new Map(nodes.map(node => [node.nodeId, node]));
    const stack = nodes.length ? [{node:nodes[0], depth:0}] : [];
    const lines = [];
    let length = 0;
    while (stack.length) {
      const {node, depth} = stack.pop();
      const role = node.role?.value;
      if (opaqueRoles.has(role)) continue;
      const children = (node.childIds || []).map(id => byId.get(id)).filter(Boolean);
      const text = role === 'StaticText';
      const emit = !node.ignored && (text || documentRoles.has(role));
      let descend = true;
      if (emit) {
        // Chromium supplies names for whole rows by concatenating their cells.
        // Keep the child boundaries and never repeat a descendant control's value.
        const onlyText = children.length === 1 && children[0].role?.value === 'StaticText';
        const semanticName = node.name?.sources?.some(source => !source.superseded && source.value?.value && source.type !== 'contents');
        const name = text || !children.length || semanticName ? node.name?.value : onlyText ? children[0].name?.value : '';
        const states = (node.properties || []).filter(p => ['checked','expanded','selected','pressed'].includes(p.name))
          .map(p => ` [${p.name}=${p.value.value}]`).join('');
        const label = name ? ' ' + JSON.stringify(name) : '';
        const line = '  '.repeat(Math.min(depth, 16)) + '- ' + (text ? 'text' : role) + label + states;
        if (length + line.length + 1 > 8192) {
          lines.push(line.slice(0, Math.max(0, 8192 - length)), '[… truncated]');
          break;
        }
        lines.push(line);
        length += line.length + 1;
        descend = !text && !(onlyText && name === children[0].name?.value);
      }
      if (descend) {
        for (let i = children.length - 1; i >= 0; i--) stack.push({node:children[i], depth:depth + Number(emit)});
      }
    }
    return lines.join('\n');
  } finally {
    await client.detach().catch(() => {});
  }
}

function ownerProcessPath() {
  return path.join(__dirname, 'chromium-owner.cjs');
}

function signalOwner(child, signal) {
  if (!child?.pid) return;
  if (process.platform !== 'win32') {
    try {
      process.kill(-child.pid, signal);
      return;
    } catch (_) {
      // The child may have exited before its process group exists.
    }
  }
  child.kill(signal);
}

function ownerExit(child) {
  return new Promise(resolve => child.once('exit', resolve));
}

function stopOwner(child, nonce, type = 'close') {
  if (!child || child.exitCode !== null || child.signalCode !== null) return Promise.resolve();
  const exited = ownerExit(child);
  let killTimer;
  const timedOut = new Promise(resolve => {
    killTimer = setTimeout(() => {
      signalOwner(child, 'SIGKILL');
      killTimer = setTimeout(resolve, OWNER_KILL_GRACE_MS);
      killTimer.unref?.();
    }, OWNER_TIMEOUT_MS);
    killTimer.unref?.();
  });
  try {
    if (child.connected) child.send({ type, nonce }, () => {});
    else signalOwner(child, 'SIGTERM');
  } catch (_) {
    signalOwner(child, 'SIGTERM');
  }
  return Promise.race([exited, timedOut]).finally(() => clearTimeout(killTimer));
}

function closeWithinTimeout(close) {
  if (!close) return Promise.resolve();
  let timer;
  const timedOut = new Promise(resolve => {
    timer = setTimeout(resolve, OWNER_TIMEOUT_MS);
    timer.unref?.();
  });
  return Promise.race([Promise.resolve().then(close), timedOut]).finally(() => clearTimeout(timer));
}

// The optional dependencies are test-only injection for this internal helper.
// BrowserUseSession always follows the single production path below.
function startChromiumOwner(options, dependencies = {}) {
  const forkProcess = dependencies.fork || fork;
  const connect = dependencies.connect || chromium.connect.bind(chromium);
  const child = forkProcess(dependencies.ownerPath || ownerProcessPath(), [], {
    detached: process.platform !== 'win32',
    stdio: ['ignore', 'ignore', 'ignore', 'ipc'],
  });
  const nonce = crypto.randomUUID();
  let browser;
  let closed;
  let settled = false;
  return new Promise((resolve, reject) => {
    let timer;
    const cleanup = () => {
      clearTimeout(timer);
      child.off('message', onMessage);
      child.off('exit', onExit);
      child.off('error', onError);
    };
    const fail = () => {
      if (settled) return;
      settled = true;
      cleanup();
      void stopOwner(child, nonce, 'kill');
      reject(new Error('isolated browser owner failed to start'));
    };
    const onMessage = message => {
      if (!message || message.nonce !== nonce) return;
      if (message.type === 'ready' && typeof message.endpoint === 'string' && message.endpoint.startsWith('ws://127.0.0.1:')) {
        settled = true;
        cleanup();
        resolve({
          async connect() {
            try {
              browser = await connect(message.endpoint);
              return browser;
            } catch (error) {
              await stopOwner(child, nonce, 'kill');
              throw error;
            }
          },
          close() {
            if (!closed) {
              closed = Promise.allSettled([closeWithinTimeout(() => browser?.close()), stopOwner(child, nonce)]).then(() => {});
            }
            return closed;
          },
        });
      } else if (message.type === 'failed') {
        fail();
      }
    };
    const onExit = () => fail();
    const onError = () => fail();
    child.on('message', onMessage);
    child.once('exit', onExit);
    child.once('error', onError);
    timer = setTimeout(fail, OWNER_TIMEOUT_MS);
    timer.unref?.();
    try {
      child.send({ type: 'start', nonce, options });
    } catch (_) {
      fail();
    }
  });
}

// Runs in the page, both before moving the pointer and after hover handlers run.
function validateCanvasDrag(node, { bounds, startX, startY, endX, endY, generation, steps }) {
  const rect = node.getBoundingClientRect();
  if (rect.left !== bounds.x || rect.top !== bounds.y || rect.width !== bounds.width || rect.height !== bounds.height) {
    return 'canvas moved since observation';
  }
  if (!node.isConnected || (globalThis.__yhcBrowserUseGeneration || 0) !== generation) {
    return 'stale observation';
  }
  for (let i = 0; i <= steps; i++) {
    const x = rect.left + startX + (endX - startX) * i / steps;
    const y = rect.top + startY + (endY - startY) * i / steps;
    if (document.elementFromPoint(x, y) !== node) return 'canvas drag target is covered or outside the viewport';
  }
  return '';
}

function exactLoopbackOrigin(value) {
  const url = new URL(value);
  if (
    url.protocol !== 'http:' ||
    url.hostname !== '127.0.0.1' ||
    !url.port ||
    url.pathname !== '/' ||
    url.search ||
    url.hash ||
    url.username ||
    url.password
  ) {
    throw new Error('origin must be exactly http://127.0.0.1:PORT');
  }
  return url.origin;
}

function safePath(origin, input) {
  if (typeof input !== 'string' || !input.startsWith('/') || input.startsWith('//')) {
    throw new Error('path must be an absolute path below the approved origin');
  }
  const url = new URL(input, origin);
  if (url.origin !== origin || url.username || url.password) {
    throw new Error('path leaves approved origin');
  }
  return url.href;
}

async function createLoopbackProxy(origin) {
  const allowed = new URL(origin);
  const server = http.createServer((request, response) => {
    let target;
    try {
      target = new URL(request.url);
    } catch {
      response.writeHead(400).end();
      return;
    }
    if (
      target.protocol !== 'http:' ||
      target.hostname !== '127.0.0.1' ||
      target.port !== allowed.port
    ) {
      response.writeHead(403).end('blocked by yhc browser-use proxy');
      return;
    }
    const upstream = http.request(
      {
        hostname: '127.0.0.1',
        port: allowed.port,
        path: target.pathname + target.search,
        method: request.method,
        headers: request.headers,
      },
      upstreamResponse => {
        response.writeHead(upstreamResponse.statusCode || 502, upstreamResponse.headers);
        upstreamResponse.pipe(response);
      },
    );
    upstream.on('error', () => {
      if (response.headersSent) response.destroy();
      else response.writeHead(502).end();
    });
    response.once('close', () => upstream.destroy());
    request.pipe(upstream);
  });
  server.on('connect', (_request, socket) => {
    // Node hands off this socket. The peer can disconnect while the denial is being written.
    socket.on('error', () => socket.destroy());
    socket.end('HTTP/1.1 403 Forbidden\r\n\r\n');
  });
  server.on('upgrade', (_request, socket) => socket.destroy());
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  return { server, url: `http://127.0.0.1:${server.address().port}` };
}

function serverClose(server) {
  return server ? new Promise(resolve => server.close(resolve)) : Promise.resolve();
}

class BrowserUseSession {
  constructor(origin, controlDir, options = {}) {
    this.origin = exactLoopbackOrigin(origin);
    this.controlDir = controlDir;
    this.executablePath = options.executablePath;
    this.floatingPreview = options.floatingPreview === true;
    this.session = crypto.randomUUID();
    this.version = 0;
    this.epoch = 0;
    this.document = 0;
    this.controlState = 'active';
    this.closed = false;
    this.observation = null;
    this.tail = Promise.resolve();
    this.pausing = null;
    this.queued = 0;
    this.controlClients = new Set();
    this.previewInFlight = false;
    this.previewMarker = null;
    this.previewMarkerTimer = null;
    this.inputTail = Promise.resolve();
    this.inputQueued = 0;
    this.inputAdmissionClosed = false;
    this.resuming = false;
  }

  async start() {
    try {
      this.proxy = await createLoopbackProxy(this.origin);
      this.browserOwner = await startChromiumOwner({
        headless: this.floatingPreview,
        executablePath: this.executablePath,
        chromiumSandbox: true,
        args: [
          `--proxy-server=${this.proxy.url}`,
          '--proxy-bypass-list=<-loopback>',
          '--disable-background-networking',
          '--disable-component-update',
          '--disable-sync',
          '--no-default-browser-check',
          '--no-first-run',
        ],
      });
      this.browser = await this.browserOwner.connect();
      this.context = await this.browser.newContext({
        acceptDownloads: false,
        serviceWorkers: 'block',
      });
      this.context.setDefaultTimeout(5000);
      await this.context.addInitScript(() => {
        globalThis.__yhcBrowserUseGeneration = 0;
        addEventListener('DOMContentLoaded', () => {
          new MutationObserver(() => {
            globalThis.__yhcBrowserUseGeneration += 1;
          }).observe(document, {
            attributes: true,
            characterData: true,
            childList: true,
            subtree: true,
          });
        }, { once: true });
      });
      this.page = await this.context.newPage();
      this.context.on('download', download => download.cancel().catch(() => {}));
      this.context.on('page', page => {
        if (page !== this.page) page.close().catch(() => {});
      });
      this.page.on('popup', popup => popup.close().catch(() => {}));
      this.page.on('framenavigated', frame => {
        if (frame === this.page.mainFrame()) {
          this.document++;
          this.clearPreviewMarker();
          this.invalidate();
        }
      });
      await this.context.route('**/*', route => {
        try {
          const request = route.request();
          if (new URL(request.url()).origin === this.origin && request.frame().page() === this.page) {
            return route.continue();
          }
        } catch (_) {
          // The request stays blocked.
        }
        return route.abort('blockedbyclient');
      });
      await this.startControl();
      return { session: this.session, version: this.version };
    } catch (error) {
      await this.close();
      throw error;
    }
  }

  async startControl() {
    if (process.platform === 'win32') {
      throw new Error('browser-use pilot does not support Windows control sockets');
    }
    await fsp.mkdir(this.controlDir, { recursive: true, mode: 0o700 });
    const dir = await fsp.lstat(this.controlDir);
    if (!dir.isDirectory() || dir.uid !== process.getuid() || (dir.mode & 0o077)) {
      throw new Error('control directory must be private and owned by this user');
    }
    this.socketPath = path.join(this.controlDir, 'browser-use.sock');
    try {
      await fsp.lstat(this.socketPath);
      throw new Error('browser-use control socket already exists');
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
    this.control = net.createServer({ allowHalfOpen: true }, socket => this.handleControl(socket));
    await new Promise((resolve, reject) => {
      this.control.once('error', reject);
      this.control.listen(this.socketPath, resolve);
    });
    await fsp.chmod(this.socketPath, 0o600);
  }

  handleControl(socket) {
    if (this.closed) {
      socket.destroy();
      return;
    }
    this.controlClients.add(socket);
    socket.once('close', () => this.controlClients.delete(socket));
    const chunks = [];
    let requestBytes = 0;
    socket.setTimeout(5000, () => socket.destroy());
    socket.on('error', () => socket.destroy());
    socket.on('data', data => {
      requestBytes += data.length;
      if (requestBytes > MAX_PREVIEW_INPUT_BYTES) socket.destroy();
      else chunks.push(data);
    });
    socket.on('end', () => {
      if (socket.destroyed || requestBytes > MAX_PREVIEW_INPUT_BYTES) return;
      const command = Buffer.concat(chunks, requestBytes).toString('utf8').trim();
      const legacy = command === 'pause' || command === 'resume';
      let operation;
      let privatePreviewRequest = false;
      if (legacy) operation = this.controlCommand(command, true);
      else {
        try {
          const parsed = JSON.parse(command);
          privatePreviewRequest = ['preview', 'input', 'release'].includes(parsed?.action);
          if (parsed.action === 'preview') operation = requestBytes <= 512
            ? this.previewFrame(parsed.binding) : Promise.reject(new Error('invalid preview request'));
          else if (parsed.action === 'release' && requestBytes <= 512) operation = this.releasePreviewInput(parsed.binding);
          else if (parsed.action === 'input') operation = this.previewInput(parsed.binding, parsed.input);
          else operation = requestBytes <= 512
            ? this.controlCommand(command) : Promise.reject(new Error('invalid control request'));
        } catch {
          operation = Promise.reject(new Error('invalid control request'));
        }
      }
      operation
        .then(result => socket.end(legacy ? result + '\n' : JSON.stringify(result)))
        .catch(error => socket.end(legacy ? 'error: ' + error.message + '\n' : JSON.stringify({ error: privatePreviewRequest ? 'preview request rejected' : error.message })));
    });
  }

  controlStatus() {
    if (this.closed || this.page.isClosed() || !this.browser.isConnected()) throw new Error('session is closed');
    const url = new URL(this.page.url());
    const page = url.origin === this.origin && !url.pathname.startsWith('//') && url.pathname.length <= 512
      ? url.pathname : null;
    return { state: this.controlState, origin: this.origin, page, session: this.session, epoch: this.epoch };
  }

  async controlCommand(input, legacy = false) {
    const { action, binding } = legacy || input === 'status' ? { action: input } : JSON.parse(input);
    const status = this.controlStatus();
    if (action === 'status') return status;
    if (!legacy && (binding?.session !== this.session || binding?.epoch !== this.epoch)) {
      throw new Error('stale control binding');
    }
    if (action === 'pause') {
      if (!legacy && this.controlState !== 'active') throw new Error('session is already paused or pausing');
      if (this.controlState === 'active') {
        this.controlState = 'pausing';
        this.epoch++;
        this.clearPreviewMarker();
        this.invalidate();
        this.pausing = this.tail.then(() => {
          this.controlState = 'paused';
          this.inputAdmissionClosed = false;
          this.pausing = null;
        });
      }
      await this.pausing;
    } else if (action === 'resume') {
      if (this.pausing) throw new Error('pause is still draining');
      if (this.resuming || (this.controlState === 'paused' && this.inputAdmissionClosed)) throw new Error('control transition in progress');
      if (!legacy && this.controlState !== 'paused') throw new Error('session is already active');
      this.resuming = true;
      this.inputAdmissionClosed = true;
      try {
        await this.inputTail;
        if (!legacy && (this.closed || this.controlState !== 'paused')) throw new Error('session is no longer paused');
        this.epoch++;
        this.controlState = 'active';
        this.invalidate();
      } finally {
        this.resuming = false;
      }
    } else {
      throw new Error('invalid control command');
    }
    const updated = this.controlStatus();
    return legacy ? (action === 'pause' ? 'paused' : 'resumed') : updated;
  }

  clearPreviewMarker() {
    if (this.previewMarkerTimer) clearTimeout(this.previewMarkerTimer);
    this.previewMarkerTimer = null;
    this.previewMarker = null;
  }

  setPreviewMarker(marker) {
    this.clearPreviewMarker();
    this.previewMarker = marker;
    this.previewMarkerTimer = setTimeout(() => this.clearPreviewMarker(), 1500);
    this.previewMarkerTimer.unref?.();
  }

  validControlBinding(binding) {
    return binding && binding.session === this.session && binding.epoch === this.epoch;
  }

  validPreviewInput(input) {
    return validPreviewInputShape(input) && input.document === this.document;
  }

  previewViewport() {
    const viewport = this.page.viewportSize();
    if (!Number.isSafeInteger(viewport?.width) || !Number.isSafeInteger(viewport?.height) ||
        viewport.width < 1 || viewport.height < 1 || viewport.width > 4096 || viewport.height > 4096) {
      throw new Error('preview viewport unavailable');
    }
    return viewport;
  }

  previewPointInViewport(input, viewport) {
    return !('x' in input) || (input.x < viewport.width && input.y < viewport.height);
  }

  async previewFrame(binding) {
    if (!this.floatingPreview || this.closed || this.closing || !this.validControlBinding(binding)) throw new Error('preview unavailable');
    if (this.previewInFlight) throw new Error('preview capture is busy');
    this.previewInFlight = true;
    try {
      this.assertTopLevelOrigin();
      const initial = { document: this.document, epoch: this.epoch, state: this.controlState, marker: this.previewMarker };
      if (this.resuming || !['active', 'paused'].includes(initial.state)) throw new Error('preview unavailable');
      const viewport = this.previewViewport();
      // Hiding the caret changes input styles and invalidates the model's observation.
      const jpeg = await this.page.screenshot({ type: 'jpeg', quality: 60, caret: 'initial', timeout: PREVIEW_CAPTURE_TIMEOUT_MS });
      if (jpeg.byteLength > MAX_PREVIEW_BYTES) throw new Error('preview frame exceeds the size limit');
      this.assertTopLevelOrigin();
      if (this.closed || this.closing || this.resuming || this.document !== initial.document || this.epoch !== initial.epoch ||
          this.controlState !== initial.state || !this.validControlBinding(binding)) throw new Error('preview changed');
      return { ...this.controlStatus(), document: initial.document, width: viewport.width, height: viewport.height,
        jpeg: jpeg.toString('base64'), marker: initial.marker };
    } finally {
      this.previewInFlight = false;
    }
  }

  async releasePreviewInput(binding) {
    if (!this.floatingPreview || this.closed || this.closing || this.resuming ||
        this.controlState !== 'paused' || !this.validControlBinding(binding)) throw new Error('preview no longer owns control');
    this.inputAdmissionClosed = true;
    this.epoch++;
    try {
      await this.inputTail;
      return this.controlStatus();
    } finally {
      this.inputAdmissionClosed = false;
    }
  }

  async previewInput(binding, input) {
    if (!this.floatingPreview || this.closed || this.closing || this.inputAdmissionClosed || this.resuming ||
        !this.validControlBinding(binding) || this.controlState !== 'paused') throw new Error('preview input requires paused local control');
    if (!this.validPreviewInput(input) || this.inputQueued >= MAX_PREVIEW_INPUTS) throw new Error('invalid preview input');
    if (!this.previewPointInViewport(input, this.previewViewport())) {
      throw new Error('invalid preview input');
    }
    this.inputQueued++;
    const run = async () => {
      if (!this.validControlBinding(binding) || this.controlState !== 'paused' || !this.validPreviewInput(input)) {
        throw new Error('stale preview input');
      }
      this.assertTopLevelOrigin();
      const viewport = this.previewViewport();
      if (!this.previewPointInViewport(input, viewport)) throw new Error('stale preview input');
      if (input.kind === 'click') await this.page.mouse.click(input.x, input.y);
      else if (input.kind === 'wheel') {
        await this.page.mouse.move(input.x, input.y);
        if (!this.validControlBinding(binding) || this.controlState !== 'paused' ||
            !this.validPreviewInput(input) || !this.previewPointInViewport(input, this.previewViewport())) throw new Error('stale preview input');
        await this.page.mouse.wheel(0, input.deltaY);
      }
      else if (input.kind === 'text') await this.page.keyboard.insertText(input.text);
      else if (input.kind === 'key') await this.page.keyboard.press(input.key);
      this.assertTopLevelOrigin();
      if (!this.validControlBinding(binding) || this.controlState !== 'paused') throw new Error('preview input was interrupted');
      return this.controlStatus();
    };
    const result = this.inputTail.then(run).finally(() => { this.inputQueued--; });
    this.inputTail = result.catch(() => {});
    return result;
  }

  invalidate(keepHandle) {
    this.version += 1;
    if (this.observation) {
      for (const { handle } of this.observation.refs.values()) {
        if (handle !== keepHandle) void handle.dispose().catch(() => {});
      }
    }
    this.observation = null;
  }

  enqueue(fn, signal) {
    if (this.queued >= 16) return Promise.reject(new Error('session queue is full'));
    this.queued++;
    const requestEpoch = this.epoch;
    const next = this.tail.then(() => this.execute(requestEpoch, fn, signal))
      .finally(() => { this.queued--; });
    this.tail = next.catch(() => {});
    return next;
  }

  async execute(requestEpoch, fn, signal) {
    this.ensureLive(requestEpoch, signal);
    let dispatched = false;
    try {
      const result = await fn(requestEpoch, () => { dispatched = true; });
      this.ensureLive(requestEpoch, signal);
      return result;
    } catch (error) {
      if (dispatched) {
        throw new Error('Action outcome unknown. Observe the current state before considering another write.');
      }
      throw error;
    }
  }

  ensureLive(requestEpoch, signal) {
    signal?.throwIfAborted();
    if (this.closed) throw new Error('session is closed');
    if (this.controlState !== 'active') {
      throw new Error(this.controlState === 'pausing'
        ? 'session is pausing for local control'
        : 'session is paused by the local control socket');
    }
    if (requestEpoch !== this.epoch) throw new Error('request was revoked by local control');
  }

  assertTopLevelOrigin() {
    if (new URL(this.page.url()).origin !== this.origin) {
      this.invalidate();
      throw new Error('page left the approved local origin');
    }
  }

  async open(inputPath, signal) {
    return this.enqueue(async () => {
      const target = safePath(this.origin, inputPath);
      const response = await this.page.goto(target, { waitUntil: 'domcontentloaded' });
      if (!response || this.page.url() !== target) {
        this.invalidate();
        throw new Error('navigation did not reach the approved local target');
      }
      this.assertTopLevelOrigin();
      this.invalidate();
      return { session: this.session, version: this.version, url: this.page.url() };
    }, signal);
  }

  async observe(signal) {
    return this.enqueue(async epoch => {
      this.assertTopLevelOrigin();
      this.invalidate();
      const observationVersion = this.version;
      const before = await this.page.evaluate(() => globalThis.__yhcBrowserUseGeneration || 0);
      const controls = this.page.locator(actionableSelector);
      if (await controls.count() > 256) throw new Error('too many controls for this pilot');
      const handles = await controls.elementHandles();
      const elements = [];
      const refs = new Map();
      try {
        for (const handle of handles) {
          const descriptor = await handle.evaluate((node, origin) => {
            if (!(node instanceof HTMLElement) || !(node.offsetWidth || node.offsetHeight)) return null;
            const tag = node.tagName.toLowerCase();
            const inputType = tag === 'input' ? (node.getAttribute('type') || 'text').toLowerCase() : '';
            if (inputType === 'file' || inputType === 'password') return null;
            const href = tag === 'a' ? node.getAttribute('href') : '';
            if (href && new URL(href, origin).origin !== origin) return null;
            const labelledBy = (node.getAttribute('aria-labelledby') || '').trim().split(/\s+/)
              .map(id => node.getRootNode().getElementById(id)?.textContent || '').join(' ').trim();
            return {
              tag,
              role: node.getAttribute('role') || '',
              text: (labelledBy || node.getAttribute('aria-label') || node.innerText ||
                (node.labels && Array.from(node.labels, label => label.innerText).join(' ')) || node.getAttribute('placeholder') || '').trim().slice(0, 160),
              disabled: Boolean(node.disabled),
              ...(node.hasAttribute('aria-expanded') && {expanded:node.getAttribute('aria-expanded') === 'true'}),
              inputType, editable: node.isContentEditable,
              ...(tag === 'canvas' ? {
                canvas: true,
                bounds: (() => {
                  const bounds = node.getBoundingClientRect();
                  return { x: bounds.left, y: bounds.top, width: bounds.width, height: bounds.height };
                })(),
              } : {}),
            };
          }, this.origin);
          if (!descriptor) {
            await handle.dispose();
            continue;
          }
          const ref = `e${elements.length + 1}`;
          elements.push({ ref, ...descriptor });
          refs.set(ref, { handle, descriptor });
        }
        const status = await this.page.locator('output:visible, [role="status"]:visible').evaluateAll(
          nodes => nodes.slice(0, 12).map(node => node.innerText.trim().slice(0, 240)));
        const content = await readDocumentContent(this.page);
        const generation = await this.page.evaluate(() => globalThis.__yhcBrowserUseGeneration || 0);
        this.ensureLive(epoch, signal);
        this.assertTopLevelOrigin();
        if (generation !== before || this.version !== observationVersion) {
          throw new Error('page changed while observing');
        }
        this.observation = { version: this.version, generation, refs };
        return { session: this.session, version: this.version, url: this.page.url(), elements, status, content };
      } catch (error) {
        await Promise.allSettled(handles.map(handle => handle.dispose()));
        throw error;
      }
    }, signal);
  }

  async target(requestEpoch, session, version, ref, action, signal) {
    this.ensureLive(requestEpoch, signal);
    if (session !== this.session || version !== this.version || !this.observation) {
      throw new Error('stale observation');
    }
    this.assertTopLevelOrigin();
    const current = this.observation;
    const generation = await this.page.evaluate(() => globalThis.__yhcBrowserUseGeneration || 0);
    if (current !== this.observation || generation !== current.generation) {
      this.invalidate();
      throw new Error('stale observation');
    }
    const entry = this.observation.refs.get(ref);
    if (!entry || !(await entry.handle.evaluate(node => node.isConnected))) {
      this.invalidate();
      throw new Error('stale element reference');
    }
    if (
      action === 'type' &&
      !['input', 'textarea'].includes(entry.descriptor.tag) &&
      !entry.descriptor.editable
    ) {
      throw new Error('element cannot receive text');
    }
    if (action === 'click' && entry.descriptor.disabled) {
      throw new Error('element is disabled');
    }
    if (action === 'drag' && !entry.descriptor.canvas) {
      throw new Error('element is not a canvas');
    }
    this.ensureLive(requestEpoch, signal);
    if (current !== this.observation) throw new Error('stale observation');
    return entry.handle;
  }

  async click(session, version, ref, signal) {
    return this.enqueue(async (requestEpoch, markDispatched) => {
      const handle = await this.target(requestEpoch, session, version, ref, 'click', signal);
      const observed = this.observation;
      const document = this.document;
      const bounds = this.floatingPreview ? await handle.boundingBox() : null;
      if (this.floatingPreview) {
        if (!bounds) throw new Error('element has no visible bounds');
        await this.target(requestEpoch, session, version, ref, 'click', signal);
        if (this.observation !== observed) throw new Error('stale observation');
      }
      this.ensureLive(requestEpoch, signal);
      this.invalidate(handle);
      markDispatched();
      try { await handle.click(); } finally { await handle.dispose().catch(() => {}); }
      this.assertTopLevelOrigin();
      if (this.floatingPreview && this.document === document) {
        this.ensureLive(requestEpoch, signal);
        this.setPreviewMarker({ kind: 'click', x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 });
      }
      return { session: this.session, version: this.version };
    }, signal);
  }

  async type(session, version, ref, text, signal) {
    return this.enqueue(async (requestEpoch, markDispatched) => {
      if (typeof text !== 'string' || text.length > 4096) {
        throw new Error('text must be at most 4096 characters');
      }
      const handle = await this.target(requestEpoch, session, version, ref, 'type', signal);
      const observed = this.observation;
      const document = this.document;
      const bounds = this.floatingPreview ? await handle.boundingBox() : null;
      if (this.floatingPreview) {
        if (!bounds) throw new Error('element has no visible bounds');
        await this.target(requestEpoch, session, version, ref, 'type', signal);
        if (this.observation !== observed) throw new Error('stale observation');
      }
      this.ensureLive(requestEpoch, signal);
      this.invalidate(handle);
      markDispatched();
      try { await handle.fill(text); } finally { await handle.dispose().catch(() => {}); }
      this.assertTopLevelOrigin();
      if (this.floatingPreview && this.document === document) {
        this.ensureLive(requestEpoch, signal);
        this.setPreviewMarker({ kind: 'type', x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 });
      }
      return { session: this.session, version: this.version };
    }, signal);
  }

  async drag(session, version, ref, startX, startY, endX, endY, signal) {
    return this.enqueue(async (requestEpoch, markDispatched) => {
      const points = [startX, startY, endX, endY];
      if (points.some(point => typeof point !== 'number' || !Number.isFinite(point))) {
        throw new Error('canvas drag coordinates must be finite CSS pixels');
      }
      const handle = await this.target(requestEpoch, session, version, ref, 'drag', signal);
      const observation = this.observation;
      const document = this.document;
      const { bounds } = observation.refs.get(ref).descriptor;
      const inside = (x, y) => x >= 0 && y >= 0 && x < bounds.width && y < bounds.height;
      if (!inside(startX, startY) || !inside(endX, endY)) {
        throw new Error('canvas drag coordinates must stay inside the observed canvas bounds');
      }
      const steps = 8;
      const path = { bounds, startX, startY, endX, endY, generation: observation.generation, steps };
      const invalid = await handle.evaluate(validateCanvasDrag, path);
      this.ensureLive(requestEpoch, signal);
      if (invalid || this.observation !== observation) {
        this.invalidate();
        throw new Error(invalid || 'stale observation');
      }
      this.invalidate(handle);
      markDispatched();
      try {
        await this.page.mouse.move(bounds.x + startX, bounds.y + startY);
        this.ensureLive(requestEpoch, signal);
        const hoverError = await handle.evaluate(validateCanvasDrag, path);
        if (hoverError) throw new Error(hoverError);
        this.ensureLive(requestEpoch, signal);
        try {
          await this.page.mouse.down();
          this.ensureLive(requestEpoch, signal);
          await this.page.mouse.move(bounds.x + endX, bounds.y + endY, { steps });
        } finally {
          // Even an interrupted movement must release the button before takeover.
          try { await this.page.mouse.up(); }
          catch (error) { void this.close().catch(() => {}); throw error; }
        }
      } finally {
        await handle.dispose().catch(() => {});
      }
      this.assertTopLevelOrigin();
      if (this.floatingPreview && this.document === document) {
        this.ensureLive(requestEpoch, signal);
        this.setPreviewMarker({ kind: 'drag', x: bounds.x + endX, y: bounds.y + endY });
      }
      return { session: this.session, version: this.version };
    }, signal);
  }

  async screenshot(signal) {
    return this.enqueue(async () => {
      this.assertTopLevelOrigin();
      const data = await this.page.screenshot({ type: 'png' });
      if (data.byteLength > 5 * 1024 * 1024) throw new Error('PNG exceeds the 5 MiB observation limit');
      return { mimeType: 'image/png', data: data.toString('base64') };
    }, signal);
  }

  close() {
    if (!this.closing) this.closing = this.shutdown();
    return this.closing;
  }

  async shutdown() {
    this.closed = true;
    this.inputAdmissionClosed = true;
    this.epoch += 1;
    this.clearPreviewMarker();
    this.invalidate();
    // net.Server unlinks its own Unix socket. A later unlink could remove a replacement.
    const controlClosed = serverClose(this.control);
    for (const socket of this.controlClients) socket.destroy();
    await this.tail;
    await this.inputTail;
    await Promise.allSettled([
      controlClosed,
      this.browserOwner?.close() || closeWithinTimeout(() => this.browser?.close()),
      serverClose(this.proxy?.server),
    ]);
  }
}

module.exports = { BrowserUseSession, control, createLoopbackProxy, exactLoopbackOrigin, safePath, startChromiumOwner };
