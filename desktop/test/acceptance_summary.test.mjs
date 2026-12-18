import assert from 'node:assert/strict';
import test from 'node:test';
import { summarizeEvidence } from '../browser-use/acceptance/summarize-evidence.cjs';

const pkg = {commit:'a'.repeat(40), modified:false, arch:'arm64',
  appArchiveSHA256:'1'.repeat(64), backendSHA256:'2'.repeat(64),
  nativeHelperSHA256:'3'.repeat(64), browserDriverSHA256:'4'.repeat(64)};

function live(fixture = 'text') {
  const planned = fixture === 'offset' ? 1 : 6;
  const pixels = !['text','orders'].includes(fixture);
  const tools = ['mcp__yhc-chat-browser__observe','mcp__yhc-computer-use__type_text','mcp__yhc-computer-use__observe'];
  return {mode:'live', fixture, package:{...pkg}, planned, noPreview:true, interrupted:false,
    provider:{name:'deepseek', model:pixels ? 'deepseek-flash' : 'deepseek-v4-pro'},
    passed:true, fixtureRemoved:true, dailyChromePreserved:true, addedDockTiles:0,
    attempts:Array.from({length:planned}, (_,i) => ({
      index:i+1, bothMounted:true, passed:true, cleanup:{passed:true}, preview:{neverOpened:true,stayedClosed:true,pickerAt:100+i},
      pixelSHA256:pixels ? String(i+1).repeat(64) : undefined,
      turn:{trustedPanelClicks:3,panelClicks:3,answeredPermissions:3,terminal:'completed', passed:true, strictToolSelection:true, allApprovalsTrusted:true,
        businessComplete:true, answerMatches:true, readBack:true, browserRead:!pixels, fieldChanges:1,
        toolBatches:tools.map(name=>[name]), requestedTools:tools, executedTools:tools,
        firstWriteShape:{kind:'match'}, writeComparison:{argumentMatchesExpected:true, fieldMatchesArgument:true,
          fieldMatchesExpected:true, observationMatchesField:true},
        orderEvidence:fixture === 'orders' ? {firstObserveBeforeWrite:true, pendingRowObserved:true,
          decoyRowObserved:true, writeRequests:1, confirmedField:true} : undefined,
        pixelEvidence:pixels ? {pageImageAttached:true,pageScreenshotBeforeWrite:true,
          noTextReadBeforeWrite:true,onlyPixelTools:true,writeRequests:1,readBackField:true} : undefined},
    }))};
}

test('formal and supplemental groups stay independent, without a release verdict', () => {
  const single = summarizeEvidence([live()]);
  assert.equal(single.results.text.status,'pass');
  assert.equal(single.results.orders.status,'untested');
  assert.equal(single.results.recovery.status,'untested');
  const all = summarizeEvidence(['orders','text','pixels','fixed','offset'].map(live));
  assert.deepEqual(Object.values(all.results).filter(x=>x.status==='pass').map(x=>x.planned),[6,6,6,6,1]);
  assert.equal(all.results.human.status,'untested');
  assert.equal(all.release,undefined);
});

test('rejects mixed, modified, unassigned and duplicate reports without dropping first failure', () => {
  for (const mismatch of [{modified:true},{backendSHA256:'5'.repeat(64)},{nativeHelperSHA256:null}]) {
    const other = live('pixels');
    Object.assign(other.package,mismatch);
    const report = summarizeEvidence([live(), other]);
    assert.equal(report.results.pixels.status,'untested');
    assert.ok(report.issues.length);
  }
  const first = live();
  first.attempts[0].passed = false;
  const summary = summarizeEvidence([first,live()]);
  assert.equal(summary.results.text.status,'fail');
  assert.equal(summary.records.length,2);
  assert.equal(summary.records[0].status,'fail');
  assert.ok(summary.issues.includes('duplicate:text'));
  assert.ok(summarizeEvidence([live(),live()]).issues.includes('duplicate:text'));
});

