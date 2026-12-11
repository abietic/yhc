import assert from 'node:assert/strict';
import test from 'node:test';
import { parseOptions, summarize } from '../browser-use/acceptance/run-cross-window.cjs';

test('live calls require explicit opt-in and sample counts are bounded', () => {
  assert.deepEqual(parseOptions([]), {live:false, pixels:false, orders:false, attempts:1});
  assert.deepEqual(parseOptions(['--attempts', '3', '--live']), {live:true, pixels:false, orders:false, attempts:3});
  assert.deepEqual(parseOptions(['--live', '--pixels']), {live:true, pixels:true, orders:false, attempts:1});
  assert.deepEqual(parseOptions(['--live', '--orders']), {live:true, pixels:false, orders:true, attempts:1});
  for (const args of [['--attempts'], ['--attempts','0'], ['--attempts','11'], ['--attempts','2.5'], ['--live','--live'], ['--pixels'], ['--orders'], ['--live','--pixels','--orders'], ['--orders','--attempts','2']]) {
    assert.throws(() => parseOptions(args));
  }
});

test('a failed mount, interrupted turn, and serial success have independent denominators', () => {
  const counts = summarize([
    {bothMounted:false, cleanup:{passed:true}},
    {bothMounted:true, turn:{}, cleanup:{passed:true}},
    {bothMounted:true, turn:{strictToolSelection:true, passed:true}, cleanup:{passed:true}},
    {bothMounted:true, turn:{strictToolSelection:false, parallelBatch:true, parallelApprovals:true}, cleanup:{passed:false}},
  ]);
  assert.deepEqual(counts.mount, {passed:3, attempted:4});
  assert.deepEqual(counts.strictToolSelection, {passed:1, attempted:3});
  assert.deepEqual(counts.strictTask, {passed:1, attempted:3});
  assert.deepEqual(counts.parallelApprovals, {passed:1, attempted:1});
  assert.deepEqual(counts.cleanup, {passed:3, attempted:4});
});
