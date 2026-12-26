import assert from 'node:assert/strict';
import {test} from 'node:test';
import {runInNewContext} from 'node:vm';
import {observeTransition} from '../browser-use/acceptance/paired-transition.cjs';
import {installCatalogWait, verifyWait} from '../browser-use/acceptance/paired-wait.cjs';

for (const mode of ['release','timeout','edit']) {
  test('held catalog uses the real response and the supplied signal: '+mode, async () => {
    let now=0, calls=0;
    const original=async () => {
      const panels = ++calls === 1 ? [{title:'marker'}] : [];
      return {ok:true,clone:()=>({json:async()=>({panels})})};
    };
    const global={URL,performance:{now:()=>now},fetch:original};
    if(mode==='release') global.location={href:import.meta.url};
    const start=runInNewContext('('+installCatalogWait.toString()+')',global);
    const gate=start({title:'marker',mode});
    const controller=new AbortController();
    // Web fetches relative paths. Electron main has no location and passes
    // absolute URLs. The mock reads only the pathname, without any I/O.
    const path='/v1/workbench/panels';
    const url=mode==='release' ? path : new URL(path,import.meta.url).href;
    const held=global.fetch(url,{method:'GET',signal:controller.signal});
    await new Promise(r=>setImmediate(r));
    assert.ok(gate.held());
    now=2000;
    gate.resume();
    if(mode==='release') {
      assert.ok((await held).ok);
      assert.ok(!controller.signal.aborted);
    } else {
      assert.ok(gate.pending());
      now=15000;
      controller.abort();
      await assert.rejects(held,{name:'AbortError'});
    }
    now+=4;
    await global.fetch(url,{method:'GET'});
    const result=gate.read();
    assert.equal(result.responseMs,now);
    assert.equal(result.endMs,now-4);
    assert.equal(result.resumeMs,2000);
    assert.equal(result.recovered,true);
    assert.equal(global.fetch,original);
    assert.equal(calls,2);
    gate.restore();
  });
}

test('measured recovery keeps UI time separate and rejects stale notices, late edits and invented timing', () => {
  const sample={mode:'edit',observedMs:15,resumeMs:2100,endMs:15000,responseMs:15003,
    reason:'AbortError',recovered:true,activeAtResume:true,tabHitAtResume:true,uiMs:12907,readyMs:4,
    staleNotice:false,editMs:56,editedWhilePending:true};
  verifyWait(sample);
  for(const patch of [{endMs:2000},{observedMs:2200},{responseMs:10},{readyMs:null},
    {reason:'Error'},{uiMs:NaN},{tabHitAtResume:null},{staleNotice:true},{editedWhilePending:false},{editMs:-1},{mode:'other'}]) {
    assert.throws(()=>verifyWait({...sample,...patch}));
  }
});

test('hidden-window failures restore visibility, manifest, fetch and observers in order', async () => {
  for (const fail of ['hide','show','restore','measure','release','disconnect']) {
    const calls=[];
    function step(name) {
      calls.push(name);
      if (name === fail) throw new Error(fail);
    }
    await assert.rejects(observeTransition({
      hide:()=>step('hide'),show:()=>step('show'),restore:()=>step('restore'),
      measure:()=>step('measure'),gate:{release:()=>step('release')},
      tracker:{evaluate:fn=>fn(()=>step('disconnect')),dispose:()=>step('dispose')},
    }), {message:fail});
    assert.deepEqual(calls,['hide','show','restore',
      ...(['hide','show','restore'].includes(fail) ? [] : ['measure']),
      'release','disconnect','dispose']);
  }
});
