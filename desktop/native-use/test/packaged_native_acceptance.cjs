'use strict';

const assert = require('node:assert/strict');
const {spawn, spawnSync} = require('node:child_process');
const fs = require('node:fs');
const fsp = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');
const {once} = require('node:events');

const originalText = 'YHC packaged native-use acceptance.\n';
const delay = milliseconds => new Promise(resolve => setTimeout(resolve, milliseconds));

function usage() {
  throw new Error('usage: node packaged_native_acceptance.cjs --app /absolute/YHC.app [--mount-check /absolute/packaged_mount.cjs] [--output /absolute/receipt.json] [--timeout-ms 20000]');
}

function parse(argv) {
  const value = {};
  for (let i = 0; i < argv.length; i += 1) {
    const key = argv[i];
    const next = argv[++i];
    if (!['--app', '--mount-check', '--output', '--timeout-ms'].includes(key) || next === undefined) usage();
    value[key.slice(2).replace(/-([a-z])/g, (_, letter) => letter.toUpperCase())] = next;
  }
  if (!value.app || !path.isAbsolute(value.app) ||
      (value.mountCheck && !path.isAbsolute(value.mountCheck)) ||
      (value.output && !path.isAbsolute(value.output))) usage();
  const timeout = value.timeoutMs === undefined ? 20_000 : Number(value.timeoutMs);
  if (!Number.isSafeInteger(timeout) || timeout < 1_000 || timeout > 120_000) usage();
  return {app: fs.realpathSync(value.app), mountCheck: value.mountCheck && fs.realpathSync(value.mountCheck), output: value.output, timeout};
}

function packaged(app) {
  const bin = path.join(app, 'Contents', 'Resources', 'bin');
  const binary = name => {
    const file = path.join(bin, name);
    assert.ok(fs.statSync(file).isFile(), `missing ${name}`);
    fs.accessSync(file, fs.constants.X_OK);
    return file;
  };
  return {yhc: binary('yhc'), computer: binary('yhc-computer'), textedit: binary('yhc-textedit')};
}

function compileFixture(root) {
  const output = path.join(root, 'exact-window');
  const architecture = process.arch === 'arm64' ? 'arm64' : 'x86_64';
  const result = spawnSync('/usr/bin/xcrun', ['--sdk', 'macosx', 'swiftc', '-target', `${architecture}-apple-macosx14.0`, path.join(__dirname, 'packaged_native_window.swift'), '-o', output], {encoding: 'utf8'});
  assert.equal(result.status, 0, result.stderr || 'could not compile exact-window fixture');
  return output;
}

async function until(timeout, label, check) {
  const end = Date.now() + timeout;
  let latest;
  while (Date.now() < end) {
    try { const value = await check(); if (value) return value; } catch (error) { latest = error; }
    await delay(100);
  }
  throw latest || new Error(`timed out waiting for ${label}`);
}

function textEditPIDs() {
  return spawnSync('/usr/bin/pgrep', ['-x', 'TextEdit'], {encoding: 'utf8'}).stdout.trim().split(/\s+/).filter(Boolean).map(Number);
}

function exactWindow(fixture, action, pid, document) {
  const result = spawnSync(fixture, [action, '--pid', String(pid), '--document', document], {encoding: 'utf8'});
  if (result.status !== 0) throw new Error(result.stderr.trim() || `exact-window ${action} failed`);
  return JSON.parse(result.stdout);
}

async function openTestDocument(document, fixture, timeout, state) {
  const opened = spawnSync(fixture, ['open', document], {encoding: 'utf8', timeout});
  assert.equal(opened.status, 0, opened.stderr || 'Launch Services did not open the fixture');
  state.app = JSON.parse(opened.stdout);
  return until(timeout, 'the approved temporary document', () => exactWindow(fixture, 'token', state.app.pid, document));
}

