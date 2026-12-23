import { summarizeEvidence } from '../browser-use/acceptance/summarize-evidence.cjs';
import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { expandCapability, hideAndMonitorViewer } from '../browser-use/acceptance/cross-window-attempt.cjs';
import { parseOptions, summarize } from '../browser-use/acceptance/run-cross-window.cjs';

test('live calls require explicit opt-in and sample counts are bounded', () => {
  assert.deepEqual(parseOptions([]), {live:false, pixels:false, orders:false, attempts:1});
  assert.deepEqual(parseOptions(['--attempts', '3', '--live']), {live:true, pixels:false, orders:false, attempts:3});
  assert.deepEqual(parseOptions(['--live', '--pixels']), {live:true, pixels:true, orders:false, attempts:1});
  assert.deepEqual(parseOptions(['--live', '--orders']), {live:true, pixels:false, orders:true, attempts:1});
  for (const args of [['--live','--attempts','--close-preview','1'], ['--attempts'], ['--attempts','0'], ['--attempts','11'], ['--attempts','2.5'], ['--live','--live'], ['--pixels'], ['--orders'], ['--live','--pixels','--orders'], ['--orders','--attempts','2']]) {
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

test('supplemental and local recovery runs cannot be mixed with formal scores or resized', () => {
  for (const [name, count] of [['fixed', 6], ['offset', 1]]) {
    const args = ['--live', '--' + name];
    assert.deepEqual(parseOptions(args), { live:true, pixels:true, orders:false, suite:name, attempts:count });
    for (const extra of [['--attempts','1'],['--orders'],['--pixels'],['--fixed'],['--offset'],['--recovery']]) {
      assert.throws(() => parseOptions([...args, ...extra]));
    }
    assert.throws(() => parseOptions(args.slice(1)));
  }
  assert.deepEqual(parseOptions(['--recovery']), { live:false, pixels:true, orders:false, suite:'recovery', attempts:2 });
  for (const extra of [['--live'],['--pixels'],['--recovery'],['--attempts','2']]) {
    assert.throws(() => parseOptions(['--recovery', ...extra]));
  }
});
import { pixelDocument, sampleToken } from '../browser-use/acceptance/cross-window-fixture.cjs';
import { recoveryVerified } from '../browser-use/acceptance/cross-window-recovery.cjs';

test('fixed samples stay in order and the offset changes only placement', () => {
  const fixed = Array.from({length:6}, (_, index) => sampleToken('fixed', index + 1));
  assert.deepEqual(fixed, ['B8B88BB8088B','000D0D00D000','EFFEFFFEFEFF','116611611661','AA444AA4A44A','5B35B8B3B55B']);
  assert.equal(sampleToken('offset', 1), 'BA19C77E2F06');
  assert.throws(() => sampleToken('fixed', 7));
  assert.throws(() => sampleToken('offset', 2));
  assert.equal(pixelDocument('fixed'), pixelDocument());
  assert.equal(pixelDocument('offset').replace(' style="margin-left:300px"', ''), pixelDocument());
  for (const value of [...fixed, sampleToken('offset', 1)]) assert.ok(!pixelDocument().includes(value));
});

test('scripted verdict requires the specific negative and a tool-free, single-write recovery', () => {
  const pair = [false, true].map(correct => ({
    bothMounted:true, cleanup:{passed:true,fixtureRemoved:true,browserDetached:true,windowDetached:true,
      windowStillReady:true,remainingProcesses:0,remainingControlDirectories:0},
    pickers:[['popup','target','selection','allow'].map((stage,i)=>({stage,result:'one',elapsedMs:i}))],
    failedPhase:correct ? undefined : 'model', passed:correct,
    localScript:{steps:[{}, {inlinePNG:true}, {}, {writeAcknowledged:true}, {readbackConfirmed:true,
      failureInjected:correct ? 503 : undefined}, ...(correct ? [{readbackConfirmed:true, tools:0}] : [])]},
    turn:{
      passed:correct, terminal:'completed', strictToolSelection:true, allApprovalsTrusted:true,
      fieldChanges:1, failureCategory:correct ? undefined : 'acceptance_incomplete',
      pixelEvidence:{writeRequests:1, pageScreenshotBeforeWrite:true, noTextReadBeforeWrite:true},
      writeComparison:{fieldMatchesArgument:true, observationMatchesField:true, argumentMatchesExpected:correct},
      firstWriteShape:{first:3, actualClass:'unicode-dash'}, readbackRecoveryAttempts:correct ? 1 : 0,
    },
  }));
  assert.equal(recoveryVerified(pair), true);
  const summarize = cases => summarizeEvidence([{
    package:{commit:'b'.repeat(40),modified:false,arch:'arm64',appArchiveSHA256:'a'.repeat(64),
      nativeHelperSHA256:'b'.repeat(64),backendSHA256:'c'.repeat(64),browserDriverSHA256:'d'.repeat(64)},
    mode:'scripted',fixture:'recovery',planned:2,recoveryVerified:true,passed:false,interrupted:false,
    noPreview:true,fixtureRemoved:true,dailyChromePreserved:true,addedDockTiles:0,
    attempts:cases.map((a,i)=>({...a,index:i+1,preview:{neverOpened:true,stayedClosed:true}})),
  }]);
  const result = summarize(pair);
  assert.equal(result.results.recovery.status,'pass');
  assert.equal(result.records[0].businessPassed,1);
  const partial = structuredClone(pair);
  partial[1].pickers[0].pop();
  assert.equal(summarize(partial).results.recovery.status,'fail');
  assert.equal(result.results.pixels.status,'untested');
  for (const damage of [
    p => p.pop(), p => p[0].turn.firstWriteShape.first++, p => p[0].turn.allApprovalsTrusted = false,
    p => p[1].turn.fieldChanges++, p => p[1].localScript.steps[5].tools++,
    p => p[1].localScript.steps[5].readbackConfirmed = false, p => p[0].cleanup.passed = false,
    p => p[1].turn.pixelEvidence.writeRequests++, p => p[0].turn.passed = true,
  ]) {
    const copy = structuredClone(pair);
    damage(copy);
    assert.equal(recoveryVerified(copy), false);
    assert.equal(summarize(copy).results.recovery.status,'fail');
  }
});

test('closing the shared window viewer is an opt-in comparison with unchanged tasks', () => {
  for (const args of [['--recovery'], ['--live','--fixed'], ['--live','--offset'], ['--live','--orders','--attempts','6'], ['--live','--pixels'], ['--live']]) {
    assert.deepEqual(parseOptions(['--close-preview', ...args]), {...parseOptions(args), closePreview:true});
  }
  for (const args of [[], ['--live','--close-preview'], ['--recovery','--live'], ['--fixed'], ['--attempts','2']]) {
    assert.throws(() => parseOptions([...args, '--close-preview']));
  }
});

test('no-preview retains the sample plan and excludes the first-frame comparison', () => {
  for (const args of [['--recovery'], ['--live','--fixed'], ['--live','--offset'], ['--live','--orders','--attempts','6'], ['--live','--pixels'], ['--live']]) {
    assert.deepEqual(parseOptions([...args, '--no-preview']), {...parseOptions(args), noPreview:true});
  }
  for (const args of [[], ['--live','--no-preview'], ['--live','--close-preview'], ['--recovery','--close-preview'], ['--fixed'], ['--live','--attempts','--no-preview','2']]) {
    assert.throws(() => parseOptions([...args, '--no-preview']));
  }
  assert.throws(() => parseOptions(['--live','--attempts','--no-preview','2']));
});

test('viewer monitoring catches even a transient window during Hide or after closing', async () => {
  for (const duringHide of [true, false]) {
    const app = new EventEmitter();
    app.windows = () => [];
    let closed = false;
    const viewer = {
      locator(selector) {
        assert.equal(selector, '#hide');
        return {click:async () => {
          if (duringHide) app.emit('window');
          closed = true;
        }};
      },
      isClosed:() => closed,
    };
    const stayedClosed = await hideAndMonitorViewer(app, viewer);
    assert.equal(stayedClosed(), !duringHide);
    app.emit('window');
    assert.equal(stayedClosed(), false);
  }
});

test('panel diagnostics stop at the failed operation without retaining page data or errors', async () => {
  const stages = ['state','expand','visible','session'];
  for (const failure of [...stages, null]) {
    const calls = [];
    const run = (stage,value) => {
      calls.push(stage);
      if (failure === stage) throw Error('private-page-text');
      return value;
    };
    const panel = {evaluate:()=>run('state',false),isVisible:()=>true,locator:()=>({click:()=>run('expand')})};
    const main = {
      locator:selector=>selector==='#browser-capability' ? panel : {waitFor:()=>run('visible')},
      evaluate:()=>run('session','private-id'),
    };
    const receipt = {};
    const attempt = expandCapability(main,'browser',receipt);
    if (failure) await assert.rejects(attempt,/private-page-text/);
    else assert.equal(await attempt,'private-id');
    assert.deepEqual(calls, failure ? stages.slice(0,stages.indexOf(failure)+1) : stages);
    const trace = receipt.panels;
    assert.deepEqual(trace.map(s=>s.stage),calls);
    for (const entry of trace) {
      assert.deepEqual(Object.keys(entry).sort(),['elapsedMs','panel','result','stage']);
      assert.equal(entry.panel,'browser');
      assert.equal(entry.result,entry.stage===failure ? 'failed' : 'ok');
      assert.ok(Number.isSafeInteger(entry.elapsedMs) && entry.elapsedMs >= 0);
    }
    assert.doesNotMatch(JSON.stringify(receipt),/private/);
  }
});

test('an open computer panel does not click again or query the session', async () => {
  const receipt = {};
  const main = {locator:selector=>selector==='#computer-capability'
    ? {evaluate:()=>true} : {waitFor:async()=>{}}};
  await expandCapability(main,'computer',receipt);
  assert.deepEqual(receipt.panels.map(s=>[s.panel,s.stage,s.result]),[
    ['computer','state','ok'],['computer','visible','ok'],
  ]);
});

test('quiet batches retain the global close assertions and cannot change live or recovery limits', () => {
  for (const task of [['--recovery'], ['--live','--fixed'], ['--live','--orders','--attempts','6']]) {
    assert.deepEqual(parseOptions(['--quiet-batch', ...task]), {...parseOptions(task), noPreview:true, quietBatch:true});
    for (const extra of ['--no-preview','--close-preview','--quiet-batch']) {
      assert.throws(() => parseOptions([extra, ...task, '--quiet-batch']));
    }
  }
  assert.throws(() => parseOptions(['--quiet-batch']));
});

test('cleanup identifies replaced control directories without deleting them', async t => {
  const { finishControlDirectories } = await import('../browser-use/acceptance/cross-window-attempt.cjs');
  const fs = await import('node:fs');
  const { tmpdir } = await import('node:os');
  const { join } = await import('node:path');
  const root = fs.mkdtempSync(join(tmpdir(), 'yhc-cleanup-'));
  t.after(() => fs.rmSync(root, {recursive:true, force:true}));
  const dir = join(root, 'control');
  fs.mkdirSync(dir, {mode:0o700});
  const original = new Map([[dir, fs.lstatSync(dir)]]);
  fs.renameSync(dir, join(root, 'saved'));
  const gone = {};
  finishControlDirectories(original, gone);
  assert.deepEqual(gone, {controlDirectories:1, remainingControlDirectories:0});
  fs.mkdirSync(dir, {mode:0o700});
  const receipt = {};
  assert.throws(() => finishControlDirectories(original, receipt), /changed owner/);
  assert.deepEqual(receipt, {controlDirectories:1, controlCleanupFailure:'identity'});
  assert.ok(fs.existsSync(dir));
  assert.ok(fs.existsSync(join(root, 'saved')));
});

test('verification rejects a reappearing control path without deleting the replacement', async t => {
  const {finishControlDirectories} = await import('../browser-use/acceptance/cross-window-attempt.cjs');
  const {default:fs} = await import('node:fs');
  const {tmpdir} = await import('node:os');
  const {join} = await import('node:path');
  const root = fs.mkdtempSync(join(tmpdir(), 'yhc-verify-'));
  const remove = fs.rmSync;
  t.after(() => remove(root, {recursive:true, force:true}));
  const dir = join(root, 'control');
  const next = join(root, 'next');
  fs.mkdirSync(dir);
  const original = new Map([[dir, fs.lstatSync(dir)]]);
  t.mock.method(fs, 'rmSync', (path, options) => {
    remove(path, options);
    fs.renameSync(next, path);
  });
  fs.mkdirSync(next);
  const receipt = {};
  assert.throws(() => finishControlDirectories(original, receipt), /control directory remained/);
  assert.equal(receipt.remainingControlDirectories, 1);
  assert.equal(receipt.controlCleanupFailure, 'verify');
  assert.ok(fs.lstatSync(dir).isDirectory());
});

test('directory verification counts dangling symlinks and reports unreadable paths', async t => {
  const {finishControlDirectories} = await import('../browser-use/acceptance/cross-window-attempt.cjs');
  const {default:fs} = await import('node:fs');
  const dir = '/synthetic/control';
  const directories = new Map([[dir, {}]]);
  for (const denied of [false,true]) {
    let calls = 0;
    const stat = t.mock.method(fs, 'lstatSync', () => {
      if (++calls === 1) return undefined;
      if (denied) throw new Error('access denied');
      return {isSymbolicLink:() => true};
    });
    const receipt = {};
    assert.throws(() => finishControlDirectories(directories, receipt), denied ? /access denied/ : /control directory remained/);
    assert.equal(receipt.controlCleanupFailure, 'verify');
    assert.equal(receipt.remainingControlDirectories, denied ? undefined : 1);
    stat.mock.restore();
  }
});

test('inspection and removal errors retain the failure stage without guessing a count', async t => {
  const {finishControlDirectories} = await import('../browser-use/acceptance/cross-window-attempt.cjs');
  const {default:fs} = await import('node:fs');
  const before = {dev:1, ino:2, isDirectory:() => true};
  const fail = () => { throw new Error('unavailable'); };
  t.mock.method(fs, 'rmSync', fail);
  for (const stage of ['inspect','remove']) {
    const stat = t.mock.method(fs, 'lstatSync', stage === 'inspect' ? fail : () => before);
    const receipt = {};
    assert.throws(() => finishControlDirectories(new Map([['/synthetic/control',before]]), receipt), /unavailable/);
    assert.deepEqual(receipt, {controlDirectories:1, controlCleanupFailure:stage});
    stat.mock.restore();
  }
});

test('cleanup needs both measured counts to be zero before another attempt', async () => {
  const {cleanupPassed} = await import('../browser-use/acceptance/cross-window-attempt.cjs');
  const context = {ownershipChecked:true, session:'active', bothMounted:true};
  const clean = {browserDetached:true, windowDetached:true, windowStillReady:true, fixtureRemoved:true,
    remainingProcesses:0, remainingControlDirectories:0};
  assert.equal(cleanupPassed(clean,context),true);
  for (const field of ['remainingProcesses','remainingControlDirectories']) {
    for (const value of [undefined,null,1,'0']) {
      assert.equal(cleanupPassed({...clean,[field]:value},context),false);
    }
  }
  assert.equal(cleanupPassed(clean,{...context,ownershipChecked:false}),false);
  assert.equal(cleanupPassed({...clean,windowStillReady:false},context),false);
});
