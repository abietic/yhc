import assert from 'node:assert/strict';
import fs from 'node:fs';
import fsp from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { fork } from 'node:child_process';
import { once } from 'node:events';
import { EventEmitter } from 'node:events';

const owner = fs.readFileSync(new URL('../browser-use/chromium-owner.cjs', import.meta.url), 'utf8');
const client = fs.readFileSync(new URL('../browser-use/owner-client.cjs', import.meta.url), 'utf8');
const require = createRequire(import.meta.url);
const { startChromiumOwner } = require('../browser-use/owner-client.cjs');

const executable = fileURLToPath(new URL('./fixtures/synthetic-chromium.cjs', import.meta.url));

test('isolated Chromium guardian uses an anonymous DevTools pipe and private profile', () => {
  assert.match(owner, /--remote-debugging-pipe/);
  assert.match(owner, /chromium-profile-/);
  assert.match(owner, /stdio: \['ignore', 'ignore', 'ignore', 'pipe', 'pipe'\]/);
  assert.doesNotMatch(owner, /playwright-core|launchServer|wsEndpoint|--remote-debugging-port/);
});

test('owner client exposes bounded raw CDP transport without a TCP endpoint', () => {
  assert.match(client, /COMMAND_TIMEOUT_MS/);
  assert.match(client, /send\(method, params = \{\}, sessionId = ''\)/);
  assert.match(client, /isConnected/);
  assert.doesNotMatch(client, /ws:\/\/|playwright-core/);
});

test('guardian forwards CDP replies and events and removes its disposable profile on close', async t => {
  const root = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-owner-test-'));
  t.after(() => fsp.rm(root, { recursive: true, force: true }));
  await fsp.chmod(root, 0o700);
  const owner = await startChromiumOwner({ executablePath: executable, controlDir: root, headless: true, args: [] });
  try {
    const connection = await owner.connect();
    let message;
    connection.on('event', event => { message = event; });
    const reply = await connection.send('Synthetic.command', { text: '预览' }, 'tab-1');
    assert.deepEqual(reply, { ok: true });
    await t.waitFor(() => assert.ok(message));
    assert.deepEqual(message, {
      method: 'Synthetic.event',
      params: { method: 'Synthetic.command', text: '预览' },
      sessionId: 'tab-1',
    });
  } finally {
    await owner.close();
  }
  assert.equal(fs.readdirSync(root).some(name => name.startsWith('chromium-profile-')), false);
});

test('failed executable startup removes the created disposable profile', async () => {
  const root = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-owner-test-'));
  await fsp.chmod(root, 0o700);
  await assert.rejects(
    startChromiumOwner({ executablePath: path.join(root, 'missing-browser'), controlDir: root, args: [] }),
    /owner exited|timed out|isolated browser/i,
  );
  await new Promise(resolve => setTimeout(resolve, 40));
  assert.equal(fs.readdirSync(root).some(name => name.startsWith('chromium-profile-')), false);
  await fsp.rm(root, { recursive: true, force: true });
});

test('driver disconnect during startup reaps the owned process and profile', async () => {
  const root = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-owner-test-'));
  await fsp.chmod(root, 0o700);
  const guardian = fork(new URL('../browser-use/chromium-owner.cjs', import.meta.url), [], {
    stdio: ['ignore', 'ignore', 'ignore', 'ipc'],
  });
  const exited = once(guardian, 'exit');
  guardian.send({ type: 'start', nonce: 'test', options: { executablePath: executable, controlDir: root, headless: true, args: [] } });
  guardian.disconnect();
  await exited;
  await new Promise(resolve => setTimeout(resolve, 40));
  assert.equal(fs.readdirSync(root).some(name => name.startsWith('chromium-profile-')), false);
  await fsp.rm(root, { recursive: true, force: true });
});

test('unexpected guardian exit notifies the driver through disconnect', async () => {
  const child = new EventEmitter();
  child.connected = true;
  child.exitCode = null;
  child.signalCode = null;
  child.send = (message, callback) => {
    callback?.();
    if (message.type === 'start') setImmediate(() => child.emit('message', { type: 'ready', nonce: message.nonce }));
    return true;
  };
  child.kill = () => { child.exitCode = 1; child.emit('exit'); };
  const owner = await startChromiumOwner({}, { fork: () => child });
  const connection = await owner.connect();
  const disconnected = new Promise(resolve => connection.on('disconnect', resolve));
  child.emit('disconnect');
  await disconnected;
  assert.equal(connection.isConnected(), false);
});
