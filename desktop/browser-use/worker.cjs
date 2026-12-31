'use strict';

// Private JSONL bridge for yhc serve browser-preview. It intentionally exposes
// only the fixed BrowserUseSession operations, never CDP or arbitrary JavaScript.
const { BrowserUseSession, UnknownActionOutcome } = require('./lib.cjs');

const MAX_LINE = 7 * 1024 * 1024;
const MAX_QUEUE = 8;
let session;
let stopping = false;
let buffer = '';
let queue = [];
let running = false;

async function reply(id, value, error) {
  const line = JSON.stringify(error
    ? { id, error: safeError(error), outcomeUnknown: error instanceof UnknownActionOutcome }
    : { id, value });
  if (Buffer.byteLength(line) > MAX_LINE) return stop();
  if (!process.stdout.write(line + '\n')) await new Promise(resolve => process.stdout.once('drain', resolve));
}

async function dispatch(request) {
  if (request.method === 'init') {
    if (session) throw new Error('already initialized');
    const input = request.params || {};
    session = new BrowserUseSession(input.origin, input.controlDir, {
      executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE || undefined,
      floatingPreview: input.floatingPreview === true,
      onBrowserLost: stop,
    });
    await session.start();
    if (input.openHome) await session.open('/');
    return { ready: true };
  }
  if (!session) throw new Error('not initialized');
  const args = request.params || {};
  switch (request.method) {
    case 'open': return session.open(args.path);
    case 'observe': return session.observe();
    case 'click': return session.click(args.session, args.version, args.ref);
    case 'type': return session.type(args.session, args.version, args.ref, args.text);
    case 'insert_text': return session.insertText(args.session, args.version, args.ref, args.text);
    case 'select_text': return session.selectText(args.session, args.version, args.ref, args.start, args.end);
    case 'scroll': return session.scroll(args.session, args.version, args.ref, args.direction);
    case 'drag': return session.drag(args.session, args.version, args.ref, args.start_x, args.start_y, args.end_x, args.end_y);
    case 'screenshot': return session.screenshot();
    case 'close': await session.close(); return { closed: true };
    default: throw new Error('unknown operation');
  }
}

async function stop() {
  if (stopping) return;
  stopping = true;
  await session?.close().catch(() => {});
  process.exit(0);
}

function safeError(error) {
  const message = String(error?.message || '');
  if (error instanceof UnknownActionOutcome) return 'outcome unknown: observe again before considering another write';
  if (/^(stale|page changed|page left|element |canvas |text must|invalid |preview |outcome unknown|session is closed|browser-use pilot)/i.test(message)) return message;
  return 'browser operation unavailable';
}

async function run() {
  if (running) return;
  running = true;
  while (!stopping && queue.length) {
    const request = queue.shift();
    try { await reply(request.id, await dispatch(request)); }
    catch (error) { await reply(request.id, null, error); }
  }
  running = false;
}

process.stdin.setEncoding('utf8');
process.stdin.on('data', chunk => {
  buffer += chunk;
  if (Buffer.byteLength(buffer) > MAX_LINE || queue.length >= MAX_QUEUE) return void stop();
  for (;;) {
    const end = buffer.indexOf('\n');
    if (end < 0) break;
    const line = buffer.slice(0, end);
    buffer = buffer.slice(end + 1);
    let request;
    try { request = JSON.parse(line); }
    catch { return void stop(); }
    if (!Number.isSafeInteger(request?.id) || request.id < 1) return void stop();
    if (queue.length >= MAX_QUEUE) return void stop();
    queue.push(request);
  }
  void run();
});
process.stdin.once('end', () => { void stop(); });
process.once('SIGTERM', () => { void stop(); });
process.once('SIGINT', () => { void stop(); });
