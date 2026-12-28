import assert from 'node:assert/strict';
import test from 'node:test';
import {chromeDelta, diagnoseTrace, diagnoseConsistency} from '../browser-use/acceptance/handoff-diagnostics.cjs';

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

function handoff(watchOnly) {
  const windows=(watchOnly ? ['watch','watch'] : ['status','resume']).map(action=>({
    owner:'A',action,kind:'chrome',created:1,firstRequest:2,firstReply:5,lastRequest:6,closed:6,
    requested:3,replies:2,rejected:1,rejectAfterClose:1,late:0,replyAfterClose:0,
  }));
  const frameTrace={closedTab:{pausedEpoch:3,state:'paused',epoch:3},windows};
  return {watchOnly,cases:{handoff:{closedTabHandbackRejected:true,frameTrace,
    ...(watchOnly ? {watchTrace:{windows:structuredClone(windows)}} : {})}}};
}

test('handoff consistency checks both windows and distinguishes outstanding requests from contradictions', () => {
  for (const watch of [false,true]) {
    const original=handoff(watch);
    const saved=structuredClone(original);
    assert.deepEqual(diagnoseConsistency(original),{status:'consistent'});
    assert.deepEqual(original,saved);
    for (const change of [
      h=>h.closedTabHandbackRejected=false,
      h=>h.frameTrace.closedTab.state='active',
      h=>h.frameTrace.closedTab.epoch++,
      (_,w)=>w.owner='B', (_,w)=>w.kind='preview', (_,w)=>w.action='other',
      (_,w)=>w.requested=0, (_,w)=>w.rejectAfterClose++, (_,w)=>w.firstRequest=7,
      (_,w)=>w.firstReply=7, (_,w)=>w.late++, (_,w)=>w.replyAfterClose++,
      (_,w)=>w.replies='2', (_,w)=>w.rejected=-1,
    ]) {
      const r=handoff(watch),h=r.cases.handoff;
      change(h,h.frameTrace.windows[1]);
      if (watch) h.watchTrace.windows=structuredClone(h.frameTrace.windows);
      assert.equal(diagnoseConsistency(r).status,'inconsistent',String(change));
    }
    const r=handoff(watch),h=r.cases.handoff;
    h.frameTrace.windows[0].requested++;
    if (watch) h.watchTrace.windows=structuredClone(h.frameTrace.windows);
    assert.deepEqual(diagnoseConsistency(r),{status:'pending',pending:1});
    h.frameTrace.windows[1].owner='B';
    assert.equal(diagnoseConsistency(r).status,'inconsistent');
  }
});

test('missing historical observations are untested and conflicting Watch copies cannot confirm one another', () => {
  assert.equal(diagnoseConsistency({}).status,'untested');
  for (const key of ['closedTab','windows']) {
    const r=handoff(true);
    delete r.cases.handoff.frameTrace[key];
    assert.equal(diagnoseConsistency(r).status,'untested');
  }
  const r=handoff(true), h=r.cases.handoff;
  h.watchTrace.windows[0].firstReply++;
  assert.equal(diagnoseConsistency(r).status,'inconsistent');
  delete h.watchTrace;
  assert.equal(diagnoseConsistency(r).status,'untested');
  h.frameTrace.windows[0].requested=0;
  assert.equal(diagnoseConsistency(r).status,'inconsistent');
});

test('action ordering is separate from colours and asynchronous page events',async () => {
  const {diagnoseAction}=await import('../browser-use/acceptance/handoff-diagnostics.cjs');
  const trace={clickRequested:10,clickOutput:20,actionComplete:30,readback:40,
    click:25,buttonEvents:[{ms:17,trusted:true}]};
  assert.deepEqual(diagnoseAction(trace),{status:'observed'});
  assert.equal(diagnoseAction({...trace,click:18,clickOutput:30}).status,'observed');
  assert.equal(diagnoseAction().status,'untested');
  for(const field of ['clickRequested','clickOutput','actionComplete','readback','buttonEvents']) {
    const copy=structuredClone(trace);
    delete copy[field];
    assert.deepEqual(diagnoseAction(copy),{status:'untested',field});
  }
  for (const patch of [{clickRequested:21},{clickOutput:31},{actionComplete:41},{clickOutput:-1},
    {readback:null},{buttonEvents:[...trace.buttonEvents,...trace.buttonEvents]},
    {buttonEvents:[{}]},{buttonEvents:'wrong'},{buttonEvents:[{ms:-1,trusted:true}]}]) {
    assert.equal(diagnoseAction({...trace,...patch}).status,'inconsistent');
  }
  assert.equal(diagnoseAction({...trace,buttonEvents:[]}).status,'untested');
  assert.equal(diagnoseAction({...trace,clickRequested:50,clickOutput:undefined}).status,'inconsistent');
});
