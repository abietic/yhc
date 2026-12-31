'use strict';
// The native helper is deliberately the only process that talks to macOS AX.
// This process owns the model-facing freshness token and the private control
// socket used by the floating preview/takeover UI.
const crypto = require('node:crypto');
const fsp = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');
const { spawn } = require('node:child_process');
const { Server, StdioServerTransport, CallToolRequestSchema, ListToolsRequestSchema } = require('playwright-core/lib/utilsBundle');
const { attachHelper, callHelper, cancelled, privateSocket, toolError } = require('./sidecar.cjs');
const MAX_TEXT_BYTES = 4096;
const MAX_CONTROL_BYTES = 512;
const MAX_CHILD_LINE_BYTES = 2 * 1024 * 1024;
const MAX_MODEL_QUEUE = 8;
const MAX_ELEMENTS = 128;
const MAX_FRAME_BYTES = 1024 * 1024;
const nativeActions = new Set(['press', 'type_text', 'scroll:up', 'scroll:down', 'scroll:left', 'scroll:right', 'press_key:Enter', 'press_key:Escape']);
const REQUEST_TIMEOUT_MS = 5000;
const SHUTDOWN_TIMEOUT_MS = 1000;

function option(argv, name) { const index = argv.indexOf(name); return index < 0 ? undefined : argv[index + 1]; }

function validWindow(value) { return typeof value === 'string' && /^[1-9][0-9]{0,9}:[1-9][0-9]{0,12}:[1-9][0-9]{0,18}$/.test(value); }

function safeText(value) { return typeof value === 'string' && Buffer.byteLength(value, 'utf8') > 0 && Buffer.byteLength(value, 'utf8') <= MAX_TEXT_BYTES; }

function ref(value) { return typeof value === 'string' && /^[A-Za-z0-9._:-]{1,128}$/.test(value); }

function revision(value) { return typeof value === 'string' && /^[A-Za-z0-9._:-]{1,128}$/.test(value); }

function binding(value) { return value && typeof value === 'object' && /^[a-zA-Z0-9-]{1,64}$/.test(value.session) && Number.isSafeInteger(value.epoch) && value.epoch >= 0; }

const helperErrors = new Map([
  ['window', 'The approved window is unavailable.'],
  ['access', 'Accessibility permission is unavailable.'],
  ['screen', 'Screen recording permission is unavailable.'],
  ['sensitive', 'The approved window contains sensitive input.'],
  ['unsupported', 'The requested window operation is unsupported.'],
  ['invalid', 'The window request is invalid.'],
  ['stale', 'Observe the window again before acting.'],
]);
function publicError(error) {
  if (error?.code === 'unknown')
    return new Error('Action outcome unknown. Observe before another action.');
  if (error?.code === 'cancelled')
    return new Error('Window operation was cancelled.');
  return new Error(helperErrors.get(error?.code) ?? 'Computer window is unavailable.');
}

