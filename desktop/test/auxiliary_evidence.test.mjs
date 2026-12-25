import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import test from 'node:test';
import {packageKey} from '../browser-use/acceptance/package-identity.cjs';
import {releaseEvidence, verifyAuxiliaryEvidence as verify} from '../browser-use/acceptance/verify-auxiliary-evidence.cjs';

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
    [twins,r=>r.passed=false,'twins.passed'],
    [twins,r=>r.failedCase='handoff','twins.handoff'],
    [twins,r=>r.failedCase='unexpected','twins.failedCase'],
    [twins,r=>Object.assign(r,{package:pkg,watchOnly:true,passed:false,failedCase:'handoff'}),'twinsWatch.handoff'],
    [twins,r=>Object.assign(r,{package:pkg,watchOnly:true,passed:false,failedCase:'handoff',
      remainingProfileProcesses:1}),'twinsWatch.cleanup'],
    [twins,r=>delete r.remainingProfileProcesses,'twins.cleanup'],
    [twins,r=>r.fixtureRemoved=false,'twins.cleanup'],
    [twins,r=>r.dailyChromePreserved=false,'twins.cleanup'],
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

function dualComposer() {
  const page = 'mcp__yhc-chat-browser__observe', observe = 'mcp__yhc-computer-use__observe';
  const write = 'mcp__yhc-computer-use__type_text';
  const turn = {terminal:'completed', fieldChanges:1, passed:true, businessComplete:true,
    strictToolSelection:true, allApprovalsTrusted:true, readBack:true, answerMatches:true, browserRead:true,
    answeredPermissions:4, panelClicks:4, trustedPanelClicks:4, firstWriteShape:{kind:'match'},
    writeComparison:{argumentMatchesExpected:true,fieldMatchesArgument:true,fieldMatchesExpected:true,observationMatchesField:true},
    toolBatches:[[page],[observe],[write],[observe]], toolOutcomes:[
      [{outcome:'page_value_matched'}],[{outcome:'field_value_absent'}],
      [{outcome:'write_acknowledged',argumentMatchesExpected:true}],[{outcome:'field_value_matched'}]]};
  const composer = [[1220,810],[700,560]].map(([width,height]) => ({
    width,height,composer:359,prompt:157,active:[true,true],visible:2,overflow:0,
    promptVisible:true,sendVisible:true,toolsVisible:true,focused:true,keyboard:true,
    noComposingSubmit:true,pauseResume:true,selection:true,
  }));
  return {fixture:'dual-composer',mode:'local-scenario',package:{...pkg},noPreview:true,closePreview:false,
    planned:1,passed:true,interrupted:false,dailyChromePreserved:true,addedDockTiles:0,fixtureRemoved:true,
    attempts:[{index:1,passed:true,bothMounted:true,browserReady:true,composerBrowserDetached:true,
      preview:{neverOpened:true,stayedClosed:true},composer,turn,
      pickers:[['popup','target','selection','allow'].map((stage,i)=>({stage,result:'one',elapsedMs:i}))],
      cleanup:{passed:true,browserDetached:true,windowStillReady:true,windowDetached:true,
        fixtureRemoved:true,remainingProcesses:0,remainingControlDirectories:0}}]};
}

test('dual composer is an optional observation and never scores or establishes a baseline', () => {
  const r = dualComposer();
  assert.equal(verify([base]).auxiliary.dual.status,'untested');
  assert.ok(verify([r]).issues.includes('no-default-package'));
  const result = verify([r,base]);
  assert.deepEqual(result.issues,[]);
  assert.equal(result.auxiliary.dual.status,'pass');
  assert.deepEqual(result.scored,verify([base]).scored);
  assert.deepEqual(verify([base,r,r]).issues,['dual.duplicate']);
});

