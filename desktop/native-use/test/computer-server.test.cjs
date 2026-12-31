'use strict';

const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fsp = require('node:fs/promises');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
const { ComputerSession, safeText, validWindow } = require('../computer-server.cjs');

const helperSource = `#!/usr/bin/env node
const lines = require('node:readline').createInterface({input:process.stdin});
let observations = 0;
lines.on('line', line => {
  const {id, action} = JSON.parse(line);
  let value;
  if (action === 'bind') value = {};
  if (action === 'observe') {
    observations++;
    if (observations === 1 || observations >= 4) value = {revision:'native-r1',elements:[{ref:'target',role:'AXButton',actions:['press']}]};
  }
  if (action === 'press' && observations === 1) value = {performed:true};
  if (action === 'frame') value = {width:2,height:2,jpeg:Buffer.from('frame').toString('base64')};
  const code = action === 'press' ? (observations === 5 ? 'stale' : 'unknown') : observations === 2 ? 'window' : 'private-helper-detail';
  console.log(JSON.stringify(value ? {id,ok:true,value} : {id,ok:false,code,error:'private-helper-detail'}));
});
`;

if (process.argv[2] === '--computer-helper') {
  let buffered = '';
  process.stdin.setEncoding('utf8');
  process.stdin.on('data', data => {
    buffered += data;
    for (;;) {
      const cut = buffered.indexOf('\n'); if (cut < 0) return;
      const request = JSON.parse(buffered.slice(0, cut)); buffered = buffered.slice(cut + 1);
      const reply = value => process.stdout.write(JSON.stringify({ id:request.id, ok:true, value }) + '\n');
      if (request.action === 'bind') reply({});
      else if (request.action === 'observe') reply({ revision:'native-r1', elements:[{ ref:'target', role:'AXTextField', label:'Test field', actions:['press','type_text','scroll:down','press_key:Enter'] }] });
      else if (['press','type_text','scroll','press_key'].includes(request.action)) {
        if (request.revision !== 'native-r1' || request.ref !== 'target') process.stdout.write(JSON.stringify({ id:request.id, ok:false }) + '\n');
        else reply({ performed:true });
      } else if (request.action === 'frame') reply({ width:2, height:2, jpeg:Buffer.from('frame').toString('base64') });
      else process.stdout.write(JSON.stringify({ id:request.id, ok:false }) + '\n');
    }
  });
} else {
  async function setup(t) {
    const dir = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-computer-server-'));
    await fsp.chmod(dir, 0o700);
    const session = new ComputerSession('/fixture/helper', '99:42:77', dir, {
      spawn: (_helper, args, options) => spawn(process.execPath, args, options),
      helperArgs:[__filename, '--computer-helper'],
    });
    await session.start();
    t.after(async () => { await session.stop(); await fsp.rm(dir, { recursive:true, force:true }); });
    return session;
  }

  function rpc(child) {
    let buffered = ''; const waiting = new Map();
    child.stdout.setEncoding('utf8');
    child.stdout.on('data', data => {
      buffered += data;
      for (;;) {
        const cut = buffered.indexOf('\n'); if (cut < 0) return;
        const message = JSON.parse(buffered.slice(0, cut)); buffered = buffered.slice(cut + 1);
        const accept = waiting.get(message.id); if (accept) { waiting.delete(message.id); accept(message); }
      }
    });
    return request => new Promise((resolve, reject) => {
      const timer = setTimeout(() => { waiting.delete(request.id); reject(new Error('MCP response timed out')); }, 3000);
      waiting.set(request.id, message => { clearTimeout(timer); resolve(message); });
      child.stdin.write(JSON.stringify(request) + '\n');
    });
  }

  async function exchange(dir, request) {
    const socket = net.createConnection(path.join(dir, 'browser-use.sock'));
    let output = ''; socket.setEncoding('utf8'); socket.on('data', data => { output += data; });
    await new Promise((resolve, reject) => { socket.once('error', reject); socket.once('connect', resolve); });
    socket.end(JSON.stringify(request));
    await new Promise((resolve, reject) => { socket.once('error', reject); socket.once('end', resolve); });
    return JSON.parse(output);
  }

  test('computer sidecar binds a target window and consumes each observation once', async t => {
    const session = await setup(t);
    const observed = await session.observe();
    assert.match(observed.revision, /^[a-f0-9-]{36}$/);
    assert.deepEqual(observed.elements, [{ ref:'target', role:'AXTextField', label:'Test field', actions:['press','type_text','scroll:down','press_key:Enter'] }]);
    assert.deepEqual(await session.act('type_text', { revision:observed.revision, ref:'target', text:'hello' }), { performed:true });
    await assert.rejects(() => session.act('press', { revision:observed.revision, ref:'target' }), /stale/);
    assert.deepEqual(await session.modelScreenshot(), { width:2, height:2, jpeg:Buffer.from('frame').toString('base64') });
  });

  test('computer sidecar restricts directions and keys to the current observation', async t => {
    const session = await setup(t);
    const first = await session.observe();
    const next = await session.observe();
    await assert.rejects(() => session.act('press', {revision:first.revision, ref:'target'}), /stale/);
    await assert.rejects(() => session.act('press_key', {revision:next.revision, ref:'target', key:'Escape'}), /stale/);
    await assert.rejects(() => session.act('scroll', {revision:next.revision, ref:'target', direction:'up'}), /stale/);
    assert.deepEqual(await session.act('press_key', {revision:next.revision, ref:'target', key:'Enter'}), {performed:true});
    assert.equal(validWindow('99:42:77'), true);
    assert.equal(validWindow('bad-window'), false);
    assert.equal(safeText('x'.repeat(4096)), true);
    assert.equal(safeText('x'.repeat(4097)), false);
  });

  test('computer private control exposes only status and preview metadata expected by the floating window', async t => {
    const session = await setup(t);
    const status = await exchange(session.controlDir, { action:'status' });
    assert.deepEqual(status, { kind:'computer', state:'active', session:session.session, epoch:0 });
    const preview = await exchange(session.controlDir, { action:'preview', binding:status });
    assert.deepEqual(preview, { ...status, document:0, width:2, height:2, jpeg:Buffer.from('frame').toString('base64'), marker:null });
    assert.deepEqual(await exchange(session.controlDir, { action:'pause', binding:status }), { error:'request rejected' });
  });

  test('a floating preview in flight does not reject an authorized model screenshot as stale', async t => {
    const session = await setup(t);
    const started = Promise.withResolvers();
    const release = Promise.withResolvers();
    const call = session.callHelper.bind(session);
    let frames = 0;
    session.childTail = release.promise;
    session.callHelper = (...args) => {
      if (args[0] === 'frame' && ++frames === 1) started.resolve();
      return call(...args);
    };
    const preview = () => exchange(session.controlDir, {action:'preview',binding:session.status()});
    const first = preview();
    await started.promise;
    try {
      assert.deepEqual(await preview(), {error:'request rejected'});
      const shot = session.modelScreenshot();
      release.resolve();
      assert.equal((await shot).width, 2);
    } finally {
      release.resolve();
      assert.equal((await first).width, 2);
    }
    assert.equal(frames, 2);
  });

  test('computer sidecar exposes bound-window tools and screenshot as MCP image content', async t => {
    const dir = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-computer-stdio-'));
    const helper = path.join(dir, 'helper');
    await fsp.writeFile(helper, helperSource, { mode:0o700 }); await fsp.chmod(dir, 0o700);
    const server = path.resolve(__dirname, '..', 'computer-server.cjs');
    const child = spawn(process.execPath, [server, '--helper', helper, '--window', '99:42:77', '--control-dir', dir], { stdio:['pipe','pipe','pipe'] });
    const request = rpc(child);
    t.after(async () => { child.stdin.end(); await new Promise(resolve => child.once('exit', resolve)); await fsp.rm(dir, { recursive:true, force:true }); });
    const initialized = await request({ jsonrpc:'2.0', id:1, method:'initialize', params:{ protocolVersion:'2025-06-18', capabilities:{}, clientInfo:{name:'test',version:'1'} } });
    assert.equal(initialized.result.serverInfo.name, 'yhc-computer');
    const tools = await request({ jsonrpc:'2.0', id:2, method:'tools/list', params:{} });
    assert.deepEqual(tools.result.tools.map(tool => tool.name), ['observe','press','type_text','scroll','press_key','screenshot']);
    const observed = await request({ jsonrpc:'2.0', id:3, method:'tools/call', params:{name:'observe',arguments:{}} });
    const value = JSON.parse(observed.result.content[0].text);
    const pressed = await request({ jsonrpc:'2.0', id:4, method:'tools/call', params:{name:'press',arguments:{revision:value.revision,ref:'target'}} });
    assert.deepEqual(JSON.parse(pressed.result.content[0].text), { performed:true });
    const image = await request({ jsonrpc:'2.0', id:5, method:'tools/call', params:{name:'screenshot',arguments:{}} });
    assert.deepEqual(image.result.content[0], { type:'image', data:Buffer.from('frame').toString('base64'), mimeType:'image/jpeg' });
    assert.equal(image.result.content[1]?.type, 'text');
    assert.match(image.result.content[1].text, /observe.*value/);
    for (const [id, expected] of [[6, 'The approved window is unavailable.'], [7, 'Computer window is unavailable.']]) {
      const failed = await request({jsonrpc:'2.0', id, method:'tools/call', params:{name:'observe',arguments:{}}});
      assert.equal(failed.result.isError, true);
      assert.equal(failed.result._meta, undefined);
      assert.equal(failed.result.content[0].text, expected);
    }
    const refreshed = await request({jsonrpc:'2.0', id:8, method:'tools/call', params:{name:'observe',arguments:{}}});
    const {revision} = JSON.parse(refreshed.result.content[0].text);
    const uncertain = await request({jsonrpc:'2.0', id:9, method:'tools/call', params:{name:'press',arguments:{revision,ref:'target'}}});
    assert.equal(uncertain.result.isError, true);
    assert.equal(uncertain.result._meta['io.github.abietic.yhc/outcomeUnknown'], true);
    assert.equal(uncertain.result.content[0].text, 'Action outcome unknown. Observe before another action.');
    const next = await request({jsonrpc:'2.0', id:10, method:'tools/call', params:{name:'observe',arguments:{}}});
    const stale = await request({jsonrpc:'2.0', id:11, method:'tools/call', params:{name:'press',arguments:{
      revision:JSON.parse(next.result.content[0].text).revision, ref:'target',
    }}});
    assert.equal(stale.result.isError, true);
    assert.equal(stale.result._meta, undefined);
    assert.match(stale.result.content[0].text, /Observe the window again/);
  });
}