function startMCP(command, args, timeout) {
  const child = spawn(command, args, {stdio: ['pipe', 'pipe', 'pipe']});
  let buffered = ''; let serial = 0;
  const pending = new Map();
  child.stdout.setEncoding('utf8');
  child.stdout.on('data', chunk => {
    buffered += chunk;
    for (;;) {
      const cut = buffered.indexOf('\n'); if (cut < 0) return;
      const line = buffered.slice(0, cut); buffered = buffered.slice(cut + 1);
      if (!line) continue;
      let reply;
      try { reply = JSON.parse(line); } catch { child.kill('SIGTERM'); continue; }
      const settle = pending.get(reply.id);
      if (settle) { pending.delete(reply.id); settle(reply); }
    }
  });
  const call = (method, params) => new Promise((resolve, reject) => {
    const id = ++serial;
    const timer = setTimeout(() => { pending.delete(id); reject(new Error(`MCP ${method} timed out`)); }, timeout);
    pending.set(id, reply => { clearTimeout(timer); resolve(reply); });
    child.stdin.write(JSON.stringify({jsonrpc: '2.0', id, method, params}) + '\n');
  });
  return {child, call, async stop() {
    child.stdin.end();
    const timer = setTimeout(() => child.kill('SIGKILL'), timeout);
    let code;
    try { [code] = await once(child, 'exit'); } finally { clearTimeout(timer); }
    assert.equal(code, 0, 'server exits cleanly on stdin EOF');
  }};
}

async function initialize(server, kind) {
  const reply = await server.call('initialize', {protocolVersion: '2025-06-18', capabilities: {}, clientInfo: {name: 'packaged-native-acceptance', version: '1'}});
  assert.ok(reply.result?.serverInfo);
  server.child.stdin.write(JSON.stringify({jsonrpc: '2.0', method: 'notifications/initialized', params: {}}) + '\n');
  const {result} = await server.call('tools/list', {});
  const names = result.tools.map(t => t.name).sort();
  assert.deepEqual(names, kind === 'computer'
    ? ['observe', 'press', 'press_key', 'screenshot', 'scroll', 'type_text']
    : ['append_text', 'observe_document']);
  const children = spawnSync('/usr/bin/pgrep', ['-P', String(server.child.pid)], {encoding: 'utf8'});
  const pids = children.stdout.trim().split(/\s+/).filter(Boolean);
  assert.equal(pids.length, 1, 'expected one owned Swift process');
  const helper = spawnSync('/bin/ps', ['-p', pids[0], '-o', 'comm='], {encoding: 'utf8'}).stdout.trim();
  assert.equal(path.basename(helper), 'yhc-' + kind);
  server.helperPID = Number(pids[0]);
  return names;
}

async function tool(server, name, args) {
  const reply = await server.call('tools/call', {name, arguments: args});
  assert.ok(reply.result, `missing result for ${name}`);
  return reply.result;
}

function toolJSON(result) {
  const block = result.content?.find(item => item.type === 'text' && typeof item.text === 'string');
  assert.ok(block, 'missing JSON text result');
  return JSON.parse(block.text);
}
function successful(result) { assert.notEqual(result.isError, true, 'native tool returned error'); }

function control(socket, request, timeout) {
  return new Promise((resolve, reject) => {
    const client = net.createConnection(socket); let body = '';
    const timer = setTimeout(() => { client.destroy(); reject(new Error('control socket timed out')); }, timeout);
    client.setEncoding('utf8');
    client.once('error', reject);
    client.on('data', chunk => { body += chunk; });
    client.once('end', () => { clearTimeout(timer); try { resolve(JSON.parse(body)); } catch { reject(new Error('control reply was not JSON')); } });
    // The native sidecar reads through EOF before replying.
    client.once('connect', () => client.end(JSON.stringify(request)));
  });
}

async function stopAndRemove(server, socket, timeout) {
  await server.stop();
  await until(timeout, 'private control socket removal', () => !fs.existsSync(socket));
  await until(timeout, 'owned Swift helper exit', () => {
    try { process.kill(server.helperPID, 0); return false; }
    catch (error) { if (error.code === 'ESRCH') return true; throw error; }
  });
}