test('dual composer rejects mixed builds, incomplete transfers and UI or cleanup contradictions', () => {
  for (const [bad,field] of [
    [(a,r)=>r.package.backendSHA256='9'.repeat(64),'package'],
    [(a,r)=>r.mode='live','mode'], [(a,r)=>r.noPreview=false,'mode'],
    [a=>a.preview.stayedClosed=false,'preview'], [a=>a.pickers[0].pop(),'pickers[0]'],
    [a=>a.turn.fieldChanges++,'task'], [a=>a.turn.trustedPanelClicks--,'turn.trustedPanelClicks'],
    [a=>a.turn.writeComparison.fieldMatchesArgument=false,'turn.writeComparison.fieldMatchesArgument'],
    [a=>a.turn.toolBatches.push(a.turn.toolBatches[2]),'turn.toolBatches'],
    [a=>a.turn.toolOutcomes[3][0].outcome='wrong','turn.toolOutcomes[3]'],
    [a=>a.turn.firstWriteShape.kind='mismatch','turn.firstWriteShape'],
    [a=>a.turn.browserRead=false,'turn.browserRead'], [a=>delete a.composerBrowserDetached,'composerBrowserDetached'],
    [a=>a.composer.pop(),'composer'], [a=>a.composer.reverse(),'composer[0].width'],
    [a=>a.composer[1].active.pop(),'composer[1].active'], [a=>a.composer[0].prompt=0,'composer[0].prompt'],
    [a=>a.composer[1].overflow=1,'composer[1].overflow'], [a=>delete a.composer[1].selection,'composer[1].selection'],
    [a=>a.composer[0].pauseResume=false,'composer[0].pauseResume'],
    [a=>a.composer[1].noComposingSubmit=false,'composer[1].noComposingSubmit'],
    [a=>a.cleanup.windowStillReady=false,'cleanup.windowStillReady'],
    [a=>delete a.cleanup.remainingProcesses,'cleanup.remainingProcesses'],
    [a=>a.cleanup.remainingControlDirectories=1,'cleanup.remainingControlDirectories'],
  ]) {
    const r = dualComposer();
    bad(r.attempts[0],r);
    const result = verify([base,r]);
    assert.deepEqual(result.issues,['dual.'+field]);
    assert.equal(result.auxiliary.dual.status,'fail');
    assert.equal(result.scored.results.web.status,'pass');
  }
});

function layoutReport(versioned = false) {
  const report = dualComposer();
  const a = report.attempts[0];
  a.approvalLayout = Array.from({length:4}, () => ({gap:8,separated:true,readable:true,actions:true}));
  a.sidebarGap = 8;
  for (const row of a.composer) Object.assign(row,{draftGap:8,browserGap:8,computerGap:8,pausedGap:8});
  if (versioned) Object.assign(a,{layoutVersion:1,sidebarComputerGap:8});
  return report;
}

test('dual keeps legacy scores but distinguishes absent, initial and versioned layout coverage', () => {
  const dual = r => verify([base,r]).auxiliary.dual;
  assert.deepEqual(dual(dualComposer()),{status:'pass',layout:{status:'untested'}});
  assert.deepEqual(dual(layoutReport()),{status:'pass',layout:{status:'pass',sidebarComputer:'untested'}});
  assert.deepEqual(dual(layoutReport(true)),{status:'pass',layout:{status:'pass',sidebarComputer:'pass'}});
});

