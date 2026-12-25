'use strict';

const fs = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');
const { randomUUID } = require('node:crypto');
const { createRequire } = require('node:module');

const size = { width:960, height:640 };
const idleMs = 1500;
const handoffProbeMs = 750; // Inside selectedChromePage's one-second socket deadline.
// Polling says the viewer is active, not that the screencast is still delivering.
const streamSilenceMs = 4000;
const renewalWaitMs = 350;

function pageLocation(entry) {
  if (!entry) return {};
  const url = new URL(entry.page.url());
  if (url.username || url.password || url.host.length > 255 || url.pathname.length > 1024 ||
      url.pathname.startsWith('//')) return {};
  return {origin:url.origin, page:url.pathname};
}

class ChromePreview {
  constructor() {
    this.session = randomUUID();
    this.pages = new Map();
    this.generation = 0;
    this.busy = false;
    this.watching = false;
  }

  add(page, tab) {
    if (this.pages.has(page)) return;
    const entry = { page, tab, identity:randomUUID(), document:++this.generation };
    this.pages.set(page, entry);
    page.on('framenavigated', frame => {
      if (frame === page.mainFrame()) entry.document = ++this.generation;
    });
    const remove = () => this.pages.delete(page);
    page.once('close', remove);
    page.once('crash', remove);
  }

  current() {
    let selected;
    for (const entry of this.pages.values()) {
      if (entry.page.isClosed() || !entry.tab.isCurrentTab()) continue;
      if (selected) return undefined;
      selected = entry;
    }
    // The extension owns consent and tab membership. Restrict the preview
    // further to web content (never a browser/extension consent page).
    if (!selected || !/^https?:\/\//i.test(selected.page.url())) return undefined;
    return selected;
  }

  status(entry = this.current()) {
    return {kind:'chrome', state:'active', session:this.session, epoch:0, ...pageLocation(entry)};
  }

  async handoffTarget() {
    const entry = this.current();
    if (!entry || entry.probing) return {page:''};
    const document = entry.document;
    // The extension can report a selected, open Page until detach arrives.
    // Require a round trip on that exact target, without reading its contents.
    // A timeout must not let subsequent requests pile up on a hung renderer.
    entry.probing = true;
    let timer;
    try {
      const probe = entry.page.evaluate('1').finally(() => { entry.probing = false; });
      const timeout = new Promise(resolve => { timer = setTimeout(resolve, handoffProbeMs); });
      if (await Promise.race([probe, timeout]) !== 1 ||
          this.current() !== entry || entry.document !== document) return {page:''};
      const location = pageLocation(entry);
      return {page:entry.identity, origin:location.origin, path:location.page};
    } catch {
      return {page:''};
    } finally {
      clearTimeout(timer);
    }
  }

  async stopStream() {
    const stream = this.stream;
    this.stream = undefined;
    if (!stream) return;
    stream.frame = undefined;
    await stream.actions?.dispose().catch(() => {});
    await stream.video?.dispose().catch(() => {});
  }

  async expire() {
    this.watching = false;
    this.stream?.notify?.();
    if (this.busy) return;
    this.busy = true;
    try { await this.stopStream(); }
    finally { this.busy = false; }
  }

  async startStream(entry) {
    const stream = { entry, document:entry.document, lastDelivery:performance.now() };
    this.stream = stream;
    try {
      stream.video = await entry.page.screencast.start({
        size, quality:55, fps:5,
        onFrame:({data, viewportWidth, viewportHeight}) => {
          if (!this.watching || this.stream !== stream || this.current() !== entry || stream.document !== entry.document) return;
          stream.frame = undefined;
          if (!Buffer.isBuffer(data) || !data.length || data.length > 1024 * 1024 ||
              !Number.isSafeInteger(viewportWidth) || !Number.isSafeInteger(viewportHeight) || viewportWidth < 1 || viewportHeight < 1) return;
          const scale = Math.min(1, size.width / viewportWidth, size.height / viewportHeight);
          stream.frame = {width:Math.max(1, Math.round(viewportWidth * scale)), height:Math.max(1, Math.round(viewportHeight * scale)), data};
          stream.lastDelivery = performance.now();
          stream.notify?.();
        },
      });
      if (!this.watching || this.current() !== entry || stream.document !== entry.document) return;
      stream.actions = await entry.page.screencast.showActions({
        cursor:'pointer', duration:750, style:{title:'display:none', highlight:'outline:2px solid #559eff'},
      }).catch(() => undefined);
    } catch {
      await this.stopStream();
      throw new Error('Preview unavailable');
    }
  }

  async request({action, binding}) {
    if (action === 'status') return this.status();
    if (action === 'current-page') return this.handoffTarget();
    if (action !== 'preview' || binding?.session !== this.session || binding.epoch !== 0 || this.busy) throw new Error('Invalid preview request');
    this.busy = true;
    this.watching = true;
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.expire(), idleMs);
    this.timer.unref();
    try {
      const entry = this.current();
      const document = entry?.document;
      const sameTarget = entry && this.stream?.entry === entry && this.stream.document === document;
      const renew = sameTarget && performance.now() - this.stream.lastDelivery >= streamSilenceMs;
      if (!sameTarget || renew) {
        await this.stopStream();
        if (!this.watching || !entry || this.current() !== entry || entry.document !== document) throw new Error('No shared tab');
        await this.startStream(entry);
      }
      const stream = this.stream;
      // A static page can also be silent. Let its replacement deliver the
      // initial frame in this poll so the viewer need not flash unavailable.
      if (renew && this.watching && !stream.frame) {
        let timeout;
        await new Promise(resolve => {
          stream.notify = resolve;
          timeout = setTimeout(resolve, renewalWaitMs);
        });
        clearTimeout(timeout);
        stream.notify = undefined;
      }
      if (this.current() !== entry || stream.document !== entry.document) {
        await this.stopStream();
        throw new Error('Waiting for frame');
      }
      if (!this.watching || !stream.frame) throw new Error('Waiting for frame');
      const {width, height, data} = stream.frame;
      return {...this.status(entry), document:stream.document, width, height, jpeg:data.toString('base64'), marker:null};
    } finally {
      if (!this.watching) await this.stopStream();
      this.busy = false;
    }
  }
}