async function closeOnlyTestDocument(fixture, document) {
  let lastError;
  for (const pid of textEditPIDs()) {
    try { exactWindow(fixture, 'close', pid, document); return {closed: true}; } catch (error) { lastError = error; }
  }
  return {closed: false, error: lastError?.message || 'exact test document was not found for close'};
}

async function main(options, stage) {
  const bin = packaged(options.app);
  const root = await fsp.mkdtemp('/private/tmp/yhc-packaged-native-use-');
  await fsp.chmod(root, 0o700);
  const document = path.join(root, 'fixture.txt');
  const receipt = {computer: {}, textedit: {}, cleanup: {}};
  const state = {};
  let fixture; let computer; let textedit;
  try {
    stage.current = 'fixture setup';
    await fsp.writeFile(document, originalText, {mode: 0o600});
    fixture = compileFixture(root);
    const target = await openTestDocument(document, fixture, options.timeout, state);

    stage.current = 'computer MCP';
    const computerDir = path.join(root, 'computer-control');
    await fsp.mkdir(computerDir, {mode: 0o700});
    const computerSocket = path.join(computerDir, 'browser-use.sock');
    computer = startMCP(bin.yhc, ['serve', 'native-use', '--helper', bin.computer, '--window', target.token, '--control-dir', computerDir], options.timeout);
    receipt.computer.tools = await initialize(computer, 'computer');
    const first = toolJSON(await tool(computer, 'observe', {}));
    const field = first.elements.find(element => element.role === 'AXTextArea' && element.value === originalText && element.actions?.includes('type_text'));
    assert.ok(field?.ref, 'missing exact AXTextArea containing the temporary original text');
    const shot = await tool(computer, 'screenshot', {});
    successful(shot); assert.equal(shot.content?.find(item => item.type === 'image')?.mimeType, 'image/jpeg');
    const jpeg = Buffer.from(shot.content.find(item => item.type === 'image').data, 'base64');
    assert.equal(jpeg.readUInt16BE(0), 0xffd8, 'screenshot JPEG header');
    receipt.computer.jpegBytes = jpeg.length;
    assert.match(shot.content?.find(item => item.type === 'text')?.text || '', /observe again after an edit/i);
    receipt.computer.frame = true;
    const changedText = originalText + 'temporary reversible write\n';
    const changedWrite = await tool(computer, 'type_text', {revision: first.revision, ref: field.ref, text: changedText});
    successful(changedWrite);
    const write = toolJSON(changedWrite);
    assert.equal(write.performed, true);
    assert.ok(write.writeReceipt);
    const changed = toolJSON(await tool(computer, 'observe', {}));
    assert.equal(changed.readbackReceipt, write.writeReceipt, 'verified value and AX control must match the write receipt');
    const changedField = changed.elements.find(element => element.role === 'AXTextArea' && element.value === changedText && element.actions?.includes('type_text'));
    assert.ok(changedField?.ref, 'temporary write was not observable');
    successful(await tool(computer, 'type_text', {revision: changed.revision, ref: changedField.ref, text: originalText}));
    const restored = toolJSON(await tool(computer, 'observe', {}));
    assert.ok(restored.elements.some(element => element.role === 'AXTextArea' && element.value === originalText), 'original text was not restored');
    const later = toolJSON(await tool(computer, 'observe', {}));
    assert.equal(later.readbackReceipt, undefined, 'readback receipt must only be emitted once');
    receipt.computer.verifiedReadbackReceipt = true;
    receipt.computer.reversibleWrite = true;
    await stopAndRemove(computer, computerSocket, options.timeout); computer = undefined;
    receipt.computer.eofSocketRemovalAndHelperExit = true;

    stage.current = 'optional appserver mount';
    if (options.mountCheck) {
      const mount = spawnSync(process.execPath, [options.mountCheck, options.app, document, target.token], {encoding: 'utf8', timeout: options.timeout});
      assert.equal(mount.status, 0, mount.stderr || 'mount check failed');
      const parsed = JSON.parse(mount.stdout);
      assert.ok(parsed && typeof parsed === 'object' && !Array.isArray(parsed), 'mount receipt must be a JSON object');
      receipt.mount = parsed;
    }

    stage.current = 'TextEdit MCP';
    const textDir = path.join(root, 'text-control');
    await fsp.mkdir(textDir, {mode: 0o700});
    const textSocket = path.join(textDir, 'browser-use.sock');
    textedit = startMCP(bin.yhc, ['serve', 'native-use', '--helper', bin.textedit, '--document', document, '--control-dir', textDir], options.timeout);
    receipt.textedit.tools = await initialize(textedit, 'textedit');
    const initial = toolJSON(await tool(textedit, 'observe_document', {}));
    assert.equal(initial.text, originalText);
    const status = await control(textSocket, {action: 'status'}, options.timeout);
    const paused = await control(textSocket, {action: 'pause', binding: status}, options.timeout);
    assert.equal(paused.state, 'paused');
    assert.equal((await tool(textedit, 'append_text', {revision: initial.revision, text: 'blocked'})).isError, true);
    const resumed = await control(textSocket, {action: 'resume', binding: paused}, options.timeout);
    assert.equal(resumed.state, 'active');
    assert.equal((await tool(textedit, 'append_text', {revision: initial.revision, text: 'stale'})).isError, true);
    const fresh = toolJSON(await tool(textedit, 'observe_document', {}));
    const appended = await tool(textedit, 'append_text', {revision: fresh.revision, text: '中文 append ✓\n'});
    successful(appended); assert.deepEqual(toolJSON(appended), {appended: true});
    const preview = await control(textSocket, {action: 'preview', binding: resumed}, options.timeout);
    assert.ok(preview.width > 0 && preview.height > 0 && preview.jpeg);
    const after = toolJSON(await tool(textedit, 'observe_document', {}));
    assert.equal(after.text, originalText + '中文 append ✓\n', 'editor readback after Chinese append');
    receipt.textedit.editorReadback = true;
    assert.equal(preview.lastAction, 'append');
    receipt.textedit.frame = [preview.width, preview.height]; receipt.textedit.pauseOldRevisionResumeChineseAppend = true;
    await stopAndRemove(textedit, textSocket, options.timeout); textedit = undefined;
    receipt.textedit.eofSocketRemovalAndHelperExit = true;
    // The product operates on the live document. Autosave timing belongs to TextEdit.
    receipt.autosavedAtDisconnect = (await fsp.readFile(document, 'utf8')).includes('中文 append ✓');
    return receipt;
  } finally {
    // Preserve the failing stage for diagnostics.
    for (const server of [computer, textedit]) if (server) { try { server.child.kill('SIGTERM'); } catch {} }
    if (state.app?.owned) {
      const {pid, start} = state.app;
      const stop = spawnSync(fixture, ['terminate-owned', String(pid), start], {encoding: 'utf8'});
      assert.equal(stop.status, 0, stop.stderr || 'test-owned TextEdit did not stop');
      await until(5000, 'owned TextEdit exit', () => !textEditPIDs().includes(pid));
      receipt.cleanup.ownedTextEditExited = true;
    } else if (state.app) {
      const closed = await closeOnlyTestDocument(fixture, document);
      assert.ok(closed.closed, 'temporary document close was not acknowledged');
      await until(options.timeout, 'temporary window closure', () => textEditPIDs().every(pid => exactWindow(fixture, 'closed', pid, document).closed));
      receipt.cleanup.temporaryDocumentClosed = true;
    }
    await fsp.rm(root, {recursive: true, force: true});
  }
}

const options = parse(process.argv.slice(2));
const stage = {current: 'argument validation'};
main(options, stage).then(async receipt => {
  const output = JSON.stringify(receipt) + '\n';
  if (options.output) await fsp.writeFile(options.output, output, {mode: 0o600});
  process.stdout.write(output);
}).catch(error => {
  console.error('Packaged native acceptance failed at %s: %s', stage.current, error.message.slice(0, 350));
  process.exitCode = 1;
});
