import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const ownerSource = fs.readFileSync(new URL('../browser-use/chromium-owner.cjs', import.meta.url), 'utf8');

function tick() {
  return new Promise(resolve => setImmediate(resolve));
}

test('driver drop waits for launch and kills the delayed owned browser server', async () => {
  const child = new EventEmitter();
  child.connected = true;
  child.messages = [];
  child.exits = [];
  child.send = message => child.messages.push(message);
  child.disconnect = () => { child.disconnected = true; };
  child.exit = code => child.exits.push(code);
  let resolveLaunch;
  const launched = new Promise(resolve => { resolveLaunch = resolve; });
  let killed = 0;
  const server = {
    kill: async () => { killed++; },
    close: async () => { throw new Error('drop must kill, not close'); },
    wsEndpoint: () => { throw new Error('endpoint requested after disconnect'); },
  };
  const context = {
    clearTimeout,
    console,
    process: child,
    Promise,
    setTimeout,
    require: name => {
      assert.equal(name, 'playwright-core');
      return { chromium: { launchServer: () => launched } };
    },
  };
  vm.runInNewContext(ownerSource, context, { filename: 'chromium-owner.cjs' });

  child.emit('message', { type: 'start', nonce: 'owner', options: {} });
  child.connected = false;
  child.emit('disconnect');
  await tick();
  assert.equal(killed, 0);
  assert.deepEqual(child.exits, []);

  resolveLaunch(server);
  for (let attempt = 0; attempt < 10 && child.exits.length === 0; attempt++) await tick();
  assert.equal(killed, 1);
  assert.deepEqual(child.exits, [0]);
  assert.equal(child.disconnected, undefined);
  assert.equal(child.messages.some(message => message.type === 'ready'), false);
});
