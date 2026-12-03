'use strict';

const fsp = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');

const MAX_REQUEST_BYTES = 512;
const MAX_PREVIEW_INPUT_BYTES = 32 * 1024;
const MAX_RESPONSE_BYTES = 1024;
const MAX_PREVIEW_RESPONSE_BYTES = 2 * 1024 * 1024;
const REQUEST_TIMEOUT_MS = 5000;
const inputKeys = new Set(['Enter', 'Tab', 'Shift+Tab', 'Backspace', 'Delete', 'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'Escape']);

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

function validReply(value, kind = 'preview') {
  if (!value || typeof value !== 'object' || !['active', 'pausing', 'paused'].includes(value.state)) return false;
  if (!validBinding(value)) return false;
  if (kind === 'chrome') {
    if (value.kind !== 'chrome' || value.state !== 'active' || value.epoch !== 0) return false;
    if (value.origin === undefined && value.page === undefined) return true;
    try {
      const url = new URL(value.origin);
      return ['https:', 'http:'].includes(url.protocol) && url.origin === value.origin && url.host.length <= 255 &&
        typeof value.page === 'string' && value.page.length <= 1024 && validPage(value.page, url.origin);
    } catch { return false; }
  }
  if (kind === 'textedit' || kind === 'computer') return value.kind === kind;
  if (value.kind === 'computer' || value.kind === 'textedit' || value.kind === 'chrome' || typeof value.origin !== 'string') return false;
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

async function exchange(controlDir, request, maximumResponseBytes = MAX_RESPONSE_BYTES, maximumRequestBytes = MAX_REQUEST_BYTES) {
  if (Buffer.byteLength(request) > maximumRequestBytes) throw new Error('browser-use control request exceeds the size limit');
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
      if (Buffer.byteLength(output) > maximumResponseBytes) finish(new Error('browser-use control response exceeds the size limit'));
    });
    socket.setEncoding('utf8');
    socket.once('end', () => finish(null, output.trim()));
    socket.once('close', () => finish(new Error('Browser control connection closed.')));
    socket.once('error', () => finish(new Error('Browser control unavailable.')));
  });
}

function validPreviewInput(input) {
  if (!input || typeof input !== 'object' || !Number.isSafeInteger(input.document) || input.document < 0) return false;
  const point = value => typeof value === 'number' && Number.isFinite(value) && value >= 0;
  if (input.kind === 'click') return point(input.x) && point(input.y);
  if (input.kind === 'wheel') return point(input.x) && point(input.y) && typeof input.deltaY === 'number' && Number.isFinite(input.deltaY) && Math.abs(input.deltaY) <= 4096;
  if (input.kind === 'text') return typeof input.text === 'string' && input.text.length > 0 && input.text.length <= 4096;
  return input.kind === 'key' && typeof input.key === 'string' && inputKeys.has(input.key);
}

function validPreview(value, binding, kind) {
  if (!value || typeof value !== 'object' || !validReply(value, kind) || value.state !== 'active' && value.state !== 'paused') return false;
  if (value.session !== binding.session || value.epoch !== binding.epoch || !Number.isSafeInteger(value.document) || value.document < 0 ||
      !Number.isSafeInteger(value.width) || !Number.isSafeInteger(value.height) || value.width < 1 || value.width > 4096 || value.height < 1 || value.height > 4096 ||
      typeof value.jpeg !== 'string' || value.jpeg.length === 0 || !/^[A-Za-z0-9+/]*={0,2}$/.test(value.jpeg) || Buffer.byteLength(value.jpeg, 'base64') > 1024 * 1024) return false;
  if (value.marker !== null && (!value.marker || !['click', 'type', 'drag'].includes(value.marker.kind) ||
      typeof value.marker.x !== 'number' || !Number.isFinite(value.marker.x) || typeof value.marker.y !== 'number' || !Number.isFinite(value.marker.y))) return false;
  return true;
}

