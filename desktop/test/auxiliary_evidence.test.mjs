import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import test from 'node:test';
import {packageKey} from '../browser-use/acceptance/package-identity.cjs';
import {verifyAuxiliaryEvidence as verify} from '../browser-use/acceptance/verify-auxiliary-evidence.cjs';

const pkg = {commit:'a'.repeat(40), modified:false, arch:'arm64', appArchiveSHA256:'1'.repeat(64),
  nativeHelperSHA256:'2'.repeat(64), backendSHA256:'3'.repeat(64), browserDriverSHA256:'4'.repeat(64)};
const base = {mode:'workbench', fixture:'web', package:pkg, passed:true, cleaned:true, defaultReproduced:true,
  cliCommit:pkg.commit, linked:[], result:{oneTimePairing:true, noDesktopBridge:true, actionPanelsHidden:true,
    panel:{sessionVerified:true, draftFocusSelection:true, nativePanelsPreserved:true,
      steps:['initial','installed','damaged','repaired','disabled'].map((step,i) =>
        ({step,count:[0,1,1,1,0][i],stale:i===2}))}}};
const cancel = {package:createHash('sha256').update(packageKey(pkg)).digest('hex'),
  steps:['launch','cancel-pending','reject-old-id','cancel-active-turn'], passed:true, directories:2,
  advertised:{observe:true,Bash:true,WebFetch:true}, cleanup:{fixtureRemoved:true,controlDirectoriesRemoved:true,
    sampledProcessesRemoved:true,dailyChromePreserved:true}};
const twins = {passed:true, appArchiveSHA256:pkg.appArchiveSHA256, backendSHA256:pkg.backendSHA256,
  platform:'darwin-arm64', remainingProfileProcesses:0, fixtureRemoved:true, dailyChromePreserved:true,
  cases:{handoff:{localhostOnly:true,profileType:'generated',model:'scripted-localhost',
    firstTabSelected:true,secondTabSelected:true,clearedTarget:true,closedTabHandbackRejected:true,
    identicalURL:true,crossClientStaleEpochRejected:true,selectedActionClicks:1,clickRequests:1,snapshots:3,
    pausedToolRejected:true,manualMarkerAccepted:true,disconnected:true,
    foregroundTyping:{keysSent:10,keysReceived:10,allExpected:true,outside:0},passive:[true,true,false,false],
    selectedFrame:{before:[185,215,243,255],after:[218,167,223,255]}}}};

test('auxiliaries never supply a baseline, a missing default result or a missing helper digest', () => {
  assert.ok(verify([cancel,twins]).issues.includes('no-default-package'));
  const result = verify([cancel,twins,base]);
  assert.deepEqual(result.issues,[]);
  assert.equal(result.auxiliary.twins.status,'partial');
  assert.equal(result.auxiliary.cancel.status,'pass');
  assert.equal(result.special.project.status,'untested');
  for (const group of ['human','orders','pixels','recovery']) assert.equal(result.scored.results[group].status,'untested');
  assert.equal(verify([base,{...twins,package:pkg}]).auxiliary.twins.status,'pass');
  assert.deepEqual(verify([base,cancel,cancel]).issues,['cancel.duplicate']);
  assert.ok(verify([{...base,passed:false},cancel]).issues.includes('no-default-package'));
});

test('contradictions identify the affected group and field even when top-level pass is true', () => {
  for (const [source,mutate,issue] of [
    [cancel,r=>r.steps.splice(2,1),'cancel.steps'],
    [cancel,r=>r.package='a'.repeat(64),'cancel.package'],
    [cancel,r=>r.cleanup.controlDirectoriesRemoved=false,'cancel.cleanup'],
    [twins,r=>r.package={...pkg,nativeHelperSHA256:'9'.repeat(64)},'twins.package'],
    [twins,r=>r.remainingProfileProcesses=1,'twins.cleanup'],
    [twins,r=>r.cases.handoff.crossClientStaleEpochRejected=false,'twins.handoff'],
    [twins,r=>r.cases.handoff.clickRequests++,'twins.handoff.actions'],
    [twins,r=>r.cases.handoff.foregroundTyping.outside++,'twins.handoff.focus'],
    [twins,r=>r.watchOnly=true,'twinsWatch.package'],
    [twins,r=>Object.assign(r,{watchOnly:true,package:pkg}),'twinsWatch.handoff.watchTrace'],
  ]) {
    const copy = structuredClone(source);
    mutate(copy);
    assert.deepEqual(verify([copy,base]).issues,[issue]);
  }
});

