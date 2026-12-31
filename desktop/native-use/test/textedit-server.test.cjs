'use strict';

const assert = require('node:assert/strict');
const { spawn, spawnSync } = require('node:child_process');
const fsp = require('node:fs/promises');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
const { TextEditSession, safeText } = require('../textedit-server.cjs');

const fixture = `
let buffered = '';
let text = 'initial';
let revision = 'a'.repeat(64);
process.stdin.setEncoding('utf8');
process.stdin.on('data', data => {
  buffered += data;
  for (;;) {
    const cut = buffered.indexOf('\\n'); if (cut < 0) return;
    const request = JSON.parse(buffered.slice(0, cut)); buffered = buffered.slice(cut + 1);
    const reply = value => process.stdout.write(JSON.stringify({id:request.id, ok:true, value}) + '\\n');
    if (request.action === 'bind') reply({});
    else if (request.action === 'observe') reply({text, revision});
    else if (request.action === 'append') {
      if (request.text === 'die') process.exit(1);
      if (request.text === 'lost') { text += request.text; revision = 'c'.repeat(64); reply({}); continue; }
      const send = () => { text += request.text; revision = revision === 'a'.repeat(64) ? 'b'.repeat(64) : 'c'.repeat(64); reply({revision, text}); };
      if (request.text === 'wait') setTimeout(send, 50); else send();
    } else if (request.action === 'frame') reply({width:2,height:2,jpeg:Buffer.from('frame').toString('base64')});
    else process.stdout.write(JSON.stringify({id:request.id, ok:false}) + '\\n');
  }
});
`;

async function exchange(dir, request) {
  const socket = net.createConnection(path.join(dir, 'browser-use.sock'));
  let output = '';
  socket.setEncoding('utf8');
  socket.on('data', chunk => { output += chunk; });
  await new Promise((resolve, reject) => { socket.once('error', reject); socket.once('connect', resolve); });
  socket.end(JSON.stringify(request));
  await new Promise((resolve, reject) => { socket.once('error', reject); socket.once('end', resolve); });
  return JSON.parse(output);
}

async function setup(t) {
  const dir = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-textedit-server-'));
  const script = path.join(dir, 'fixture.cjs');
  await fsp.writeFile(script, fixture, { mode:0o600 });
  await fsp.chmod(dir, 0o700);
  const session = new TextEditSession('/fixture/helper', '/fixture/document.txt', dir, {
    spawn: (_helper, _args, options) => spawn(process.execPath, [script], options),
  });
  await session.start();
  t.after(async () => { await session.stop(); await fsp.rm(dir, {recursive:true, force:true}); });
  return { session, dir };
}

function rpc(child) {
  const replies = new Map();
  const waiting = new Map();
  let buffered = '';
  child.stdout.setEncoding('utf8');
  child.stdout.on('data', chunk => {
    buffered += chunk;
    for (;;) {
      const newline = buffered.indexOf('\n');
      if (newline < 0) return;
      const message = JSON.parse(buffered.slice(0, newline));
      buffered = buffered.slice(newline + 1);
      const resolve = waiting.get(message.id);
      if (resolve) { waiting.delete(message.id); resolve(message); }
      else replies.set(message.id, message);
    }
  });
  return request => new Promise((resolve, reject) => {
    const timeout = setTimeout(() => { waiting.delete(request.id); reject(new Error('MCP response timed out')); }, 3000);
    const accept = message => { clearTimeout(timeout); resolve(message); };
    const early = replies.get(request.id);
    if (early) { replies.delete(request.id); accept(early); return; }
    waiting.set(request.id, accept);
    child.stdin.write(JSON.stringify(request) + '\n');
  });
}

test('TextEdit sidecar binds before model tools and keeps helper revisions private', async t => {
  const { session } = await setup(t);
  const observed = await session.observe();
  assert.equal(observed.text, 'initial');
  assert.match(observed.revision, /^[a-f0-9-]{36}$/);
  assert.notEqual(observed.revision, 'a'.repeat(64));
  const appended = await session.append(observed.revision, ' plus');
  assert.deepEqual(appended, { appended:true });
  assert.equal((await session.preview(session.status())).lastAction, 'append');
  await assert.rejects(() => session.append(observed.revision, 'again'), /stale/);
  const refreshed = await session.observe();
  assert.equal(refreshed.text, 'initial plus');
});

test('TextEdit sidecar serializes pause against accepted writes and revokes observations', async t => {
  const { session, dir } = await setup(t);
  const observed = await session.observe();
  const write = session.append(observed.revision, 'wait');
  const paused = exchange(dir, {action:'pause', binding:{session:session.session, epoch:0}});
  await write;
  const state = await paused;
  assert.equal(state.state, 'paused');
  assert.equal(state.kind, 'textedit');
  assert.equal(state.origin, undefined);
  await assert.rejects(() => session.observe(), /paused/);
  const active = await exchange(dir, {action:'resume', binding:{session:session.session, epoch:1}});
  assert.equal(active.state, 'active');
  await assert.rejects(() => session.append(observed.revision, 'stale'), /stale/);
});

