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