test('dual rejects each clipped layout value and partial records even with passed=true', () => {
  const check = (field,change,versioned=false) => {
    const r = layoutReport(versioned);
    change(r.attempts[0]);
    const result = verify([base,r]);
    assert.deepEqual(result.issues,['dual.'+field],field);
    assert.deepEqual(result.auxiliary.dual,{status:'fail',field});
    assert.deepEqual(result.scored,verify([base]).scored);
  };
  for (let i=0;i<4;i++) {
    for (const key of ['gap','separated','readable','actions']) {
      check('approvalLayout['+i+'].'+key,a=>a.approvalLayout[i][key]=key==='gap'?7:false);
    }
  }
  check('approvalLayout',a=>a.approvalLayout.pop());
  for (let i=0;i<2;i++) {
    for (const key of ['draftGap','browserGap','computerGap','pausedGap']) {
      check('composer['+i+'].'+key,a=>a.composer[i][key]=7);
    }
  }
  check('sidebarGap',a=>a.sidebarGap=7);
  check('approvalLayout',a=>delete a.approvalLayout);
  check('composer[1].computerGap',a=>delete a.composer[1].computerGap);
  check('sidebarGap',a=>delete a.sidebarGap);
  check('approvalLayout[1].actions',a=>a.approvalLayout[1].actions=1);
  check('approvalLayout[2].gap',a=>a.approvalLayout[2]=null);
  for (const bad of ['8',NaN,Infinity,null,7.99]) {
    check('sidebarComputerGap',a=>a.sidebarComputerGap=bad,true);
    check('approvalLayout[3].gap',a=>a.approvalLayout[3].gap=bad);
  }
  check('sidebarComputerGap',a=>delete a.sidebarComputerGap,true);
  check('layoutVersion',a=>delete a.layoutVersion,true);
  check('layoutVersion',a=>a.layoutVersion=2,true);
  check('approvalLayout',a=>{
    delete a.approvalLayout;
    delete a.sidebarGap;
    for (const row of a.composer) for (const k of Object.keys(row)) if (k.endsWith('Gap')) delete row[k];
    a.composer[1].pausedGap=12;
  });
});

function releaseExample() {
  const release = {dropOldText:100,oldTextDetached:200,dropBrowser:400,browserDetached:500,
    dropReplacement:700,replacementDetached:800,closeB:900,removedFromList:1200,confirmed:1300,
    endScenario:1400,beforeCleanup:1500,beforeSweep:1600,afterSweep:1700};
  const stages = Object.entries(release);
  release.directories = [
    ['textedit1',50,210],['textedit2',300,1250],['browser1',350,500],['browser2',600,800],
  ].map(([role,seen,absent]) => ({
    role,seen,absent,processGone:absent,
    ...Object.fromEntries(stages.filter(([,ms])=>ms>=seen).map(([key,ms])=>[key,ms>=absent?'absent':'present'])),
  }));
  return release;
}

test('offline release checks both waits, not the duration of the close request', () => {
  const original = releaseExample();
  const check = release => releaseEvidence({release});
  assert.deepEqual(check(original),{status:'pass',sinceCloseMs:400,afterRemovalMs:100});
  assert.equal(check({...original,removedFromList:899}).status,'fail');
  for (const mutate of [
    r=>r.directories.pop(), r=>r.directories[1].role='browser1', r=>r.directories[1].confirmed='present',
    r=>r.directories[0].beforeSweep='present', r=>r.directories[2].replaced=600, r=>r.directories[3].inspectFailed=800,
    r=>r.confirmed=1199, r=>r.timedOut=1500, r=>delete r.beforeCleanup,
    r=>r.directories[3].seen=null, r=>r.directories[1].absent=1301,
    r=>delete r.directories[1].processGone,r=>r.directories[3].endScenario='unknown',
    r=>r.directories[0].absent=401, r=>r.directories[0].afterSweep='replaced',
    r=>r.directories[2].role='other', r=>r.directories[0]=null,
  ]) {
    const value=structuredClone(original);
    mutate(value);
    assert.equal(check(value).status,'fail',String(mutate));
  }
  const delay=(start,by) => {
    const r=structuredClone(original);
    for(const [key,ms] of Object.entries(r)) if(Number.isInteger(ms)&&ms>=start) r[key]+=by;
    for(const row of r.directories) for(const key of ['seen','absent','processGone']) if(row[key]>=start) row[key]+=by;
    return r;
  };
  assert.equal(check(delay(1200,15000)).status,'pass');
  assert.equal(check(delay(1250,9900)).status,'fail');
  assert.equal(check(delay(210,9990)).status,'fail');
  assert.equal(check(delay(1250,9899)).status,'pass');
});

