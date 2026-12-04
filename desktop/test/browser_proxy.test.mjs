import assert from 'node:assert/strict';
import http from 'node:http';
import { PassThrough } from 'node:stream';
import test from 'node:test';
import browserUse from '../browser-use/lib.cjs';

test('a disconnected CONNECT client leaves the local preview proxy usable', async t => {
  const page = http.createServer((_request, response) => response.end('local preview'));
  await new Promise(resolve => page.listen(0, '127.0.0.1', resolve));
  t.after(() => new Promise(resolve => page.close(resolve)));
  const { address, port } = page.address();
  const origin = `http://${address}:${port}`;
  const proxy = await browserUse.createLoopbackProxy(origin);
  t.after(() => new Promise(resolve => proxy.server.close(resolve)));

  // Model a late peer disconnect after Node hands the socket to the CONNECT listener.
  const socket = new PassThrough();
  proxy.server.emit('connect', {}, socket, Buffer.alloc(0));
  assert.match(socket.read().toString(), /^HTTP\/1\.1 403 /);
  socket.emit('error', Object.assign(new Error('peer disconnected'), { code: 'ECONNRESET' }));
  assert.equal(socket.destroyed, true);

  const response = await new Promise((resolve, reject) => {
    http.get(proxy.url, { path: origin + '/' }, resolve).on('error', reject);
  });
  assert.equal(response.statusCode, 200);
  let body = '';
  for await (const chunk of response) body += chunk;
  assert.equal(body, 'local preview');
});