test('TextEdit sidecar rejects stale controls and bounded preview requests', async t => {
  const { session, dir } = await setup(t);
  const status = await exchange(dir, {action:'status'});
  assert.deepEqual(Object.keys(status).sort(), ['epoch','kind','session','state']);
  assert.deepEqual(await exchange(dir, {action:'preview', binding:{session:session.session, epoch:0}}), {
    kind:'textedit', state:'active', session:session.session, epoch:0,
    document:0, width:2, height:2, jpeg:Buffer.from('frame').toString('base64'), marker:null, lastAction:null,
  });
  assert.deepEqual(await exchange(dir, {action:'input', binding:{session:session.session, epoch:0}}), {error:'request rejected'});
  assert.deepEqual(await exchange(dir, {action:'preview', binding:{session:'wrong', epoch:0}}), {error:'request rejected'});
  assert.equal(safeText('x'.repeat(4096)), true);
  assert.equal(safeText('x'.repeat(4097)), false);
});

test('TextEdit sidecar treats cancellation and helper exit after dispatch as ambiguous writes', async t => {
  const { session } = await setup(t);
  const observed = await session.observe();
  const controller = new AbortController();
  const delayed = session.append(observed.revision, 'wait', controller.signal);
  await new Promise(resolve => setTimeout(resolve, 10));
  controller.abort();
  await assert.rejects(delayed, error => error.code === 'unknown');
  const fresh = await session.observe();
  await assert.rejects(session.append(fresh.revision, 'die'), error => error.code === 'unknown');
  await new Promise(resolve => setTimeout(resolve, 25));
  assert.throws(() => session.status(), /session closed/);
});

test('TextEdit sidecar launches from flags and serves MCP over stdio', async t => {
  const dir = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-textedit-stdio-'));
  const helper = path.join(dir, 'helper');
  const server = path.resolve(__dirname, '..', 'textedit-server.cjs');
  await fsp.writeFile(helper, '#!/usr/bin/env node\n' + fixture, { mode:0o700 });
  await fsp.chmod(dir, 0o700);
  const child = spawn(process.execPath, [server, '--helper', helper, '--document', '/fixture/document.txt', '--control-dir', dir], {
    env: process.env,
    stdio: ['pipe', 'pipe', 'pipe'],
  });
  let stderr = '';
  child.stderr.setEncoding('utf8');
  child.stderr.on('data', chunk => { stderr += chunk; });
  const request = rpc(child);
  const exited = new Promise(resolve => child.once('exit', resolve));
  t.after(async () => {
    child.stdin.end();
    await exited;
    await fsp.rm(dir, { recursive:true, force:true });
  });
  const initialized = await request({ jsonrpc:'2.0', id:1, method:'initialize', params:{
    protocolVersion:'2025-06-18', capabilities:{}, clientInfo:{name:'test', version:'1'},
  } });
  assert.equal(initialized.result.serverInfo.name, 'yhc-textedit');
  const tools = await request({ jsonrpc:'2.0', id:2, method:'tools/list', params:{} });
  assert.deepEqual(tools.result.tools.map(tool => tool.name), ['observe_document', 'append_text']);
  const observed = await request({ jsonrpc:'2.0', id:3, method:'tools/call', params:{name:'observe_document', arguments:{}} });
  const value = JSON.parse(observed.result.content[0].text);
  const appended = await request({ jsonrpc:'2.0', id:4, method:'tools/call', params:{name:'append_text', arguments:{revision:value.revision, text:'!'}} });
  assert.deepEqual(JSON.parse(appended.result.content[0].text), { appended:true });
  const fresh = await request({ jsonrpc:'2.0', id:5, method:'tools/call', params:{name:'observe_document', arguments:{}} });
  const {revision} = JSON.parse(fresh.result.content[0].text);
  const lost = await request({ jsonrpc:'2.0', id:6, method:'tools/call', params:{name:'append_text', arguments:{revision, text:'lost'}} });
  assert.equal(lost.result.isError, true);
  assert.equal(lost.result._meta['io.github.abietic.yhc/outcomeUnknown'], true);
  const check = await request({ jsonrpc:'2.0', id:7, method:'tools/call', params:{name:'observe_document', arguments:{}} });
  assert.equal(JSON.parse(check.result.content[0].text).text, 'initial!lost');
  assert.equal(stderr, '');
});

test('native helper rejects links, invalid UTF-8 and oversized files before querying TextEdit', {
  skip: !process.env.YHC_TEXTEDIT_HELPER,
}, async t => {
  const dir = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-textedit-files-'));
  t.after(() => fsp.rm(dir, { recursive:true, force:true }));
  const original = path.join(dir, 'original.txt');
  await fsp.writeFile(original, 'file selection fixture');
  await fsp.symlink(original, path.join(dir, 'alias.txt'));
  await fsp.link(original, path.join(dir, 'duplicate.txt'));
  await fsp.writeFile(path.join(dir, 'invalid.txt'), Buffer.from([0xff]));
  await fsp.writeFile(path.join(dir, 'oversized.txt'), Buffer.alloc(64 * 1024 + 1));
  for (const name of ['alias.txt', 'duplicate.txt', 'invalid.txt', 'oversized.txt']) {
    const run = spawnSync(process.env.YHC_TEXTEDIT_HELPER, ['--document', path.join(dir, name)], {
      input:'', encoding:'utf8', timeout:3000,
    });
    assert.equal(run.status, 2, name);
    assert.equal(run.stdout, '');
    assert.match(run.stderr, /approved document is unavailable/);
  }
});