test('a passing flag cannot mask missing rounds, cleanup, permission, tool or first-write failures', () => {
  for (const edit of [
    r=>r.attempts.pop(), r=>r.attempts[1].index=1, r=>r.attempts[0].cleanup.passed=false,
    r=>r.attempts[0].turn.trustedPanelClicks=0, r=>r.attempts[1].preview.pickerAt=100,
    r=>r.interrupted=true, r=>r.addedDockTiles=1, r=>r.attempts[0].preview.neverOpened=false,
    r=>r.attempts[0].localScript={}, r=>r.mode='scripted', r=>r.provider.model='deepseek-flash',
    r=>r.attempts[0].turn.fieldChanges=2, r=>r.attempts[0].turn.allApprovalsTrusted=false,
    r=>r.attempts[0].turn.writeComparison.argumentMatchesExpected=false,
    r=>r.attempts[0].turn.toolBatches.push(['mcp__yhc-computer-use__type_text']),
    r=>r.attempts[0].turn.requestedTools.push('Bash'),
  ]) {
    const receipt = live();
    edit(receipt);
    const summary = summarizeEvidence([receipt]);
    assert.notEqual(summary.results.text.status,'pass');
    assert.ok(summary.issues.length);
  }
  const pixels = live('pixels');
  const repeated = structuredClone(pixels);
  repeated.attempts[1].pixelSHA256 = repeated.attempts[0].pixelSHA256;
  assert.equal(summarizeEvidence([repeated]).results.pixels.status,'fail');
  pixels.attempts[0].turn.pixelEvidence.noTextReadBeforeWrite=false;
  assert.equal(summarizeEvidence([pixels]).results.pixels.status,'fail');
  const order = live('orders');
  order.attempts[0].turn.orderEvidence.decoyRowObserved=false;
  assert.equal(summarizeEvidence([order]).results.orders.status,'fail');
});

test('legacy picker failure is retained and incomplete identity never earns credit', () => {
  const report = {package:pkg,mode:'local-scenario',fixture:'ownership',planned:1,
    attempts:[{index:1,failedPhase:'native-pick',childExitCode:2,cleanup:{passed:true}}]};
  const result = summarizeEvidence([report,{commit:pkg.commit,passed:true}]);
  assert.equal(result.results.ownership.status,'fail');
  assert.equal(result.records[0].failedPhase,'native-pick');
  assert.equal(result.records[1].status,'unassigned');
  assert.equal(result.results.web.status,'untested');
});

test('workbench reports must preserve each panel state and isolation', () => {
  const steps = ['initial','installed','damaged','repaired','disabled'].map((step,i) =>
    ({step,count:[0,1,1,1,0][i],stale:i===2}));
  const web = {mode:'workbench',fixture:'web',package:pkg,cliCommit:pkg.commit,
    defaultReproduced:true,linked:[],passed:true,cleaned:true,
    result:{oneTimePairing:true,noDesktopBridge:true,actionPanelsHidden:true,
      panel:{steps,sessionVerified:true,draftFocusSelection:true,nativePanelsPreserved:true}}};
  assert.equal(summarizeEvidence([web]).results.web.status,'pass');
  for (const edit of [r=>r.result.panel.steps[2].stale=false,r=>r.result.panel.steps.splice(1,1),
    r=>r.result.noDesktopBridge=false,r=>r.linked.push('sample'),r=>r.cleaned=false]) {
    const broken = structuredClone(web);
    edit(broken);
    assert.equal(summarizeEvidence([broken]).results.web.status,'fail');
  }
});

test('mount-only and special-package evidence stay separate and do not choose the default', () => {
  const mount = {...live(),mode:'mount-only',package:{...pkg,commit:'b'.repeat(40)}};
  const special = {mode:'local-scenario',fixture:'plugins',passed:true,
    package:{...pkg,modified:true,backendSHA256:'e'.repeat(64),
      comparison:{backendOnly:true,baseline:{backendSHA256:pkg.backendSHA256,reproduced:true,linked:[]}}}};
  const result = summarizeEvidence([mount,special,live()]);
  assert.deepEqual(result.records.map(r=>r.status),['mount-only','special-package','pass']);
  assert.equal(result.commit,pkg.commit);
  assert.deepEqual(result.issues,['mixed-package:1']);
  assert.deepEqual(summarizeEvidence([live(),special,{...mount,package:pkg}]).issues,[]);
  assert.deepEqual(summarizeEvidence([live(),mount]).issues,['mixed-package:2']);
  special.package.comparison.baseline.backendSHA256 = 'f'.repeat(64);
  assert.deepEqual(summarizeEvidence([special,live()]).issues,['mixed-package:1']);
  assert.equal(result.results.ownership.status,'untested');
  assert.ok(summarizeEvidence([special]).issues.includes('no-default-package'));
});
