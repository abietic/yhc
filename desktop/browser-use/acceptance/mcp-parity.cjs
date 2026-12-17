'use strict';

// Opt-in comparison of the shipped Go MCP bridge and the development CLI.
// A single caller owns both launches. Never start the second after a failure.
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { once } = require('node:events');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { createInterface } = require('node:readline');
const { listen } = require('./run-model-acceptance.cjs');
const { until } = require('./packaged-cleanup.cjs');

const names = 'click close drag insert_text observe open screenshot scroll select_text type'.split(' ');
const controls = `<!doctype html><title>Scoped preview</title>
  <textarea oninput="document.querySelector('output').textContent=this.value">private</textarea>
  <input disabled><input readonly><input type=password><output></output>
  <section role=region style="height:40px;overflow:auto"><div style="height:90px">1</div></section>
  <button onclick="document.querySelector('output').textContent='clicked'">btn</button>
  <canvas width=120 height=64 onmouseup="document.querySelector('output').textContent='dragged'"></canvas>`;
const comparison = fs.readFileSync(path.join(__dirname, 'compare.html'));

function serve(request, response) {
  if (request.method !== 'GET' || request.headers.host !== '127.0.0.1:' + request.socket.localPort ||
      !['/', '/compare'].includes(request.url)) return response.writeHead(404).end();
  response.writeHead(200, {
    'content-type':'text/html;charset=utf-8', 'cache-control':'no-store',
    'content-security-policy':"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'",
  });
  response.end(request.url === '/' ? controls : comparison);
}

// Read raw replies so a protocol or transport failure cannot count as a
// rejected tool call. Only one request is in flight. Never retry a write.
async function connect(child) {
  // Reject a broken pipe as a harness failure, not a tool-level rejection.
  let pipeError;
  child.stdin.on('error', error => { pipeError = error; child.kill(); });
  const lines = createInterface({input:child.stdout})[Symbol.asyncIterator]();
  let sequence = 0;
  const send = message => child.stdin.write(JSON.stringify({jsonrpc:'2.0', ...message}) + '\n');
  async function rpc(method, params = {}) {
    const id = ++sequence;
    send({id, method, params});
    for (;;) {
      const line = await lines.next();
      if (pipeError) throw pipeError;
      assert.ok(!line.done, 'MCP closed during ' + method);
      const reply = JSON.parse(line.value);
      if (reply.method?.startsWith('notifications/') && reply.id === undefined) continue;
      assert.equal(reply.id, id);
      assert.ok(!reply.error && reply.result, 'MCP failed during ' + method);
      return reply.result;
    }
  }
  await rpc('initialize', {protocolVersion:'2025-06-18', capabilities:{}, clientInfo:{name:'local', version:'1'}});
  send({method:'notifications/initialized'});
  const {tools} = await rpc('tools/list');
  assert.deepEqual(tools.map(t => t.name).sort(), names);
  assert.deepEqual(tools.filter(t => t.annotations?.readOnlyHint).map(t => t.name).sort(), ['observe','screenshot']);
  const schemas = Object.fromEntries(tools.map(t => [t.name, t.inputSchema]));
  async function call(name, args = {}, rejected = false) {
    const reply = await rpc('tools/call', {name, arguments:args});
    const first = reply.content[0];
    assert.equal(!!reply.isError, rejected, name + (reply.isError ? ' rejected: ' + first.text : ' unexpectedly succeeded'));
    if (rejected) return first.text;
    if (name === 'screenshot') {
      assert.equal(first.type, 'image');
      assert.ok(first.data.length > 0);
      return;
    }
    return JSON.parse(first.text);
  }
  // The page updates its output in a scroll handler. Only retry a read
  // invalidated by that update, never a dispatched action or a protocol error.
  async function read(expected) {
    return until(async () => {
      const reply = await rpc('tools/call', {name:'observe', arguments:{}});
      const text = reply.content[0].text;
      if (reply.isError && text === 'page changed while observing') return false;
      assert.ok(!reply.isError, text);
      const s = JSON.parse(text);
      return s.status.length === 1 && s.status[0] === expected && s;
    }, 'page output ' + expected, undefined, 3000);
  }
  return {schemas, call, read};
}