class ComputerSession {
  constructor(helper, window, controlDir, options = {}) {
    this.helper = helper;
    this.window = window;
    this.controlDir = controlDir;
    this.spawn = options.spawn || spawn;
    this.helperArgs = options.helperArgs;
    this.session = crypto.randomUUID();
    this.closed = false;
    this.stopping = undefined;
    this.childID = 0;
    this.pending = new Map();
    this.childTail = Promise.resolve();
    this.modelTail = Promise.resolve();
    this.observation = undefined;
    this.previewBusy = false;
    this.controlClients = new Set();
    this.queuedModel = 0;
    this.mcpServer = undefined;
  }
  async start() {
    try {
      if (!path.isAbsolute(this.helper) || !validWindow(this.window))
        throw new Error('Computer helper unavailable.');
      await fsp.mkdir(this.controlDir, { recursive: true, mode: 0o700 });
      this.socketPath = await privateSocket(this.controlDir);
      try {
        await fsp.lstat(this.socketPath);
        throw new Error('control socket already exists');
      } catch (error) {
        if (error.code !== 'ENOENT')
          throw error;
      }
      attachHelper(this, this.helperArgs || ['--window', this.window], {
        maxLineBytes: MAX_CHILD_LINE_BYTES,
        rejectionCode: code => helperErrors.has(code) ? code : 'unavailable',
      });
      await this.callHelper('bind');
      this.control = net.createServer({ allowHalfOpen: true }, socket => this.handleControl(socket));
      await new Promise((resolve, reject) => { this.control.once('error', reject); this.control.listen(this.socketPath, resolve); });
      await fsp.chmod(this.socketPath, 0o600);
    } catch (error) {
      await this.stop();
      throw error;
    }
  }
  status() { if (this.closed)
    throw new Error('session closed'); return { kind: 'computer', state: 'active', session: this.session, epoch: 0 }; }
  valid(owner) { return binding(owner) && owner.session === this.session && owner.epoch === 0; }
  callHelper(action, extra = {}, options = {}) { return callHelper(this, action, extra, options, { maxRequestBytes: MAX_TEXT_BYTES * 6 + 1024, timeoutMs: REQUEST_TIMEOUT_MS }); }
  enqueueModel(operation, signal) {
    if (this.closed)
      return Promise.reject(new Error('Window is disconnected.'));
    if (cancelled(signal))
      return Promise.reject(Object.assign(new Error('cancelled'), { code: 'cancelled' }));
    if (this.queuedModel >= MAX_MODEL_QUEUE)
      return Promise.reject(Object.assign(new Error('queue full'), { code: 'stale' }));
    this.queuedModel++;
    const result = this.modelTail.then(async () => {
      if (cancelled(signal))
        throw Object.assign(new Error('cancelled'), { code: 'cancelled' });
      if (this.closed)
        throw Object.assign(new Error('stale'), { code: 'stale' });
      return operation();
    }).finally(() => { this.queuedModel--; });
    this.modelTail = result.catch(() => { });
    return result;
  }
  validateObservation(value) {
    if (!revision(value?.revision) || !Array.isArray(value.elements) || value.elements.length > MAX_ELEMENTS)
      return undefined;
    const elements = new Map();
    for (const element of value.elements) {
      if (!element || !ref(element.ref) || typeof element.role !== 'string' || element.role.length < 1 || element.role.length > 96 ||
        !Array.isArray(element.actions) || element.actions.length > 16 || elements.has(element.ref) ||
        (element.label !== undefined && (!safeText(element.label) || Buffer.byteLength(element.label, 'utf8') > 512)) ||
        (element.value !== undefined && (!safeText(element.value) || Buffer.byteLength(element.value, 'utf8') > 512)) ||
        !element.actions.every(action => nativeActions.has(action)))
        return undefined;
      elements.set(element.ref, new Set(element.actions));
    }
    return { revision: value.revision, elements: value.elements, allowed: elements,
      ...(revision(value.readbackReceipt) && {readbackReceipt: value.readbackReceipt}) };
  }
  async observe(signal) {
    return this.enqueueModel(async () => {
      this.observation = undefined;
      const observed = this.validateObservation(await this.callHelper('observe', {}, { signal }));
      if (!observed || cancelled(signal) || this.closed)
        throw Object.assign(new Error('stale'), { code: 'stale' });
      this.observation = { modelRevision: crypto.randomUUID(), ...observed };
      return { revision: this.observation.modelRevision, elements: observed.elements,
        ...(observed.readbackReceipt && {readbackReceipt: observed.readbackReceipt}) };
    }, signal);
  }
  async act(action, request, signal) {
    return this.enqueueModel(async () => {
      const observed = this.observation;
      const verb = action === 'scroll' ? 'scroll:' + request.direction : action === 'press_key' ? 'press_key:' + request.key : action;
      if (!observed || observed.modelRevision !== request.revision || !ref(request.ref) || !observed.allowed.get(request.ref)?.has(verb))
        throw Object.assign(new Error('stale'), { code: 'stale' });
      if (action === 'type_text' && !safeText(request.text))
        throw Object.assign(new Error('stale'), { code: 'stale' });
      if (action === 'scroll' && !['up', 'down', 'left', 'right'].includes(request.direction))
        throw Object.assign(new Error('stale'), { code: 'stale' });
      if (action === 'press_key' && !['Enter', 'Escape'].includes(request.key))
        throw Object.assign(new Error('stale'), { code: 'stale' });
      this.observation = undefined;
      let dispatched = false;
      try {
        const value = await this.callHelper(action, { revision: observed.revision, ref: request.ref, ...(action === 'type_text' ? { text: request.text } : {}), ...(action === 'scroll' ? { direction: request.direction } : {}), ...(action === 'press_key' ? { key: request.key } : {}) }, { signal, dispatched: () => { dispatched = true; } });
        if (!value || value.performed !== true || cancelled(signal) || this.closed)
          throw new Error('unknown');
        return { performed: true,
          ...(action === 'type_text' && revision(value.writeReceipt) && {writeReceipt: value.writeReceipt}) };
      } catch (error) {
        // ComputerWindow can report unsupported after attempting an AX write.
        if (helperErrors.has(error.code) && error.code !== 'unsupported') throw error;
        if (dispatched)
          throw Object.assign(new Error('unknown'), { code: 'unknown' });
        throw error;
      }
    }, signal);
  }
  async screenshot(owner, signal) {
    if (!this.valid(owner) || this.closed)
      throw Object.assign(new Error('stale'), { code: 'stale' });
    const value = await this.callHelper('frame', {}, {signal});
    if (!this.valid(owner) || this.closed || !Number.isInteger(value?.width) || !Number.isInteger(value?.height) || value.width < 1 || value.height < 1 || value.width > 2048 || value.height > 1536 || typeof value.jpeg !== 'string' || !/^[a-zA-Z0-9+/]+={0,2}$/.test(value.jpeg) || Buffer.byteLength(value.jpeg, 'base64') > MAX_FRAME_BYTES)
      throw Object.assign(new Error('stale'), { code: 'stale' });
    return { width: value.width, height: value.height, jpeg: value.jpeg };
  }
  async previewFrame(owner) {
    if (this.previewBusy)
      throw Object.assign(new Error('stale'), { code: 'stale' });
    this.previewBusy = true;
    try {
      return await this.screenshot(owner);
    } finally {
      this.previewBusy = false;
    }
  }
  async modelScreenshot(signal) {
    return this.enqueueModel(async () => {
      const shot = await this.screenshot(this.status(), signal);
      if (cancelled(signal))
        throw Object.assign(new Error('cancelled'), { code: 'cancelled' });
      return shot;
    }, signal);
  }
  handleControl(socket) {
    if (this.closed || this.controlClients.size >= 8)
      return socket.destroy();
    this.controlClients.add(socket);
    socket.once('close', () => this.controlClients.delete(socket));
    let input = '';
    let bytes = 0;
    socket.setEncoding('utf8');
    socket.setTimeout(REQUEST_TIMEOUT_MS, () => socket.destroy());
    socket.on('error', () => socket.destroy());
    socket.on('data', data => {
      bytes += Buffer.byteLength(data);
      if (bytes > MAX_CONTROL_BYTES) return socket.destroy();
      input += data;
    });
    socket.once('end', () => {
      if (socket.destroyed)
        return;
      let request;
      try {
        request = JSON.parse(input);
      } catch {
        socket.end(JSON.stringify({ error: 'request rejected' }));
        return;
      }
      const operation = request?.action === 'preview'
        ? this.previewFrame(request.binding).then(value => ({ ...this.status(), document: 0, ...value, marker: null }))
        : request?.action === 'status' ? Promise.resolve(this.status()) : Promise.reject(new Error('invalid'));
      operation.then(value => socket.end(JSON.stringify(value))).catch(() => socket.end(JSON.stringify({ error: 'request rejected' })));
    });
  }
  async stop() {
    if (this.stopping)
      return this.stopping;
    this.stopping = (async () => {
      this.closed = true;
      this.observation = undefined;
      for (const pending of this.pending.values()) {
        clearTimeout(pending.timer);
        pending.reject(new Error('helper unavailable'));
      }
      this.pending.clear();
      for (const socket of this.controlClients)
        socket.destroy();
      if (this.control?.listening)
        await new Promise(resolve => this.control.close(resolve));
      if (this.mcpServer)
        await this.mcpServer.close().catch(() => { });
      if (!this.child || this.child.exitCode !== null)
        return;
      const exited = new Promise(resolve => this.child.once('exit', resolve));
      this.child.stdin.end();
      const graceful = await Promise.race([exited.then(() => true), new Promise(resolve => setTimeout(() => resolve(false), SHUTDOWN_TIMEOUT_MS))]);
      if (!graceful)
        this.child.kill('SIGTERM');
    })();
    return this.stopping;
  }
}

