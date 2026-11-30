'use strict';

const fsp = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');

const MAX_REQUEST_BYTES = 512;
const MAX_RESPONSE_BYTES = 1024;
const REQUEST_TIMEOUT_MS = 5000;

function validBinding(value) {
  return value && typeof value === 'object' &&
    typeof value.session === 'string' && /^[a-zA-Z0-9-]{1,64}$/.test(value.session) &&
    Number.isSafeInteger(value.epoch) && value.epoch >= 0;
}

function validPage(page, origin) {
  if (page === null) return true;
  if (typeof page !== 'string' || !page.startsWith('/') || page.startsWith('//')) return false;
  const url = new URL(page, origin);
  return url.origin === origin && url.pathname === page && !url.search && !url.hash;
}

function validReply(value) {
  if (!value || typeof value !== 'object' || !['active', 'pausing', 'paused'].includes(value.state)) return false;
  if (!validBinding(value) || typeof value.origin !== 'string') return false;
  try {
    const origin = new URL(value.origin);
    if (origin.protocol !== 'http:' || origin.hostname !== '127.0.0.1' || !origin.port ||
      origin.origin !== value.origin) return false;
    return validPage(value.page, origin.origin);
  } catch (_) {
    return false;
  }
}

async function privateSocketPath(controlDir) {
  if (!path.isAbsolute(controlDir)) throw new Error('control directory must be an absolute path');
  const directory = await fsp.lstat(controlDir);
  if (!directory.isDirectory() || directory.uid !== process.getuid() || (directory.mode & 0o077)) {
    throw new Error('control directory must be private and owned by this user');
  }
  const socketPath = path.join(controlDir, 'browser-use.sock');
  const socket = await fsp.lstat(socketPath);
  if (!socket.isSocket() || socket.uid !== process.getuid() || (socket.mode & 0o077)) {
    throw new Error('browser-use control socket must be private and owned by this user');
  }
  return socketPath;
}

async function exchange(controlDir, request) {
  const socketPath = await privateSocketPath(controlDir);
  return new Promise((resolve, reject) => {
    const socket = net.createConnection({ path: socketPath, allowHalfOpen: true });
    let output = '';
    let settled = false;
    const finish = (error, value) => {
      if (settled) return;
      settled = true;
      clearTimeout(timeout);
      socket.destroy();
      if (error) reject(error);
      else resolve(value);
    };
    const timeout = setTimeout(() => finish(new Error('browser-use control request timed out')), REQUEST_TIMEOUT_MS);
    socket.once('connect', () => socket.end(request));
    socket.on('data', data => {
      output += data;
      if (Buffer.byteLength(output) > MAX_RESPONSE_BYTES) finish(new Error('browser-use control response exceeds the size limit'));
    });
    socket.setEncoding('utf8');
    socket.once('end', () => finish(null, output.trim()));
    socket.once('close', () => finish(new Error('Browser control connection closed.')));
    socket.once('error', () => finish(new Error('Browser control unavailable.')));
  });
}

async function browserControl(controlDir, action, binding) {
  if (!['status', 'pause', 'resume'].includes(action)) throw new Error('Invalid control action.');
  const request = { action };
  if (action !== 'status') {
    if (!validBinding(binding)) throw new Error('pause and resume require a current session and epoch');
    request.binding = { session: binding.session, epoch: binding.epoch };
  }
  const output = await exchange(controlDir, JSON.stringify(request));
  const reply = JSON.parse(output);
  if (reply?.error) throw new Error('Request rejected; refresh the current browser status.');
  if (!validReply(reply)) throw new Error('browser-use control returned an invalid response');
  const { state, origin, page, session, epoch } = reply;
  if (action !== 'status' && (session !== binding.session || epoch !== binding.epoch + 1 ||
      state !== (action === 'pause' ? 'paused' : 'active'))) {
    throw new Error('Unexpected browser control acknowledgement.');
  }
  return { state, origin, page, session, epoch };
}

async function control(controlDir, command) {
  if (!['pause', 'resume'].includes(command)) throw new Error('control command must be pause or resume');
  const reply = await exchange(path.resolve(controlDir), command);
  if (reply.startsWith('error: ')) throw new Error(reply.slice(7));
  if (reply !== (command === 'pause' ? 'paused' : 'resumed')) throw new Error('Invalid control reply.');
  return reply;
}

module.exports = { browserControl, control, MAX_REQUEST_BYTES };