function target(s, i = 0) {
  return {session:s.session, version:s.version, ref:s.elements[i].ref};
}

async function checkTools(call) {
  const calls = [];
  async function tool(name, args, rejected = false) {
    const result = await call(name, args, rejected);
    calls.push([name, rejected]);
    return result;
  }
  const observe = () => tool('observe');
  await tool('open', {path:'/'});
  const first = await observe();
  assert.equal(first.elements.length, 6);
  assert.ok(!JSON.stringify(first).includes('private'));
  assert.deepEqual(first.elements[0].actions, ['click','type','select_text','insert_text']);
  assert.equal(first.elements[1].unavailableReason, 'disabled');
  assert.equal(first.elements[2].unavailableReason, 'read-only');
  await tool('insert_text', {...target(first), session:'wrong', text:'oops'}, true);
  await tool('insert_text', {...target(first, 2), text:'oops'}, true);
  await tool('select_text', {...target(first), start:1, end:6});
  await tool('insert_text', {...target(first), text:'stale'}, true);
  await tool('insert_text', {...target(await observe()), text:'中文🙂'});
  const edited = await observe();
  assert.deepEqual(edited.status, ['p中文🙂e']);
  await tool('select_text', {...target(edited), start:4, end:4}, true);
  await tool('type', {...target(await observe()), text:'替换'});
  assert.deepEqual((await observe()).status, ['替换']);
  for (const moved of [true, true, false]) {
    const result = await tool('scroll', {...target(await observe(), 3), direction:'down'});
    assert.equal(result.moved, moved);
  }
  await tool('click', target(await observe(), 4));
  assert.deepEqual((await observe()).status, ['clicked']);
  await tool('screenshot');
  const drag = {start_x:8, start_y:9, end_x:77, end_y:44};
  await tool('drag', {...target(await observe(), 5), ...drag, end_x:200}, true);
  await tool('drag', {...target(await observe(), 5), ...drag});
  assert.deepEqual((await observe()).status, ['dragged']);
  const malformed = [
    ['observe', {other:true}], ['select_text', {start:0.25, end:2}], ['scroll', {direction:'left'}],
    ['select_text', {start:0, end:2147483648}], ['type', {extra:'surprise', text:'unexpected'}],
  ];
  // Each fresh observation belongs to the original 34-call protocol trace.
  // The malformed requests themselves are scored separately.
  for (const [name, bad] of malformed) {
    const s = await observe();
    const args = name === 'observe' ? bad : {...target(s, name === 'scroll' ? 3 : 0), ...bad};
    await call(name, args, true);
  }
  assert.deepEqual((await call('observe')).status, ['dragged']);
  return {calls, malformed:malformed.length, close:() => tool('close')};
}

async function checkPage(call, read, control, packaged) {
  await call('open', {path:'/compare'});
  const states = [];
  const check = async expected => {
    const observation = await read(expected);
    states.push(expected);
    return observation;
  };
  const initial = 'abcdefg|0|0|0|240';
  const old = await check(initial);
  const status = await control('status');
  const paused = await control('pause', status);
  const stale = {...target(old), text:'late'};
  assert.match(await call('insert_text', stale, true), packaged ? /^browser operation unavailable$/ : /paused/);
  assert.equal((await control('status')).state, 'paused');
  const active = await control('resume', paused);
  assert.deepEqual([status.epoch, paused.epoch, active.epoch], [0, 1, 2]);
  assert.match(await call('insert_text', stale, true), /stale observation/);
  await assert.rejects(control('pause', status), /rejected/);
  const fresh = await read(initial);
  await call('select_text', {...target(fresh), start:1, end:6});
  await call('insert_text', {...target(fresh), text:'stale'}, true);
  const selected = await check('abcdefg|1|6|0|240');
  await call('insert_text', {...target(selected), text:'中文🙂'});
  const typed = await check('a中文🙂g|5|5|0|240');
  await call('select_text', {...target(typed), start:3, end:3});
  const caret = await check('a中文🙂g|3|3|0|240');
  await call('insert_text', {...target(caret), text:'Z'});
  const inserted = await check('a中文Z🙂g|4|4|0|240');
  await call('type', {...target(inserted), text:'替换'});
  let page = await check('替换|2|2|0|240');
  for (const offset of [120, 240]) {
    const result = await call('scroll', {...target(page, 1), direction:'down'});
    assert.equal(result.moved, true);
    page = await read('替换|2|2|' + offset + '|240');
  }
  assert.equal((await call('scroll', {...target(page, 1), direction:'down'})).moved, false);
  await check('替换|2|2|240|240');
  return {states, active};
}

