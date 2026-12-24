import assert from 'node:assert/strict';
import test from 'node:test';
import {chromeDelta, diagnoseTrace} from '../browser-use/acceptance/handoff-diagnostics.cjs';

test('daily Chrome comparison keeps counts only and detects a replacement at equal size', () => {
  const baseline = [87315, 97317];
  for (const [current, added, missing] of [
    [baseline, 0, 0], [[...baseline, 17777], 1, 0], [[87315], 0, 1], [[87315, 17777], 1, 1],
  ]) {
    assert.deepEqual(chromeDelta(baseline, current), {count: current.length, added, missing});
  }
});

const rgb = [218,167,223];
function complete() {
  return {click:100, readback:120, handbackEpoch:2, source:[{ms:101, purple:true}],
    replies:[{seq:1,request:89,reply:95,second:true,sameViewer:true,previewEpoch:0,rgb},
      {seq:2,request:96,reply:105,second:true,sameViewer:true,previewEpoch:0,rgb}],
    viewer:[{event:'decode',ms:106,rgb},{event:'load',ms:107,rgb}],
    samples:[{ms:130,color:[...rgb,255]}]};
}

test('trace timing uses one viewer after the click, independent of authorization and wall-time targets', () => {
  assert.deepEqual(diagnoseTrace(complete()), {status:'observed', handbackEpoch:2, previewEpoch:0,
    afterClickMs:{source:1,reply:5,decode:6,load:7,readback:20,sample:30}, missing:[], inconsistent:[]});
  const t = complete();
  t.samples[0].ms = 120;
  t.viewer[0].ms = 108;
  assert.equal(diagnoseTrace(t).status,'observed');
  for (const key of ['second','sameViewer']) {
    const t = complete();
    t.replies[1][key] = false;
    assert.deepEqual(diagnoseTrace(t).missing,['reply']);
  }
});

test('trace gaps and contradictions stay separate from the original handoff score', () => {
  assert.equal(diagnoseTrace().status,'untested');
  for (const key of ['click','source','viewer','replies','samples','readback','handbackEpoch']) {
    const t = complete();
    delete t[key];
    assert.equal(diagnoseTrace(t).status,'incomplete',key);
  }
  for (const change of [t=>t.replies[1].seq++, t=>t.replies[1].previewEpoch=2,
    t=>t.replies[1].request=109, t=>t.readback=88, t=>t.samples[0].ms=119,
    t=>t.viewer[0].rgb=[999,0,999], t=>t.replies=[null], t=>t.click='100']) {
    const t = complete(); change(t);
    assert.equal(diagnoseTrace(t).status,'inconsistent');
  }
});