async function listen(directory, preview) {
  if (!path.isAbsolute(directory)) throw new Error('Invalid preview directory');
  const stat = await fs.lstat(directory);
  if (!stat.isDirectory() || stat.uid !== process.getuid() || (stat.mode & 0o077)) throw new Error('Invalid preview directory');
  const socketPath = path.join(directory, 'browser-use.sock');
  const server = net.createServer({allowHalfOpen:true}, socket => {
    let input = '';
    socket.on('error', () => socket.destroy());
    socket.setTimeout(3000, () => socket.destroy());
    socket.setEncoding('utf8');
    socket.on('data', chunk => {
      if (Buffer.byteLength(input) + Buffer.byteLength(chunk) > 512) return socket.destroy();
      input += chunk;
    });
    socket.once('end', async () => {
      if (socket.destroyed) return;
      try { socket.end(JSON.stringify(await preview.request(JSON.parse(input)))); }
      catch { socket.end('{"error":"Preview unavailable"}'); }
    });
  });
  server.maxConnections = 8;
  await new Promise((resolve, reject) => { server.once('error', reject); server.listen(socketPath, resolve); });
  try { await fs.chmod(socketPath, 0o600); }
  catch (error) { server.close(); throw error; }
  server.unref();
}

let endpoint;
// --init-page runs in the pinned Playwright MCP process. Resolve Tab from
// that installation: Tab.forPage uses an installation-local symbol.
async function init({page}) {
  try {
    const {Tab} = createRequire(process.argv[1])('playwright-core/lib/coreBundle').tools;
    const tab = Tab.forPage(page);
    if (!tab) return;
    if (!endpoint) {
      const preview = new ChromePreview();
      endpoint = listen(process.env.YHC_CHROME_PREVIEW_DIR, preview).then(() => preview);
    }
    (await endpoint).add(page, tab);
  } catch {
    // Optional viewing must not break the extension's model tools.
  }
}

module.exports = {default:init, ChromePreview};
