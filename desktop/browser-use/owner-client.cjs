'use strict';

const { fork } = require('node:child_process');
const crypto = require('node:crypto');
const path = require('node:path');

const START_TIMEOUT_MS = 12_000;
const COMMAND_TIMEOUT_MS = 8_000;
const MAX_PENDING_COMMANDS = 64;

function ownerPath() { return path.join(__dirname, 'chromium-owner.cjs'); }

function startChromiumOwner(options, dependencies = {}) {
  const spawn = dependencies.fork || fork;
  const child = spawn(dependencies.ownerPath || ownerPath(), [], {
    detached: process.platform !== 'win32', stdio: ['ignore', 'ignore', 'ignore', 'ipc'],
  });
  const nonce = crypto.randomUUID();
  const events = new Set();
  const disconnects = new Set();
  const pending = new Map();
  let nextID = 0;
  let closed = false;
  let ready = false;
  let closePromise;
  let exitResolve;
  const exited = new Promise(resolve => { exitResolve = resolve; });

  function failPending(error) {
    for (const entry of pending.values()) {
      clearTimeout(entry.timer);
      entry.reject(error);
    }
    pending.clear();
  }
  function send(message) {
    if (closed || !child.connected) return Promise.reject(new Error('isolated browser is closed'));
    return new Promise((resolve, reject) => child.send({ ...message, nonce }, error => error ? reject(error) : resolve()));
  }
  function emit(message) {
    for (const listener of events) listener({ method: message.method, params: message.params, sessionId: message.sessionId });
  }
  function emitDisconnect() {
    for (const listener of disconnects) listener();
  }
  function killOwnerGroup() {
    if (child.exitCode !== null || child.signalCode !== null) return;
    if (process.platform !== 'win32' && child.pid) {
      try { process.kill(-child.pid, 'SIGKILL'); return; } catch { /* fallback below */ }
    }
    child.kill('SIGKILL');
  }
  const connection = Object.freeze({
    isConnected: () => ready && !closed && child.connected,
    on(name, listener) {
      if (name === 'event' && typeof listener === 'function') events.add(listener);
      if (name === 'disconnect' && typeof listener === 'function') disconnects.add(listener);
    },
    off(name, listener) {
      if (name === 'event') events.delete(listener);
      if (name === 'disconnect') disconnects.delete(listener);
    },
    send(method, params = {}, sessionId = '') {
      if (pending.size >= MAX_PENDING_COMMANDS) return Promise.reject(new Error('too many pending DevTools commands'));
      if (typeof method !== 'string' || method.length > 256) return Promise.reject(new Error('invalid DevTools method'));
      const id = ++nextID;
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => { pending.delete(id); reject(new Error(method + ' timed out')); }, COMMAND_TIMEOUT_MS);
        timer.unref?.();
        pending.set(id, { resolve, reject, timer, method });
        send({ type: 'command', id, method, params, sessionId }).catch(error => {
          const entry = pending.get(id);
          if (entry) { clearTimeout(entry.timer); pending.delete(id); entry.reject(error); }
        });
      });
    },
  });
  return new Promise((resolve, reject) => {
    let timer = setTimeout(() => finish(new Error('isolated browser owner timed out')), START_TIMEOUT_MS);
    timer.unref?.();
    let settled = false;
    function finish(error) {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      if (error) {
        const cleanup = child.connected
          ? new Promise(resolve => child.send({ type: 'kill', nonce }, () => resolve()))
          : Promise.resolve();
        closed = true;
        failPending(error);
        void cleanup.finally(() => {
          const killTimer = setTimeout(killOwnerGroup, START_TIMEOUT_MS);
          killTimer.unref?.();
          exited.finally(() => clearTimeout(killTimer));
        });
        reject(error);
      }
      else resolve({
        connect: async () => connection,
        close: async () => {
          if (closePromise) return closePromise;
          closePromise = (async () => {
            if (!closed) await send({ type: 'close' }).catch(() => {});
            const timeout = setTimeout(killOwnerGroup, START_TIMEOUT_MS);
            timeout.unref?.();
            await exited;
            clearTimeout(timeout);
          })();
          return closePromise;
        },
      });
    }
    child.on('message', message => {
      if (!message || message.nonce !== nonce) return;
      if (message.type === 'ready') { ready = true; finish(); return; }
      if (message.type === 'closed') { disconnected(); return; }
      if (message.type === 'event') { emit(message); return; }
      if (message.type !== 'reply') return;
      const entry = pending.get(message.id);
      if (!entry) return;
      pending.delete(message.id);
      clearTimeout(entry.timer);
      if (message.error) entry.reject(new Error(entry.method + ' failed'));
      else entry.resolve(message.result);
    });
    function disconnected() {
      const unexpected = !closed;
      closed = true;
      failPending(new Error('isolated browser exited'));
      exitResolve();
      if (unexpected) emitDisconnect();
      if (!settled) finish(new Error('isolated browser owner exited'));
    }
    child.once('exit', disconnected);
    child.once('disconnect', disconnected);
    child.once('error', error => finish(error));
    send({ type: 'start', options }).catch(finish);
  });
}

module.exports = { startChromiumOwner };
