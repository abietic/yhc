'use strict';

const crypto = require('node:crypto');
const fsp = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');
const { spawn } = require('node:child_process');
const { Server, StdioServerTransport, CallToolRequestSchema, ListToolsRequestSchema } = require('playwright-core/lib/utilsBundle');

const MAX_TEXT_BYTES = 4096;
const MAX_CONTROL_BYTES = 512;
const MAX_CHILD_LINE_BYTES = 2 * 1024 * 1024;
const MAX_DOCUMENT_BYTES = 64 * 1024;
const MAX_MODEL_QUEUE = 8;
const MAX_HELPER_REQUEST_BYTES = MAX_TEXT_BYTES * 6 + 512;
const REQUEST_TIMEOUT_MS = 5000;
const SHUTDOWN_TIMEOUT_MS = 1000;

function option(argv, name) {
  const index = argv.indexOf(name);
  return index < 0 ? undefined : argv[index + 1];
}

function publicError(error) {
  if (error?.code === 'unknown') return new Error('Append outcome unknown. Observe before another write.');
  if (error?.code === 'stale') return new Error('Observe the document again before writing.');
  if (error?.code === 'paused') return new Error('Human takeover is active.');
  if (error?.code === 'cancelled') return new Error('Document operation was cancelled.');
  return new Error('TextEdit document is unavailable.');
}

function safeText(value) {
  return typeof value === 'string' && Buffer.byteLength(value, 'utf8') > 0 && Buffer.byteLength(value, 'utf8') <= MAX_TEXT_BYTES;
}

function binding(value) {
  return value && typeof value === 'object' && typeof value.session === 'string' &&
    /^[a-zA-Z0-9-]{1,64}$/.test(value.session) && Number.isSafeInteger(value.epoch) && value.epoch >= 0;
}

function digest(value) {
  return typeof value === 'string' && /^[a-f0-9]{64}$/.test(value);
}

function cancelled(signal) {
  return signal?.aborted === true;
}

async function privateSocket(controlDir) {
  if (!path.isAbsolute(controlDir)) throw new Error('control directory unavailable');
  const info = await fsp.lstat(controlDir);
  if (!info.isDirectory() || info.uid !== process.getuid() || (info.mode & 0o077)) throw new Error('control directory unavailable');
  return path.join(controlDir, 'browser-use.sock');
}

class TextEditSession {
  constructor(helper, document, controlDir, options = {}) {
    this.helper = helper;
    this.document = document;
    this.controlDir = controlDir;
    this.spawn = options.spawn || spawn;
    this.session = crypto.randomUUID();
    this.epoch = 0;
    this.state = 'active';
    this.closed = false;
    this.stopping = undefined;
    this.childID = 0;
    this.pending = new Map();
    this.childTail = Promise.resolve();
    this.modelTail = Promise.resolve();
    this.claim = undefined;
    this.previewBusy = false;
    this.lastAppendAt = 0;
    this.controlClients = new Set();
    this.queuedModel = 0;
    this.mcpServer = undefined;
  }

  async start() {
    try {
      if (!path.isAbsolute(this.helper) || !path.isAbsolute(this.document)) throw new Error('TextEdit helper unavailable.');
      await fsp.mkdir(this.controlDir, { recursive: true, mode: 0o700 });
      this.socketPath = await privateSocket(this.controlDir);
      try { await fsp.lstat(this.socketPath); throw new Error('control socket already exists'); }
      catch (error) { if (error.code !== 'ENOENT') throw error; }
      this.child = this.spawn(this.helper, ['--document', this.document], { stdio: ['pipe', 'pipe', 'ignore'] });
      this.child.once('error', () => this.stop());
      this.child.once('exit', () => this.stop());
      this.child.stdin.once('error', () => this.stop());
      this.child.stdout.setEncoding('utf8');
      let buffered = '';
      this.child.stdout.on('data', chunk => {
        buffered += chunk;
        if (Buffer.byteLength(buffered) > MAX_CHILD_LINE_BYTES) return this.stop();
        for (;;) {
          const newline = buffered.indexOf('\n');
          if (newline < 0) return;
          const line = buffered.slice(0, newline);
          buffered = buffered.slice(newline + 1);
          let reply;
          try { reply = JSON.parse(line); } catch { this.stop(); return; }
          const pending = this.pending.get(reply?.id);
          if (!pending || typeof reply.ok !== 'boolean') { this.stop(); return; }
          this.pending.delete(reply.id);
          clearTimeout(pending.timer);
          reply.ok ? pending.resolve(reply.value) : pending.reject(Object.assign(new Error('helper rejected request'), { code:'stale' }));
        }
      });
      await this.callHelper('bind');
      this.control = net.createServer({ allowHalfOpen:true }, socket => this.handleControl(socket));
      await new Promise((resolve, reject) => { this.control.once('error', reject); this.control.listen(this.socketPath, resolve); });
      await fsp.chmod(this.socketPath, 0o600);
    } catch (error) {
      await this.stop();
      throw error;
    }
  }

  status() {
    if (this.closed) throw new Error('session closed');
    return { kind:'textedit', state:this.state, session:this.session, epoch:this.epoch };
  }