test('a directory cannot disappear or lose its process before its own disconnect', () => {
  for(const [i,key] of ['dropOldText','closeB','dropBrowser','dropReplacement'].entries()){
    const release=releaseExample(),row=release.directories[i];
    row.processGone=release[key]-1;
    assert.equal(releaseEvidence({release}).status,'fail',row.role+' process');
    row.processGone=release[key];
    row.absent=release[key];
    for(const [stage,t] of Object.entries(release)) if(t>=release[key]) row[stage]='absent';
    assert.deepEqual(releaseEvidence({release}),{status:'fail',field:row.role+'.'+key});
  }
});

test('unversioned absence is untested, current or explicitly requested evidence is required', () => {
  assert.deepEqual(releaseEvidence({}),{status:'untested'});
  assert.equal(releaseEvidence({},true).status,'fail');
  assert.equal(releaseEvidence({releaseVersion:1}).status,'fail');
  assert.equal(releaseEvidence({release:null}).status,'fail');
  assert.equal(releaseEvidence({releaseVersion:2,release:releaseExample()}).status,'fail');
  assert.equal(releaseEvidence({releaseVersion:1,release:releaseExample()}).status,'pass');
});

test('cross-session verification keeps the default score and reports missing or contradictory releases', () => {
  const trace = {
    windows:['preview','computer','textedit','textedit','preview','preview'].map((kind,i)=>({
      kind,owner:i<2?'A':'B',action:i===1?'watch':'status',generation:i+1,focused:false,
      requested:1,replies:1,shown:1,renderReady:2,created:0,lastRequest:1,closed:3,late:0,replyAfterClose:0,
    })),
    denials:['stale-window','browser_changed','browser_changed','browser_busy',...Array(4).fill('browser_changed')]
      .map((reason,i)=>({reason,owner:i?'B':'A',action:i===3?'preview':i?'disconnect':'resume'})),
  };
  const checks = ['both-mounted','visible-actions','native-epoch','new-workspace','no-inheritance',
    'legacy-textedit','name-conflict','remove-via-new','new-textedit-legacy-browser','stale-id-cross-session',
    'concurrent-remount','remove-via-legacy','close-b-while-attached','return-a','authorized-copy-after-return'];
  const cross={checks,step:checks.at(-1),trace,automatic:false,passed:true,pauseHidesNativeOnly:true,
    visibleAfterResume:true,projected:[false,true,true,true],originalDirs:2,privateDirectoriesReleased:4,
    browserActions:['observe','click','type','select_text','insert_text','drag','scroll'],
    nativeActions:['observe','press','type_text','scroll','press_key'],legacyTextActions:['observe_document','append_text']};
  const record = {package:pkg,fixture:'cross-session',mode:'local-scenario',passed:true,planned:1,interrupted:false,
    noPreview:false,closePreview:false,fixtureRemoved:true,dailyChromePreserved:true,addedDockTiles:0,
    attempts:[{cross,index:1,bothMounted:true,passed:true,
      pickers:[['popup','target','selection','allow'].map((stage,i)=>({stage,result:'one',elapsedMs:i}))],
      cleanup:{passed:true,browserDetached:true,windowStillReady:true,windowDetached:true,fixtureRemoved:true,
        remainingProcesses:0,remainingControlDirectories:0},
      turn:{terminal:'completed',passed:true,fieldChanges:1,businessComplete:true,strictToolSelection:true,
        allApprovalsTrusted:true,readBack:true,answerMatches:true}}]};
  const run=options=>verify([base,record],options);
  assert.equal(run().auxiliary.manual.status,'pass');
  assert.equal(run().auxiliary.manual.release.status,'untested');
  assert.deepEqual(run({requireRelease:true}).issues,['manual.cross.release.missing']);
  cross.releaseVersion=1;
  assert.deepEqual(run().issues,['manual.cross.release.missing']);
  cross.release=releaseExample();
  assert.equal(run().auxiliary.manual.release.status,'pass');
  cross.release.directories[3].confirmed='present';
  assert.deepEqual(run().issues,['manual.cross.release.browser2.confirmed']);
  assert.deepEqual(run().scored,verify([base]).scored);
  assert.equal(run().auxiliary.manual.status,'fail');
});