function response(value) { return { content: [{ type: 'text', text: JSON.stringify(value) }] }; }


async function serve(argv) {
  const helper = option(argv, '--helper');
  const window = option(argv, '--window');
  const controlDir = option(argv, '--control-dir');
  if (!helper || !window || !controlDir)
    throw new Error('serve requires helper, window, and control directory');
  const session = new ComputerSession(helper, window, controlDir);
  await session.start();
  const server = new Server({ name: 'yhc-computer', version: '0.1.0' }, { capabilities: { tools: {} } });
  session.mcpServer = server;
  server.setRequestHandler(ListToolsRequestSchema, async () => ({ tools: [
      { name: 'observe', description: 'Read accessible text, controls and their current values in the shared window. For a readback, report the requested control’s observed value. Use its revision and ref for one action when a change is needed.', inputSchema: { type: 'object', properties: {}, additionalProperties: false }, annotations: { readOnlyHint: true } },
      { name: 'press', description: 'Press an element from the most recent observation.', inputSchema: { type: 'object', properties: { revision: { type: 'string' }, ref: { type: 'string' } }, required: ['revision', 'ref'], additionalProperties: false } },
      { name: 'type_text', description: 'Replace the value of an observed editable field. To confirm the edit, call observe again and read its current value in the elements array.', inputSchema: { type: 'object', properties: { revision: { type: 'string' }, ref: { type: 'string' }, text: { type: 'string' } }, required: ['revision', 'ref', 'text'], additionalProperties: false } },
      { name: 'scroll', description: 'Scroll an observed scrollable element.', inputSchema: { type: 'object', properties: { revision: { type: 'string' }, ref: { type: 'string' }, direction: { type: 'string', enum: ['up', 'down', 'left', 'right'] } }, required: ['revision', 'ref', 'direction'], additionalProperties: false } },
      { name: 'press_key', description: 'Activate this control’s Enter or Escape action when the user asks to submit or cancel. This can change or close the window.', inputSchema: { type: 'object', properties: { revision: { type: 'string' }, ref: { type: 'string' }, key: { type: 'string', enum: ['Enter', 'Escape'] } }, required: ['revision', 'ref', 'key'], additionalProperties: false } },
      { name: 'screenshot', description: 'Capture pixels of the approved window for visual details. For text and field values, use observe. Reading screenshot pixels requires an image-capable model.', inputSchema: { type: 'object', properties: {}, additionalProperties: false }, annotations: { readOnlyHint: true } },
    ] }));
  server.setRequestHandler(CallToolRequestSchema, async (request, { signal }) => {
    try {
      const args = request.params.arguments || {};
      if (request.params.name === 'observe' && Object.keys(args).length === 0)
        return response(await session.observe(signal));
      if (['press', 'type_text', 'scroll', 'press_key'].includes(request.params.name))
        return response(await session.act(request.params.name, args, signal));
      if (request.params.name === 'screenshot' && Object.keys(args).length === 0) {
        const shot = await session.modelScreenshot(signal);
        return { content: [
          { type: 'image', data: shot.jpeg, mimeType: 'image/jpeg' },
          { type: 'text', text: 'For text, use the shared window’s observe result and read the control’s value in elements. Observe again after an edit. A matching field value verifies the edit. Keep window access within the shared window tools.' },
        ] };
      }
      throw new Error('invalid');
    } catch (error) {
      return toolError(error, publicError);
    }
  });
  let stopped = false;
  const stop = async () => {
    if (stopped) return;
    stopped = true;
    await session.stop();
    process.exit(0);
  };
  process.once('SIGINT', stop);
  process.once('SIGTERM', stop);
  process.stdin.once('end', stop);
  const transport = new StdioServerTransport();
  transport.onclose = () => { void stop(); };
  await server.connect(transport);
}
if (require.main === module)
  serve(process.argv.slice(2)).catch(() => { process.stderr.write('Computer helper unavailable.\n'); process.exitCode = 1; });
module.exports = { ComputerSession, safeText, validWindow };