  valid(bindingValue) {
    return binding(bindingValue) && bindingValue.session === this.session && bindingValue.epoch === this.epoch;
  }

  callHelper(action, extra = {}, options = {}) {
    const invoke = () => new Promise((resolve, reject) => {
      if (this.closed || !this.child || this.child.exitCode !== null) return reject(new Error('helper unavailable'));
      if (cancelled(options.signal)) return reject(Object.assign(new Error('cancelled'), { code:'cancelled' }));
      const id = ++this.childID;
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error('helper timed out'));
        void this.stop();
      }, REQUEST_TIMEOUT_MS);
      this.pending.set(id, { resolve, reject, timer });
      const line = JSON.stringify({ id, action, ...extra });
      if (Buffer.byteLength(line) > MAX_HELPER_REQUEST_BYTES) {
        clearTimeout(timer); this.pending.delete(id); reject(new Error('request too large')); return;
      }
      options.dispatched?.();
      try {
        this.child.stdin.write(line + '\n', error => {
          if (!error) return;
          clearTimeout(timer); this.pending.delete(id); reject(error); void this.stop();
        });
      } catch (error) {
        clearTimeout(timer); this.pending.delete(id); reject(error); void this.stop();
      }
    });
    const result = this.childTail.then(invoke);
    this.childTail = result.catch(() => {});
    return result;
  }

  enqueueModel(operation, signal) {
    if (this.closed || this.state !== 'active') return Promise.reject(Object.assign(new Error('paused'), { code:'paused' }));
    if (cancelled(signal)) return Promise.reject(Object.assign(new Error('cancelled'), { code:'cancelled' }));
    if (this.queuedModel >= MAX_MODEL_QUEUE) return Promise.reject(Object.assign(new Error('queue full'), { code:'stale' }));
    this.queuedModel++;
    const epoch = this.epoch;
    const result = this.modelTail.then(async () => {
      if (cancelled(signal)) throw Object.assign(new Error('cancelled'), { code:'cancelled' });
      if (this.closed || this.state !== 'active' || epoch !== this.epoch) throw Object.assign(new Error('stale'), { code:'stale' });
      return operation(epoch, signal);
    }).finally(() => { this.queuedModel--; });
    this.modelTail = result.catch(() => {});
    return result;
  }

  async observe(signal) {
    return this.enqueueModel(async epoch => {
      const value = await this.callHelper('observe', {}, { signal });
      if (cancelled(signal) || epoch !== this.epoch || this.state !== 'active' ||
          typeof value?.text !== 'string' || Buffer.byteLength(value.text, 'utf8') > MAX_DOCUMENT_BYTES || !digest(value.revision)) {
        throw Object.assign(new Error('stale'), { code:'stale' });
      }
      this.claim = { value:crypto.randomUUID(), revision:value.revision, epoch };
      return { text:value.text, revision:this.claim.value };
    });
  }

  async append(revision, text, signal) {
    return this.enqueueModel(async epoch => {
      if (!safeText(text) || !this.claim || this.claim.value !== revision || this.claim.epoch !== epoch) {
        throw Object.assign(new Error('stale'), { code:'stale' });
      }
      const privateRevision = this.claim.revision;
      this.claim = undefined;
      let dispatched = false;
      let value;
      try {
        value = await this.callHelper('append', { revision:privateRevision, text }, {
          signal,
          dispatched: () => { dispatched = true; },
        });
      } catch (error) {
        if (dispatched) throw Object.assign(new Error('unknown'), { code:'unknown' });
        throw error;
      }
      if (cancelled(signal)) throw Object.assign(new Error('unknown'), { code:'unknown' });
      // A pause waits for an already accepted write. It must not turn a known
      // completed helper write into an ambiguous outcome for the caller.
      if (this.closed || !digest(value?.revision)) {
        throw Object.assign(new Error('unknown'), { code:'unknown' });
      }
      this.lastAppendAt = Date.now();
      return { appended:true };
    }, signal);
  }

  async command(action, owner) {
    if (action === 'status') return this.status();
    if (!this.valid(owner)) throw Object.assign(new Error('stale'), { code:'stale' });
    if (action === 'pause') {
      if (this.state !== 'active') throw Object.assign(new Error('stale'), { code:'stale' });
      this.state = 'pausing'; this.epoch++; this.claim = undefined;
      await this.modelTail;
      if (this.closed) throw new Error('closed');
      this.state = 'paused';
      return this.status();
    }
    if (action === 'resume') {
      if (this.state !== 'paused') throw Object.assign(new Error('stale'), { code:'stale' });
      this.epoch++; this.claim = undefined; this.state = 'active';
      return this.status();
    }
    throw new Error('invalid');
  }

  async preview(owner) {
    if (!this.valid(owner) || !['active', 'paused'].includes(this.state) || this.previewBusy) throw Object.assign(new Error('stale'), { code:'stale' });
    this.previewBusy = true;
    const initialEpoch = this.epoch;
    try {
      const value = await this.callHelper('frame');
      if (!this.valid(owner) || initialEpoch !== this.epoch || !Number.isInteger(value?.width) || !Number.isInteger(value?.height) ||
          value.width < 1 || value.height < 1 || value.width > 1024 || value.height > 768 ||
          typeof value.jpeg !== 'string' || Buffer.byteLength(value.jpeg, 'base64') > 1024 * 1024) throw Object.assign(new Error('stale'), { code:'stale' });
      return { ...this.status(), document:0, width:value.width, height:value.height, jpeg:value.jpeg, marker:null,
        lastAction:Date.now() - this.lastAppendAt < 2000 ? 'append' : null };
    } finally { this.previewBusy = false; }
  }

  handleControl(socket) {
    if (this.closed || this.controlClients.size >= 8) return socket.destroy();
    this.controlClients.add(socket);
    socket.once('close', () => this.controlClients.delete(socket));
    let input = '';
    let inputBytes = 0;
    socket.setEncoding('utf8'); socket.setTimeout(REQUEST_TIMEOUT_MS, () => socket.destroy());
    socket.on('error', () => socket.destroy());
    socket.on('data', data => {
      inputBytes += Buffer.byteLength(data);
      if (inputBytes > MAX_CONTROL_BYTES) { socket.destroy(); return; }
      input += data;
    });
    socket.once('end', () => {
      if (socket.destroyed) return;
      let request;
      try { request = JSON.parse(input); } catch { socket.end(JSON.stringify({ error:'request rejected' })); return; }
      const action = request?.action;
      const operation = action === 'preview' ? this.preview(request.binding) : this.command(action, request.binding);
      operation.then(value => socket.end(JSON.stringify(value))).catch(() => socket.end(JSON.stringify({ error:'request rejected' })));
    });
  }

  async stop() {
    if (this.stopping) return this.stopping;
    this.stopping = (async () => {
      this.closed = true; this.claim = undefined;
      for (const pending of this.pending.values()) { clearTimeout(pending.timer); pending.reject(new Error('helper unavailable')); }
      this.pending.clear();
      for (const socket of this.controlClients) socket.destroy();
      if (this.control?.listening) await new Promise(resolve => this.control.close(resolve));
      if (this.mcpServer) await this.mcpServer.close().catch(() => {});
      if (!this.child || this.child.exitCode !== null) return;
      const exited = new Promise(resolve => this.child.once('exit', resolve));
      this.child.stdin.end();
      const graceful = await Promise.race([
        exited.then(() => true),
        new Promise(resolve => setTimeout(() => resolve(false), SHUTDOWN_TIMEOUT_MS)),
      ]);
      if (graceful) return;
      this.child.kill('SIGTERM');
      const terminated = await Promise.race([
        exited.then(() => true),
        new Promise(resolve => setTimeout(() => resolve(false), SHUTDOWN_TIMEOUT_MS)),
      ]);
      if (!terminated && this.child.exitCode === null) this.child.kill('SIGKILL');
    })();
    return this.stopping;
  }
}

