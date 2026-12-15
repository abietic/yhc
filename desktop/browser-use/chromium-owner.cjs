'use strict';

const { spawn } = require('node:child_process');
const fs = require('node:fs/promises');
const path = require('node:path');

const MAX_MESSAGE_BYTES = 12 * 1024 * 1024;
const MAX_PENDING_WRITES = 32;
const CLOSE_TIMEOUT_MS = 5_000;
let nonce = '';
let browser;
let profile = '';
let stopping;
let input = Buffer.alloc(0);
let peerConnected = true;
let browserClosed = Promise.resolve();
let resolveBrowserClosed;

function send(message) {
  if (peerConnected && process.connected) process.send({ ...message, nonce }, () => {});
}

function finish() {
  send({ type: 'closed' });
  if (process.connected) process.disconnect();
}

function privateDirectory(directory) {
  if (typeof directory !== 'string' || !path.isAbsolute(directory)) throw new Error('private control directory required');
  return fs.lstat(directory).then(stat => {
    if (!stat.isDirectory() || stat.isSymbolicLink() || stat.uid !== process.getuid() || (stat.mode & 0o077)) {
      throw new Error('private control directory required');
    }
    return directory;
  });
}

function resolveExecutable(executablePath) {
  if (typeof executablePath === 'string' && path.isAbsolute(executablePath)) return executablePath;
  if (process.platform === 'darwin') return '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
  if (process.platform === 'linux') return 'google-chrome';
  throw new Error('isolated Chromium is unavailable');
}

function browserExited() {
  return browser ? browserClosed : Promise.resolve();
}

function signalBrowser(signal) {
  if (!browser || browser.exitCode !== null || browser.signalCode !== null) return;
  if (process.platform !== 'win32' && browser.pid) {
    try { process.kill(-browser.pid, signal); return; } catch { /* exited before group was ready */ }
  }
  browser.kill(signal);
}

async function removeProfile() {
  if (!profile) return;
  const current = profile;
  profile = '';
  await fs.rm(current, { recursive: true, force: true, maxRetries: 3, retryDelay: 50 }).catch(() => {});
}

async function stop(force) {
  if (stopping) return stopping;
  stopping = (async () => {
    const exited = browserExited();
    signalBrowser(force ? 'SIGKILL' : 'SIGTERM');
    const timer = setTimeout(() => signalBrowser('SIGKILL'), CLOSE_TIMEOUT_MS);
    timer.unref?.();
    await exited;
    clearTimeout(timer);
    await removeProfile();
  })();
  return stopping;
}

function writePipe(payload) {
  if (!browser || browser.exitCode !== null || browser.signalCode !== null) return false;
  const data = Buffer.from(JSON.stringify(payload) + '\0');
  if (data.length > MAX_MESSAGE_BYTES || browser.stdio[3].writableLength > MAX_PENDING_WRITES * MAX_MESSAGE_BYTES) return false;
  browser.stdio[3].write(data, error => { if (error) void stop(true); });
  return true;
}

function command(message) {
  if (!Number.isSafeInteger(message.id) || typeof message.method !== 'string' || message.method.length > 256) return;
  const params = message.params && typeof message.params === 'object' ? message.params : {};
  const payload = { id: message.id, method: message.method, params };
  if (typeof message.sessionId === 'string' && message.sessionId) payload.sessionId = message.sessionId;
  if (!writePipe(payload)) send({ type: 'reply', id: message.id, error: true });
}

function parsePipe(chunk) {
  input = Buffer.concat([input, chunk]);
  if (input.length > MAX_MESSAGE_BYTES) return void stop(true);
  for (;;) {
    const end = input.indexOf(0);
    if (end < 0) return;
    const raw = input.subarray(0, end);
    input = input.subarray(end + 1);
    try {
      const message = JSON.parse(raw.toString('utf8'));
      if (Number.isSafeInteger(message.id)) send({ type: 'reply', id: message.id, result: message.result, error: Boolean(message.error) });
      else if (typeof message.method === 'string') send({ type: 'event', method: message.method, params: message.params || {}, sessionId: message.sessionId || '' });
    } catch { void stop(true); return; }
  }
}

async function start(message) {
  const options = message.options || {};
  const directory = await privateDirectory(options.controlDir);
  profile = await fs.mkdtemp(path.join(directory, 'chromium-profile-'));
  if (!peerConnected || stopping) { await removeProfile(); return; }
  await fs.chmod(profile, 0o700);
  if (!peerConnected || stopping) { await removeProfile(); return; }
  const args = ['--remote-debugging-pipe', `--user-data-dir=${profile}`, '--no-first-run', '--no-default-browser-check'];
  const executable = resolveExecutable(options.executablePath);
  // This process owns a disposable profile. Electron's test switch does not
  // reach the separately spawned Chrome for Testing process on macOS.
  if (process.platform === 'darwin' &&
      executable.endsWith('/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing')) {
    args.push('--use-mock-keychain');
  }
  if (options.headless) args.push('--headless=new');
  if (Array.isArray(options.args)) args.push(...options.args.filter(arg => typeof arg === 'string' && arg.length <= 4096));
  args.push('--no-startup-window');
  // The guardian is a detached process-group leader. Keep Chromium in that
  // group so a final owner-group kill cannot leave it behind.
  browserClosed = new Promise(resolve => { resolveBrowserClosed = resolve; });
  browser = spawn(executable, args, { stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe'] });
  browser.stdio[3].on('error', () => { void stop(true); });
  browser.stdio[4].on('error', () => { void stop(true); });
  browser.stdio[4].on('data', parsePipe);
  browser.once('error', () => {
    void removeProfile().then(() => {
      send({ type: 'failed' });
      finish();
      resolveBrowserClosed?.();
    });
  });
  browser.once('exit', async () => {
    browser.stdio[3].destroy();
    browser.stdio[4].destroy();
    await removeProfile();
    finish();
    resolveBrowserClosed?.();
  });
  await new Promise((resolve, reject) => {
    browser.once('spawn', resolve);
    browser.once('error', reject);
  });
  if (!peerConnected || stopping) return stop(true);
  send({ type: 'ready' });
}

process.on('message', message => {
  if (message?.type === 'start' && !nonce && typeof message.nonce === 'string') {
    nonce = message.nonce;
    void start(message).catch(() => { send({ type: 'failed' }); void stop(true); });
    return;
  }
  if (message?.nonce !== nonce) return;
  if (message.type === 'command') command(message);
  if (message.type === 'close') void stop(false).then(finish);
  if (message.type === 'kill') void stop(true);
});
process.once('disconnect', () => { peerConnected = false; void stop(true); });
process.once('SIGINT', () => { peerConnected = false; void stop(true); });
process.once('SIGTERM', () => { peerConnected = false; void stop(true); });