function appearance() {
  const light = {native:'light', renderer:'daybreak'};
  const dark = {native:'dark', renderer:'polar-night'};
  const draft = {width:1220,height:810,prompt:58,composer:120,cancel:0,visible:0,bodyOverflow:0,scrollOverflow:0};
  return {package:{...pkg},passed:true,initial:light,draft,keyboard:true,
    narrow:{...draft,width:700,height:560,prompt:156.8,composer:252.8},activeVisible:true,
    viewer:[light,dark,light].map(theme=>({...theme,mode:theme.native,
      colors:Array(2).fill(theme === light ? 'rgb(255, 255, 255)' : 'rgb(21, 29, 49)')})),
    disconnect:true,restart:dark,dailyChromePreserved:true,fixtureRemoved:true};
}

test('appearance is an optional same-package observation, including the original untagged report', () => {
  const r = appearance();
  const tagged = {...r,mode:'local-scenario',fixture:'appearance'};
  assert.equal(verify([base]).auxiliary.appearance.status,'untested');
  assert.ok(verify([r]).issues.includes('no-default-package'));
  for (const report of [r,tagged]) {
    const result = verify([report,base]);
    assert.deepEqual(result.issues,[]);
    assert.equal(result.auxiliary.appearance.status,'pass');
    assert.equal(result.scored.results.desktop.status,'untested');
    assert.equal(result.scored.results.human.status,'untested');
    assert.equal(result.scored.results.pixels.status,'untested');
    assert.equal(result.special.plugins.status,'untested');
  }
  assert.deepEqual(verify([r,base,tagged]).issues,['appearance.duplicate']);
});

test('appearance failures identify the first specific contradiction despite reported success', () => {
  for (const [bad,field] of [
    [r=>r.package.backendSHA256='6'.repeat(64),'package'],
    [r=>r.initial.renderer='polar-night','initial.renderer'],
    [r=>delete r.draft,'draft.width'],
    [r=>delete r.keyboard,'keyboard'],
    [r=>r.narrow.width=1220,'narrow.width'],
    [r=>r.narrow.scrollOverflow=1,'narrow.scrollOverflow'],
    [r=>r.narrow.prompt=r.draft.prompt,'narrow.prompt'],
    [r=>r.draft.composer=null,'draft.composer'],
    [r=>r.activeVisible=false,'activeVisible'],
    [r=>r.viewer.pop(),'viewer'],
    [r=>r.viewer[1].colors[1]=r.viewer[0].colors[1],'viewer[1].colors'],
    [r=>r.viewer[1].native='light','viewer[1].native'],
    [r=>r.viewer[2].mode='dark','viewer[2].mode'],
    [r=>r.disconnect=false,'disconnect'],
    [r=>r.restart={...r.initial},'restart.native'],
    [r=>r.fixtureRemoved=false,'fixtureRemoved'],
    [r=>r.dailyChromePreserved=false,'dailyChromePreserved'],
    [r=>r.passed=false,'passed'],
  ]) {
    const r = structuredClone(appearance());
    bad(r);
    const summary = verify([base,r]);
    assert.deepEqual(summary.issues,['appearance.'+field]);
    assert.equal(summary.auxiliary.appearance.status,'fail');
    assert.equal(summary.scored.results.web.status,'pass');
  }
});

test('new panel reports prove both the stale warning and recovery without backfilling old reports', () => {
  const web = structuredClone(base);
  const steps = web.result.panel.steps;
  for (const step of steps) step.noticeVisible = step.stale;
  const status = () => verify([web]).scored.results.web.status;
  assert.equal(status(),'pass');
  steps[3].noticeVisible = true;
  assert.equal(status(),'fail');
  steps[3].noticeVisible = false;
  delete steps[2].noticeVisible;
  assert.equal(status(),'fail');
});