function response(value) { return { content:[{ type:'text', text:JSON.stringify(value) }] }; }
function toolError(error) { return { isError:true, content:[{ type:'text', text:publicError(error).message }] }; }

async function serve(argv) {
  const helper = option(argv, '--helper');
  const document = option(argv, '--document');
  const controlDir = option(argv, '--control-dir');
  if (!helper || !document || !controlDir) throw new Error('serve requires helper, document, and control directory');
  const session = new TextEditSession(helper, document, controlDir);
  await session.start();
  const server = new Server({ name:'yhc-textedit', version:'0.1.0' }, { capabilities:{ tools:{} } });
  session.mcpServer = server;
  server.setRequestHandler(ListToolsRequestSchema, async () => ({ tools:[
    { name:'observe_document', description:'Observe the approved TextEdit document.', inputSchema:{ type:'object', properties:{}, additionalProperties:false }, annotations:{ readOnlyHint:true } },
    { name:'append_text', description:'Append text using a current document revision.', inputSchema:{ type:'object', properties:{ revision:{type:'string'}, text:{type:'string'} }, required:['revision','text'], additionalProperties:false } },
  ] }));
  server.setRequestHandler(CallToolRequestSchema, async (request, { signal }) => {
    try {
      const args = request.params.arguments || {};
      if (request.params.name === 'observe_document' && Object.keys(args).length === 0) return response(await session.observe(signal));
      if (request.params.name === 'append_text') return response(await session.append(args.revision, args.text, signal));
      throw new Error('invalid');
    } catch (error) { return toolError(error); }
  });
  let stopped = false;
  const stop = async () => { if (stopped) return; stopped = true; await session.stop(); process.exit(0); };
  process.once('SIGINT', stop); process.once('SIGTERM', stop); process.stdin.once('end', stop);
  const transport = new StdioServerTransport(); transport.onclose = () => { void stop(); };
  await server.connect(transport);
}

async function main() {
  await serve(process.argv.slice(2));
}

if (require.main === module) {
  main().catch(() => { process.stderr.write('TextEdit helper unavailable.\n'); process.exitCode = 1; });
}

module.exports = { TextEditSession, safeText };
