import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createInterface } from 'node:readline';
import test from 'node:test';

test('browser worker distinguishes a lost reply from a rejected action with the same text', { timeout: 10000 }, async t => {
  // Exercise the real worker and queue. Only the page and browser launch are simulated.
  const child = spawn(process.execPath, ['-e', `
    const { BrowserUseSession } = require('./lib.cjs');
    BrowserUseSession.prototype.start = async function () {
      this.page = { goto: async () => { throw new Error('private URL'); } };
    };
    BrowserUseSession.prototype.click = async () => {
      throw new Error('outcome unknown: observe again before considering another write');
    };
    require('./worker.cjs');
  `], { cwd: new URL('../browser-use/', import.meta.url), stdio: ['pipe', 'pipe', 'inherit'] });
  t.after(() => child.kill());
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
  async function call(id, method, params) {
    child.stdin.write(JSON.stringify({ id, method, params }) + '\n');
    const response = JSON.parse((await lines.next()).value);
    assert.equal(response.id, id);
    return response;
  }
  assert.equal((await call(1, 'init', { origin: 'http://127.0.0.1:4123' })).value.ready, true);
  const lost = await call(2, 'open', { path: '/' });
  const rejected = await call(3, 'click', {});
  assert.equal(lost.error, rejected.error);
  assert.equal(lost.outcomeUnknown, true);
  assert.equal(rejected.outcomeUnknown, false);
});
