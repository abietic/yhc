import assert from 'node:assert/strict';
import { chmod, mkdtemp, rm } from 'node:fs/promises';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import control from '../browser_control.cjs';

test('browser control rejects a reply that exposes page query data', { skip: process.platform === 'win32' }, async (t) => {
  const directory = await mkdtemp(path.join(os.tmpdir(), 'yhc-control-client-'));
  await chmod(directory, 0o700);
  const socketPath = path.join(directory, 'browser-use.sock');
  const server = net.createServer(socket => socket.on('data', () => socket.end(JSON.stringify({
    state: 'active', origin: 'http://127.0.0.1:4173', page: '/?secret=1', session: 's', epoch: 0,
  }))));
  await new Promise((resolve, reject) => server.listen(socketPath, resolve).once('error', reject));
  await chmod(socketPath, 0o600);
  t.after(async () => {
    await new Promise(resolve => server.close(resolve));
    await rm(directory, { recursive: true, force: true });
  });
  await assert.rejects(() => control.browserControl(directory, 'status'), /invalid response/);
  await assert.rejects(
    () => control.browserControl(directory, 'pause', { session: 's', epoch: -1 }),
    /require a current session and epoch/,
  );
});

test('browser control requires an absolute private directory', { skip: process.platform === 'win32' }, async (t) => {
  await assert.rejects(() => control.browserControl('relative', 'status'), /absolute path/);
  const directory = await mkdtemp(path.join(os.tmpdir(), 'yhc-control-mode-'));
  t.after(() => rm(directory, { recursive: true, force: true }));
  await chmod(directory, 0o755);
  await assert.rejects(() => control.browserControl(directory, 'status'), /private and owned/);
});
