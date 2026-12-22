'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawn, spawnSync } = require('node:child_process');
const { createHash, randomBytes } = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { until } = require('./packaged-cleanup.cjs');

function source(name) {
  return path.join(__dirname, name);
}

function compileReceiptFixture(root, {pixels = false} = {}) {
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
  const pixelPath = path.join(root, 'PixelReceipt');
  const cache = path.join(root, 'swift-cache');
  fs.mkdirSync(cache, { recursive:true, mode:0o700 });
  execFileSync('xcrun', ['swiftc', source('ReceiptWindow.swift'), source('ReceiptReadiness.swift'), '-o', receiverPath, '-module-cache-path', cache], { timeout:120_000, env:childEnvironment(root) });
  execFileSync('xcrun', ['swiftc', source('PickerSteps.swift'), source('PickReceiptWindow.swift'), '-o', pickerPath, '-module-cache-path', cache], { timeout:120_000, env:childEnvironment(root) });
  if (pixels) execFileSync('xcrun', ['swiftc', source('PixelReceipt.swift'), '-o', pixelPath, '-module-cache-path', cache], { timeout:120_000, env:childEnvironment(root) });
  return { receiverPath, pickerPath, pixelPath };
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

function chooseReceiptWindow({ pickerPath, pickerPID, title, receipt }) {
  assert.ok(path.isAbsolute(pickerPath), 'picker path must be absolute');
  assert.ok(Number.isSafeInteger(pickerPID) && pickerPID > 0, 'picker pid is invalid');
  assert.match(title, /^YHC Receipt [A-F0-9]{8}$/);
  const root = path.dirname(pickerPath);
  const child = spawnSync(pickerPath, [String(pickerPID), title], {
    timeout:30_000, encoding:'utf8', maxBuffer:4096, stdio:['ignore','pipe','ignore'], env:childEnvironment(root),
  });
  // Whitelist the diagnostic protocol. Never persist stdout, argv or AX labels.
  const trace = [];
  (receipt.pickers ??= []).push(trace);
  const stages = ['popup','target','selection','allow'];
  for (const line of (child.stdout || '').split('\n')) {
    const m = /^(popup|target|selection|allow) (one|empty|missing|multiple|pressFailed|mismatch) (\d{1,5})$/.exec(line);
    if (!m || m[1] !== stages[trace.length]) break;
    trace.push({stage:m[1], result:m[2], elapsedMs:Number(m[3])});
    if (m[2] !== 'one') break;
  }
  if (child.error || child.status !== 0 || trace.length !== stages.length || trace.at(-1).result !== 'one') {
    throw Object.assign(new Error('receipt window selection failed'), {status:child.status});
  }
}

const samples = {
  fixed: ['B8B88BB8088B','000D0D00D000','EFFEFFFEFEFF','116611611661','AA444AA4A44A','5B35B8B3B55B'],
  offset: ['BA19C77E2F06'],
};

function sampleToken(suite, index) {
  if (!suite || suite === 'recovery') return randomToken();
  assert.ok(Object.hasOwn(samples, suite) && samples[suite][index - 1], 'unknown receipt sample');
  return samples[suite][index - 1];
}

function pixelDocument(suite) {
  const shift = suite === 'offset' ? ' style="margin-left:300px"' : '';
  return '<!doctype html><meta charset="utf-8"><title>本地单据</title><main><h1>单据编号</h1><img' + shift + ' src="/receipt.png" width="960" height="160" alt="单据图片"></main>';
}

function orderDocument(rows) {
  return '<!doctype html><meta charset="utf-8"><title>本地订单</title><main><h1>待处理订单</h1><table><thead><tr><th>订单编号</th><th>状态</th></tr></thead><tbody>' +
    rows.map(row => `<tr><td>${row.number}</td><td>${row.status}</td></tr>`).join('') +
    '</tbody></table></main>';
}

async function startReceiptFixture(root, compiled, {pixels = false, orders = false, suite, index} = {}) {
  assert.ok(path.isAbsolute(root), 'fixture root must be absolute');
  assert.ok(compiled?.receiverPath && compiled?.pickerPath, 'compiled receipt fixture is missing');
  const title = `YHC Receipt ${randomBytes(4).toString('hex').toUpperCase()}`;
  const number = `YH-${sampleToken(suite, index)}`;
  const decoyNumber = orders ? `YH-${randomToken()}` : undefined;
  assert.ok(!orders || decoyNumber !== number, 'order numbers must be distinct');
  const rows = orders ? [
    {number, status:'待审核'},
    {number:decoyNumber, status:'已批准'},
  ] : undefined;
  if (rows && (randomBytes(1)[0] & 1)) rows.reverse();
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
    const pixel = pixels ? execFileSync(compiled.pixelPath, [], {
      input: number, maxBuffer: 2 * 1024 * 1024, timeout:10_000, env:childEnvironment(root),
    }) : undefined;
    if (pixel) {
      assert.ok(pixel.subarray(0, 8).equals(Buffer.from('89504e470d0a1a0a', 'hex')), 'pixel fixture is not PNG');
      assert.ok(!pixel.includes(Buffer.from(number)), 'pixel fixture leaks the number as text');
      assert.ok(!pixelDocument(suite).includes(number), 'pixel page leaks the number as text');
    }
    server = http.createServer((request, response) => {
      if (request.method !== 'GET') {
        response.writeHead(404).end();
        return;
      }
      if (pixels && request.url === '/receipt.png') {
        response.writeHead(200, { 'content-type': 'image/png', 'cache-control': 'no-store' }).end(pixel);
        return;
      }
      if (request.url !== '/') {
        response.writeHead(404).end();
        return;
      }
      response.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
      response.end(pixels ? pixelDocument(suite) : orders ? orderDocument(rows) : `<!doctype html><title>本地单据</title><main>编号 <output>${number}</output></main>`);
    });
    await new Promise((resolve, reject) => server.listen(0, '127.0.0.1', resolve).once('error', reject));
    const address = server.address();
    assert.ok(address && typeof address === 'object' && address.port > 0, 'receipt server did not bind');
    return {
      number,
      decoyNumber,
      pixelSHA256: pixel && createHash('sha256').update(pixel).digest('hex'),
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

module.exports = { sampleToken, pixelDocument, chooseReceiptWindow, compileReceiptFixture, startReceiptFixture };
