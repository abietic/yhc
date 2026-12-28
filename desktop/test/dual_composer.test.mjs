import test from 'node:test';
import assert from 'node:assert/strict';
import { inspectSize } from '../browser-use/acceptance/dual-composer.cjs';
import { scenarioLocation } from '../browser-use/acceptance/cross-window-attempt.cjs';

test('scenario locations expose only the script and line, including the resize assertions', () => {
  const error = {stack:'Error: private\n    at checkDraft (/private/project/dual-composer.cjs:93:8)'};
  assert.equal(scenarioLocation(error), 'dual-composer.cjs:93');
  assert.equal(scenarioLocation({stack:'Error: dual-composer.cjs:1'}), undefined);
  assert.equal(scenarioLocation({stack:'Error\n    at /fixture/project/native-ownership.cjs:37:12'}), 'native-ownership.cjs:37');
  assert.equal(scenarioLocation({}), undefined);
});

function fixture(fail) {
  const receipt = {composer:[]};
  const failure = new Error('private text must not be persisted');
  const events = [];
  const sample = {width:700,height:560,focus:'prompt',selection:[2,6],gap:12,clipped:[],singleRow:true,open:[],scroll:0};
  const result = {width:700,height:560,collapsedVisible:0,insets:[12,12],overflow:0,focused:true,
    promptVisible:true,sendVisible:true,toolsVisible:true};
  function run(step, value) {
    events.push(step);
    if (step === fail) throw failure;
    return value;
  }
  const prompt = {focus:async()=>run('focus'),evaluate:async()=>run('composition',false)};
  const main = {
    evaluate:async fn=>fn.name==='measureLayout' ? run('layout',sample) : run('geometry',result),
    locator:selector=>{assert.equal(selector,'#send');return {click:async options=>{
      assert.deepEqual(options,{trial:true,timeout:5000});
      run('send');
    }};},
  };
  const attempt = ()=>inspectSize({receipt,main,prompt,resize:async()=>run('resize'),checkDraft:async()=>run('draft')},700,560);
  return {receipt,events,attempt,sample,failure,result};
}

test('resize failures retain the first failed operation without retrying, appending a row or leaking text', async () => {
  for (const step of ['resize','focus','draft','composition','layout','send','geometry']) {
    const f = fixture(step);
    await assert.rejects(f.attempt(), e=>e===f.failure);
    assert.equal(f.receipt.resizeFailure.step,step);
    assert.equal(f.receipt.resizeFailure.width,700);
    assert.ok(f.receipt.resizeFailure.elapsedMs>=0);
    assert.equal(f.events.filter(e=>e===step).length,1);
    assert.equal(f.receipt.composer.length,0);
    assert.ok(!JSON.stringify(f.receipt).includes('private'));
  }
});

test('capture the failing measurement before the layout settles and preserve the success receipt', async () => {
  const f = fixture();
  f.sample.clipped=['send'];
  await assert.rejects(f.attempt(),{code:'ERR_ASSERTION'});
  assert.equal(f.receipt.resizeFailure.step,'layout');
  assert.deepEqual(f.receipt.resizeFailure.sample.clipped,['send']);
  assert.deepEqual(f.events,['resize','focus','draft','composition','layout']);
  const g=fixture();
  await g.attempt();
  assert.equal(g.receipt.resizeFailure,undefined);
  assert.equal(g.receipt.composer[0].draftGap,12);
  assert.deepEqual(g.events,['resize','focus','draft','composition','layout','send','geometry']);
});

test('a collapsed connection badge or a composer narrower than the pane fails geometry', async () => {
  for (const change of [{collapsedVisible:1},{insets:[12,17]},{insets:[-1,12]}]) {
    const f = fixture();
    Object.assign(f.result,change);
    await assert.rejects(f.attempt(),{code:'ERR_ASSERTION'});
    assert.equal(f.receipt.resizeFailure.step,'geometry');
  }
});
