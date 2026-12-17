import assert from 'node:assert/strict';
import test from 'node:test';
import { checkProbe } from '../browser-use/acceptance/plugin-scenario.cjs';
import { patchOnce } from '../browser-use/acceptance/plugin-packages.cjs';

test('the plugin probe detects missing contributions and post-revoke leaks', () => {
  const ready = {op:'check', builtin:true, turns:1, 'catalog-status':'ready', 'catalog-check':'ready',
    tool:'ready', registered:1, unregistered:1};
  const check = (report, catalog) => checkProbe(report, 'check', 1, catalog);
  check(ready, true);
  for (const key of Object.keys(ready)) assert.throws(() => check({...ready, [key]:undefined}, true));
  assert.throws(() => check({...ready, rejected:true}, true));
  const gone = {...ready, 'catalog-status':'absent', 'catalog-check':'absent',
    tool:'absent', registered:0, unregistered:0};
  check(gone, false);
  for (const key of ['catalog-status','catalog-check','tool','registered','unregistered']) {
    assert.throws(() => check({...gone,[key]:ready[key]}, false));
  }
});

test('the private plugin build rejects missing or ambiguous overlay locations', () => {
  assert.equal(patchOnce('start()', 'start()', 'test()'), 'test()');
  for (const text of ['missing', 'start() start()']) {
    assert.throws(() => patchOnce(text, 'start()', 'test()'));
  }
});
