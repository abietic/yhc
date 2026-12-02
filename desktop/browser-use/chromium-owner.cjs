'use strict';

// This process owns exactly one isolated Chromium instance. It intentionally
// never receives user configuration, credentials, or an existing profile.
const { chromium } = require('playwright-core');

const LAUNCH_TIMEOUT_MS = 5000;
const CLOSE_TIMEOUT_MS = 5000;
let browserServer;
let launch;
let nonce;
let stopping;
let started = false;

function send(message) {
  if (process.connected) process.send(message);
}

async function closeServer(server, kill) {
  if (kill) return server.kill();
  let timer;
  const timedOut = new Promise(resolve => {
    timer = setTimeout(resolve, CLOSE_TIMEOUT_MS);
    timer.unref?.();
  });
  try {
    const closed = await Promise.race([server.close().then(() => true), timedOut]);
    if (closed) return;
    await server.kill();
    throw new Error('isolated browser server close timed out');
  } catch (error) {
    await server.kill().catch(() => {});
    throw error;
  } finally {
    clearTimeout(timer);
  }
}

async function stop(kill) {
  if (stopping) return stopping;
  stopping = (async () => {
    let failed = false;
    try {
      // launchServer has an explicit timeout. Waiting here ensures a driver
      // drop cannot make this guardian exit before it kills a just-created
      // Chromium server.
      const server = browserServer || await launch;
      browserServer = undefined;
      if (server) {
        await closeServer(server, kill);
      }
    } catch {
      failed = true;
      send({ type: 'failed', nonce });
    }
    if (!failed) send({ type: 'closed', nonce });
    if (process.connected) process.disconnect();
    process.exit(failed ? 1 : 0);
  })();
  return stopping;
}

function start(message) {
  if (started || stopping || message?.nonce !== nonce) return;
  started = true;
  // The endpoint is capability-bearing and must remain loopback-only.
  launch = chromium.launchServer({ ...message.options, host: '127.0.0.1', timeout: LAUNCH_TIMEOUT_MS });
  void launch.then(server => {
    browserServer = server;
    if (stopping) return stop(true);
    send({ type: 'ready', nonce, endpoint: server.wsEndpoint() });
  }, () => stop(true));
}

process.on('message', message => {
  if (message?.type === 'start' && !started && typeof message.nonce === 'string') {
    nonce = message.nonce;
    start(message);
    return;
  }
  if (message?.nonce !== nonce) return;
  if (message.type === 'close') void stop(false);
  if (message.type === 'kill') void stop(true);
});
process.once('disconnect', () => { void stop(true); });
process.once('SIGINT', () => { void stop(true); });
process.once('SIGTERM', () => { void stop(true); });
