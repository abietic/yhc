'use strict';
const fsp = require('node:fs/promises');
const path = require('node:path');

function cancelled(signal) { return signal?.aborted === true; }

async function privateSocket(controlDir) {
  if (!path.isAbsolute(controlDir))
    throw new Error('control directory unavailable');
  const info = await fsp.lstat(controlDir);
  if (!info.isDirectory() || info.uid !== process.getuid() || (info.mode & 0o077))
    throw new Error('control directory unavailable');
  return path.join(controlDir, 'browser-use.sock');
}
// Sessions supply their own `stop`; the common channel owns only framed stdio
// request/reply accounting and never retries a request that reached stdin.
function attachHelper(session, args, limits) {
  session.child = session.spawn(session.helper, args, { stdio: ['pipe', 'pipe', 'ignore'] });
  session.child.once('error', () => session.stop());
  session.child.once('exit', () => session.stop());
  session.child.stdin.once('error', () => session.stop());
  session.child.stdout.setEncoding('utf8');
  let buffered = '';
  session.child.stdout.on('data', chunk => {
    buffered += chunk;
    if (Buffer.byteLength(buffered) > limits.maxLineBytes)
      return session.stop();
    for (;;) {
      const cut = buffered.indexOf('\n');
      if (cut < 0)
        return;
      const line = buffered.slice(0, cut);
      buffered = buffered.slice(cut + 1);
      let reply;
      try {
        reply = JSON.parse(line);
      } catch {
        session.stop();
        return;
      }
      const pending = session.pending.get(reply?.id);
      if (!pending || typeof reply.ok !== 'boolean') {
        session.stop();
        return;
      }
      session.pending.delete(reply.id);
      clearTimeout(pending.timer);
      if (reply.ok) pending.resolve(reply.value);
      else pending.reject(Object.assign(new Error('helper rejected request'), {code:limits.rejectionCode?.(reply.code) ?? 'stale'}));
    }
  });
}

function callHelper(session, action, extra = {}, options = {}, limits) {
  const invoke = () => new Promise((resolve, reject) => {
    if (session.closed || !session.child || session.child.exitCode !== null)
      return reject(new Error('helper unavailable'));
    if (cancelled(options.signal))
      return reject(Object.assign(new Error('cancelled'), { code: 'cancelled' }));
    const id = ++session.childID;
    const timer = setTimeout(() => { session.pending.delete(id); reject(new Error('helper timed out')); void session.stop(); }, limits.timeoutMs);
    session.pending.set(id, { resolve, reject, timer });
    const line = JSON.stringify({ id, action, ...extra });
    if (Buffer.byteLength(line) > limits.maxRequestBytes) {
      clearTimeout(timer);
      session.pending.delete(id);
      reject(new Error('request too large'));
      return;
    }
    const failed = error => {
      clearTimeout(timer);
      session.pending.delete(id);
      reject(error);
      void session.stop();
    };
    options.dispatched?.();
    try {
      session.child.stdin.write(line + '\n', error => { if (error) failed(error); });
    } catch (error) {
      failed(error);
    }
  });
  const result = session.childTail.then(invoke);
  session.childTail = result.catch(() => { });
  return result;
}
function toolError(error, publicError) {
  const result = { isError: true, content: [{ type: 'text', text: publicError(error).message }] };
  if (error?.code === 'unknown') result._meta = { 'io.github.abietic.yhc/outcomeUnknown': true };
  return result;
}

module.exports = { attachHelper, callHelper, cancelled, privateSocket, toolError };
