'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const { randomBytes } = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { until } = require('./packaged-cleanup.cjs');

function source(name) {
  return path.join(__dirname, name);
}

function compileReceiptFixture(root) {
  assert.ok(path.isAbsolute(root), 'fixture root must be absolute');
  const contents = path.join(root, 'ReceiptWindow.app/Contents');
  const receiverPath = path.join(contents, 'MacOS/ReceiptWindow');
  fs.mkdirSync(path.dirname(receiverPath), {recursive:true, mode:0o700});
  fs.writeFileSync(path.join(contents, 'Info.plist'), [
    '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>',
    '<key>CFBundleIdentifier</key><string>local.yhc.acceptance-receipt</string>',
    '<key>CFBundleName</key><string>Receipt Window</string>',
    '<key>CFBundleExecutable</key><string>ReceiptWindow</string>',
    '<key>CFBundlePackageType</key><string>APPL</string></dict></plist>',
  ].join(''));
  const pickerPath = path.join(root, 'PickReceiptWindow');
  const cache = path.join(root, 'swift-cache');
  fs.mkdirSync(cache, { recursive:true, mode:0o700 });
  execFileSync('xcrun', ['swiftc', source('ReceiptWindow.swift'), '-o', receiverPath, '-module-cache-path', cache], { timeout:120_000, env:childEnvironment(root) });
  execFileSync('xcrun', ['swiftc', source('PickReceiptWindow.swift'), '-o', pickerPath, '-module-cache-path', cache], { timeout:120_000, env:childEnvironment(root) });
  return { receiverPath, pickerPath };
}

function randomToken() {
  return randomBytes(6).toString('hex').toUpperCase();
}

function childEnvironment(root) {
  const home = path.join(root, 'home');
  const temporary = path.join(root, 'tmp');
  fs.mkdirSync(home, { recursive:true, mode:0o700 });
  fs.mkdirSync(temporary, { recursive:true, mode:0o700 });
  return { PATH:'/usr/bin:/bin:/usr/sbin:/sbin', LANG:'en_US.UTF-8', HOME:home, TMPDIR:temporary };
}

async function stopChild(child) {
  if (!child?.pid) return;
  const exited = () => child.exitCode !== null || child.signalCode !== null;
  if (exited()) return;
  child.kill('SIGTERM');
  try {
    await until(exited, 'receipt window to exit', undefined, 3000);
  } catch {
    if (!exited()) child.kill('SIGKILL');
    await until(exited, 'receipt process to exit', undefined, 3000);
  }
}

function chooseReceiptWindow({ pickerPath, pickerPID, title }) {
  assert.ok(path.isAbsolute(pickerPath), 'picker path must be absolute');
  assert.ok(Number.isSafeInteger(pickerPID) && pickerPID > 0, 'picker pid is invalid');
  assert.match(title, /^YHC Receipt [A-F0-9]{8}$/);
  const root = path.dirname(pickerPath);
  execFileSync(pickerPath, [String(pickerPID), title], { timeout: 30_000, stdio: 'ignore', env:childEnvironment(root) });
}

async function startReceiptFixture(root, compiled) {
  assert.ok(path.isAbsolute(root), 'fixture root must be absolute');
  assert.ok(compiled?.receiverPath && compiled?.pickerPath, 'compiled receipt fixture is missing');
  const title = `YHC Receipt ${randomBytes(4).toString('hex').toUpperCase()}`;
  const number = `YH-${randomToken()}`;
  const statePath = path.join(root, 'receipt-window.json');
  let receiver;
  try {
    receiver = spawn(compiled.receiverPath, [root, title], { stdio: 'ignore', env:childEnvironment(root) });
  } catch (error) {
    throw new Error(`could not start receipt window: ${error.message}`);
  }
  let startupError;
  receiver.once('error', error => { startupError = error; });
  let server;
  let closed = false;
  try {
    await until(() => {
      if (startupError) throw new Error(`receipt window failed to start: ${startupError.message}`);
      if (receiver.exitCode !== null || receiver.signalCode !== null) throw new Error('receipt window exited before startup');
      return fs.existsSync(statePath);
    }, 'receipt window');
    const readField = () => {
      const state = JSON.parse(fs.readFileSync(statePath, 'utf8'));
      assert.equal(typeof state.value, 'string', 'receipt value is malformed');
      assert.ok(Array.isArray(state.changes) && state.changes.every(value => typeof value === 'string'), 'receipt changes are malformed');
      return { value: state.value, changes: state.changes.length };
    };
    assert.deepEqual(readField(), { value: '', changes: 0 });
    server = http.createServer((request, response) => {
      if (request.method !== 'GET' || request.url !== '/') {
        response.writeHead(404).end();
        return;
      }
      response.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
      response.end(`<!doctype html><title>本地单据</title><main>编号 <output>${number}</output></main>`);
    });
    await new Promise((resolve, reject) => server.listen(0, '127.0.0.1', resolve).once('error', reject));
    const address = server.address();
    assert.ok(address && typeof address === 'object' && address.port > 0, 'receipt server did not bind');
    return {
      number,
      port: address.port,
      title,
      readField,
      async close() {
        if (closed) return;
        closed = true;
        server.closeAllConnections();
        await Promise.all([
          stopChild(receiver),
          new Promise(resolve => server.close(resolve)),
        ]);
      },
    };
  } catch (error) {
    if (server) {
      server.closeAllConnections();
      await new Promise(resolve => server.close(resolve));
    }
    await stopChild(receiver);
    throw error;
  }
}

module.exports = { chooseReceiptWindow, compileReceiptFixture, startReceiptFixture };