async function browserControl(controlDir, action, binding, kind = 'preview') {
  if (!['status', 'pause', 'resume'].includes(action)) throw new Error('Invalid control action.');
  if ((kind === 'chrome' || kind === 'computer') && action !== 'status') throw new Error('Chrome preview is view-only.');
  const request = { action };
  if (action !== 'status') {
    if (!validBinding(binding)) throw new Error('pause and resume require a current session and epoch');
    request.binding = { session: binding.session, epoch: binding.epoch };
  }
  const output = await exchange(controlDir, JSON.stringify(request), kind === 'chrome' ? 4096 : MAX_RESPONSE_BYTES);
  const reply = JSON.parse(output);
  if (reply?.error) throw new Error('Request rejected; refresh the current browser status.');
  if (!validReply(reply, kind)) throw new Error('browser-use control returned an invalid response');
  const { state, origin, page, session, epoch } = reply;
  if (action !== 'status' && (session !== binding.session || epoch !== binding.epoch + 1 ||
      state !== (action === 'pause' ? 'paused' : 'active'))) {
    throw new Error('Unexpected browser control acknowledgement.');
  }
  if (kind === 'textedit' || kind === 'computer') return {kind, state, session, epoch};
  if (kind === 'chrome') return {kind, state, session, epoch, origin, page};
  return {state, origin, page, session, epoch};
}

async function previewFrame(controlDir, binding, kind = 'preview') {
  if (!validBinding(binding)) throw new Error('preview requires a current session and epoch');
  const reply = JSON.parse(await exchange(controlDir, JSON.stringify({ action: 'preview', binding }), MAX_PREVIEW_RESPONSE_BYTES));
  if (reply?.error) throw new Error('Preview unavailable. Refresh before continuing.');
  if (!validPreview(reply, binding, kind)) throw new Error('preview returned an invalid response');
  if (kind === 'textedit' || kind === 'computer' || kind === 'chrome') {
    const {state, session, epoch, document, width, height, jpeg} = reply;
    const frame = {kind, state, session, epoch, document, width, height, jpeg, marker:null};
    if (kind === 'textedit') frame.lastAction = reply.lastAction === 'append' ? 'append' : null;
    else if (reply.origin) Object.assign(frame, {origin:reply.origin, page:reply.page});
    return frame;
  }
  return reply;
}

async function releasePreviewInput(controlDir, binding) {
  if (!validBinding(binding)) throw new Error('Invalid preview owner.');
  const reply = JSON.parse(await exchange(controlDir, JSON.stringify({ action: 'release', binding })));
  if (!validReply(reply) || reply.session !== binding.session || reply.epoch !== binding.epoch + 1 || reply.state !== 'paused') {
    throw new Error('Preview no longer owns control.');
  }
}

async function previewInput(controlDir, binding, input) {
  if (!validBinding(binding) || !validPreviewInput(input)) throw new Error('Invalid preview input.');
  const reply = JSON.parse(await exchange(controlDir, JSON.stringify({ action: 'input', binding, input }), MAX_RESPONSE_BYTES, MAX_PREVIEW_INPUT_BYTES));
  if (reply?.error) throw new Error('Preview input was rejected. Refresh before continuing.');
  if (!validReply(reply) || reply.session !== binding.session || reply.epoch !== binding.epoch || reply.state !== 'paused') {
    throw new Error('Unexpected preview input acknowledgement.');
  }
  return reply;
}

async function control(controlDir, command) {
  if (!['pause', 'resume'].includes(command)) throw new Error('control command must be pause or resume');
  const reply = await exchange(path.resolve(controlDir), command);
  if (reply.startsWith('error: ')) throw new Error(reply.slice(7));
  if (reply !== (command === 'pause' ? 'paused' : 'resumed')) throw new Error('Invalid control reply.');
  return reply;
}

module.exports = { browserControl, control, previewFrame, previewInput, releasePreviewInput, validPreviewInput, MAX_REQUEST_BYTES, MAX_PREVIEW_INPUT_BYTES };