async function exercise(resources, chromium, origin, packaged) {
  const driver = path.join(resources, 'chat-browser/browser-use/worker.cjs');
  const command = packaged ? path.join(resources, 'bin/yhc') : process.execPath;
  const args = packaged ? ['serve','browser-preview','--node',process.execPath,'--driver',driver]
    : [path.resolve(__dirname, '../cli.cjs'), 'serve'];
  const {browserControl} = require(packaged ? path.join(resources, 'chat-browser/browser_control.cjs') : '../../browser_control.cjs');
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'yhc-parity-'));
  const dir = path.join(root, 'ctl');
  const control = (action, binding) => browserControl(dir, action, binding);
  try {
    fs.mkdirSync(dir, {mode:0o700});
    const child = spawn(command, [...args, '--origin',origin,'--control-dir',dir], {
      env:{HOME:root, TMPDIR:root, PATH:process.env.PATH, BROWSER_USE_CHROMIUM_EXECUTABLE:chromium},
      stdio:['pipe','pipe','inherit'], timeout:90000, killSignal:'SIGKILL',
    });
    await once(child, 'spawn');
    const exited = once(child, 'close');
    try {
      const {schemas, call, read} = await connect(child);
      const {calls, malformed, close} = await checkTools(call);
      const {states, active} = await checkPage(call, read, control, packaged);
      assert.equal((await close()).closed, true);
      assert.equal(calls.length, 34);
      assert.equal(calls.filter(([, rejected]) => rejected).length, 5);
      if (!packaged) child.stdin.end();
      assert.deepEqual(await exited, [0, null]);
      await assert.rejects(control('pause', active));
      assert.deepEqual(fs.readdirSync(dir), []);
      return {schemas, calls, malformed, states};
    } finally {
      if (!child.stdin.writableEnded) child.stdin.end();
      const timer = setTimeout(() => child.kill('SIGKILL'), 5000);
      try { await exited; } finally { clearTimeout(timer); }
    }
  } finally {
    fs.rmSync(root, {recursive:true, force:true, maxRetries:3});
  }
}

async function main() {
  assert.equal(process.platform, 'darwin', 'requires a macOS build');
  const {YHC_ACCEPTANCE_APP:app, YHC_TEST_CHROMIUM:chromium} = process.env;
  assert.ok(app && path.isAbsolute(app), 'set YHC_ACCEPTANCE_APP to the absolute path of a macOS build');
  assert.ok(chromium && path.isAbsolute(chromium), 'set YHC_TEST_CHROMIUM to the test executable');
  assert.equal(path.basename(fs.realpathSync(chromium)), 'Google Chrome for Testing');
  const resources = path.join(app, 'Contents/Resources');
  fs.accessSync(chromium, fs.constants.X_OK);
  fs.accessSync(path.join(resources, 'bin/yhc'), fs.constants.X_OK);
  const server = http.createServer(serve);
  const origin = await listen(server);
  try {
    const shipped = await exercise(resources, chromium, origin, true);
    const dev = await exercise(resources, chromium, origin, false);
    assert.deepEqual(dev, shipped);
    const {schemas, calls, malformed, states} = shipped;
    console.log(JSON.stringify({tools:Object.keys(schemas).length, calls:calls.length,
      rejected:calls.filter(([, failed]) => failed).length, malformed, trace:calls, states,
      takeover:true, staleRejected:true, disconnected:true, cleanup:true}));
  } finally {
    server.close();
    server.closeAllConnections();
  }
}

main().catch(error => { console.error(error); process.exitCode = 1; });
