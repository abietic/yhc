import assert from 'node:assert/strict';
import test from 'node:test';
import { field, output, windowResult } from '../browser-use/acceptance/scripted-targets.cjs';
import { parseOptions } from '../browser-use/acceptance/run-cross-window.cjs';

test('local scenarios cannot be enabled through live model arguments', () => {
  for (const flag of ['--ownership','--plugin','--project']) {
    assert.throws(() => parseOptions(['--live', flag]));
  }
});

test('local transfer stops on ambiguous targets and mismatched tool replies', () => {
  const target = {ref:'e1', actions:['type_text']};
  const state = {revision:'r1', elements:[target]};
  const reply = {type:'function_call_output', call_id:'target',
    output:JSON.stringify([{type:'text', text:JSON.stringify(state)}])};
  assert.deepEqual(field(windowResult({input:[reply]}, 'target')), target);
  assert.throws(() => output({input:[reply, reply]}, 'target'));
  assert.throws(() => output({input:[reply]}, 'other'));
  assert.throws(() => field({...state, elements:[target, target]}));
  assert.throws(() => field({...state, revision:''}));
  assert.throws(() => field({...state, elements:[{...target,actions:[]}]}));
});
