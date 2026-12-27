import assert from 'node:assert/strict';
import test from 'node:test';
import {verifyPairedEvidence as verify,verifyTransitions} from '../browser-use/acceptance/paired-evidence.cjs';

function reports() {
  const pkg = {commit:'a'.repeat(40), modified:false, arch:'arm64', appArchiveSHA256:'1'.repeat(64),
    nativeHelperSHA256:'2'.repeat(64), backendSHA256:'3'.repeat(64), browserDriverSHA256:'4'.repeat(64)};
  const report = (fixture,result) => ({mode:'workbench',fixture,package:{...pkg},passed:true,cleaned:true,
    defaultReproduced:true,cliCommit:pkg.commit,linked:[],result});
  const panel = {sessionVerified:true,draftFocusSelection:true,nativePanelsPreserved:true,
    steps:['initial','installed','damaged','repaired','disabled'].map((step,i) =>
      ({step,count:[0,1,1,1,0][i],stale:i===2}))};
  const desktop = report('desktop',{panel,mode:'virtualized',messages:206,finalMessages:208,image:{width:640,height:360},
    diffLines:1607,historyRetainedOnAttach:true,streamTailComplete:true,streamDeltasDuringSample:1,
    selection:{mode:'cross',stableAway:true,stableReturned:true,anchorStable:true,focusStable:true}});
  const web = report('web',{panel,oneTimePairing:true,noDesktopBridge:true,actionPanelsHidden:true});
  const steps = ['installed','swapped','released','damaged','repaired','restored','disabled'];
  const observations = [], switches = [];
  for (const step of steps) {
    const original = ['installed','restored','disabled'].includes(step);
    for (const surface of ['Desktop','Web']) {
      const project = original === (surface === 'Desktop') ? 'alpha' : 'beta';
      observations.push({step,surface,project,sessionMatches:true,stale:step==='damaged',ownDraftAndFocus:true,
        activeTab:step==='disabled' ? 'Activity' : 'Session facts',selection:[1,3],noDesktopBridge:surface==='Web'});
      if (['swapped','restored'].includes(step)) {
        switches.push({step,surface,draftMatches:true,focused:false,selection:[0,0]});
      }
    }
  }
  const paired = report('paired',{sharedListener:['paired',...steps,'web-closed'],observations,switches,
    realResponsesReleasedAfterSwitch:2,webClosed:true,desktopResponsive:true,fallbackFocused:true,
    fixtureRemoved:true,backendExited:true,pairFragmentCleared:true});
  return [desktop,web,paired];
}

test('pairing is additional evidence for two passing workbenches of the same build', () => {
  const [desktop,web,paired] = reports();
  assert.equal(verify([web,desktop]).status,'untested');
  assert.equal(verify([paired,desktop,web]).status,'pass');
  for (const list of [[web,paired],[desktop,web,paired,paired],[desktop,desktop,paired],[null,web,paired]]) {
    assert.equal(verify(list).status,'fail');
  }
  for (const mutate of [p=>p.package.backendSHA256='7'.repeat(64),p=>p.cliCommit='',p=>p.linked.push('sample'),
    p=>p.cleaned=false,p=>p.passed=false,p=>p.result=null]) {
    const all = reports();
    mutate(all[2]);
    assert.equal(verify(all).status,'fail');
  }
  web.result.noDesktopBridge = false;
  assert.equal(verify([web,desktop,paired]).status,'fail');
});

test('native content, not a taller emulated viewport, bounds the history and Session facts drafts', () => {
  const items = reports();
  const r = items[0].result;
  const box = (left,top,right,bottom) => ({left,top,right,bottom});
  r.schema = 2;
  assert.equal(verify(items).status,'pass');
  r.schema = 3;
  r.viewport = {width:1440,height:920};
  r.bounds = {
    content:{...r.viewport}, viewport:{...r.viewport}, visible:true, zoom:1,
    timeline:box(240,58,1066,737), composer:box(256,749,1050,896),
    prompt:box(271,767,1035,814), send:box(950,849,1034,883), footer:box(12,882,228,908),
  };
  r.panel = {...r.panel, bounds:structuredClone(r.bounds)};
  const failed = structuredClone(items);
  failed[0].boundsFailure = {issue:'viewport'};
  assert.equal(verify(failed).status,'fail');
  assert.equal(verify(items).status,'pass');
  for (const mutate of [
    x=>x.schema=2, x=>delete x.schema, x=>delete x.bounds, x=>delete x.panel.bounds, x=>delete x.viewport,
    x=>x.panel.bounds.content.height=x.panel.bounds.viewport.height=960,
    x=>x.viewport.height=960, x=>x.bounds.content.width=1439,
    x=>x.bounds.visible=false, x=>x.bounds.zoom=1.25, x=>delete x.bounds.footer,
    x=>x.panel.bounds.footer.bottom=921, x=>x.bounds.prompt.top=-1,
    x=>x.bounds.composer.bottom=913, x=>x.bounds.composer.left+=10,
    x=>x.panel.bounds.send.bottom=923, x=>x.bounds.timeline.bottom=x.bounds.composer.top,
    x=>x.bounds.send.bottom=null, x=>x.bounds.content.height='920',
    x=>{ x.viewport.height=x.bounds.viewport.height=960; x.bounds.composer.bottom=936; x.bounds.send.bottom=923; },
  ]) {
    const bad = structuredClone(items);
    mutate(bad[0].result);
    assert.equal(verify(bad).status,'fail',String(mutate));
  }
});

test('reject incomplete observations, stale projects, bridge leaks, listener changes and cleanup misses', () => {
  for (const change of [
    r=>r.observations.pop(),r=>r.observations[4]=r.observations[3],r=>r.observations[4].project='alpha',
    r=>r.observations[5].noDesktopBridge=false,r=>r.observations[6].stale=false,r=>r.observations[7].sessionMatches=false,
    r=>r.observations[8].stale=true,r=>r.observations[9].ownDraftAndFocus=false,r=>r.observations[10].selection=[0,0],
    r=>r.observations[13].activeTab='Session facts',r=>r.switches[0].selection=[0,1],r=>r.switches[3].draftMatches=false,
    r=>delete r.switches[2].focused,r=>r.switches.shift(),r=>r.sharedListener[4]='other',r=>r.sharedListener.pop(),
    r=>r.realResponsesReleasedAfterSwitch=1,r=>r.pairFragmentCleared=false,r=>r.desktopResponsive=false,
    r=>r.webClosed=false,r=>r.fallbackFocused=false,r=>r.backendExited=false,r=>r.fixtureRemoved=false,
  ]) {
    const all = reports();
    change(all[2].result);
    assert.equal(verify(all).status,'fail',String(change));
  }
  const all = reports();
  Object.assign(all[2].result.switches[2],{focused:true,selection:[1,3]});
  assert.equal(verify(all).status,'pass','active switch selection is observed separately');
});

test('new pairs prove deliberate return before script reselection without changing historical scores', () => {
  const items = reports();
  assert.equal(verify(items).editingReturns,undefined);
  for (const r of items) {
    r.package.resourceVersion = 1;
    r.package.resourceSHA256 = Object.fromEntries(['preview','floating','browser','workbench','webui','renderers']
      .map(group=>[group,'f'.repeat(64)]));
  }
  assert.equal(verify(items).field,'returns');
  items[2].result.returns = ['Desktop','Web'].map(surface=>({surface,keyboard:{focused:true,range:[1,3]},
    firstInput:true,mouse:{focused:true,range:[0,0]}}));
  assert.equal(verify(items).editingReturns,2);
  for (const mutate of [r=>r.returns.reverse(),r=>r.returns.pop(),r=>r.returns[0].firstInput=false,
    r=>r.returns[1].keyboard.range=[0,0],r=>r.returns[0].mouse.range=[1,3],r=>r.switches[1].focused=true]) {
    const bad = structuredClone(items);
    mutate(bad[2].result);
    assert.equal(verify(bad).field,'returns');
  }
});

test('hidden transitions require real response, both focus paths, peer and cleanup on the paired build', () => {
  const original = reports();
  const extra = structuredClone(original[2]);
  extra.fixture = 'transition';
  extra.result = {
    sharedListener:['paired','Web-draft','Web-tab','Desktop-draft','Desktop-tab','web-closed'],
    pairFragmentCleared:true,webClosed:true,desktopResponsive:true,fixtureRemoved:true,backendExited:true,
    checks:[
      ['Web','alpha','draft','prompt'],['Web','beta','tab','activity-tab'],
      ['Desktop','beta','draft','prompt'],['Desktop','alpha','tab','activity-tab'],
    ].map(([surface,project,focus,focusID]) => ({surface,project,focus,focusID,focused:true,held:true,peerDisabled:true,
      events:['hidden','visible'],rendered:false,draftPreserved:true,sessionMatches:true})),
  };
  assert.equal(verifyTransitions(original).status,'untested');
  assert.equal(verifyTransitions([...original,extra]).status,'pass');
  assert.equal(verifyTransitions([...original,extra,extra]).status,'fail');
  assert.equal(verifyTransitions([...original.slice(0,2),extra]).status,'fail');
  for (const damage of [
    r => r.package.commit = 'f'.repeat(40), r => r.cleaned = false, r => delete r.result.backendExited,
    r => r.result.sharedListener.pop(), r => r.result.checks.pop(), r => r.result.checks[0].events = [],
    r => r.result.checks[1].held = false, r => r.result.checks[1].focusID = 'prompt',
    r => r.result.checks[2].focused = false, r => r.result.checks[2].rendered = true, r => delete r.result.checks[2].draftPreserved,
    r => r.result.checks[3].peerDisabled = false, r => r.result.checks[3].project = 'beta',
  ]) {
    const changed = structuredClone(extra);
    damage(changed);
    assert.equal(verifyTransitions([...original,changed]).status,'fail');
  }
});

test('wait groups need their own complete same-package matrix, independent of ordinary transitions',async () => {
  const {verifyWaitEvidence:wait}=await import('../browser-use/acceptance/paired-evidence.cjs');
  const base=reports();
  const extra=structuredClone(base[2]);
  extra.fixture='wait';
  const checks=['release','timeout','edit'].flatMap(mode =>
    ['Web','Desktop'].flatMap(surface => ['draft','tab'].map(focus => ({
      surface,focus,project:(surface==='Web')===(focus==='draft')?'alpha':'beta',
      focusID:mode==='edit'||focus==='draft'?'prompt':'activity-tab',
      focused:true,held:true,peerDisabled:true,events:['hidden','visible'],rendered:false,draftPreserved:true,sessionMatches:true,
      timing:{mode,reason:mode==='release'?'release':'AbortError',observedMs:10,resumeMs:5000,
        endMs:mode==='release'?5000:15000,responseMs:15002,readyMs:2,uiMs:10010,activeAtResume:true,
        tabHitAtResume:true,staleNotice:false,recovered:true,
        ...(mode==='edit'?{editMs:23,editedWhilePending:true}:{})},
    }))));
  extra.result={checks,sharedListener:['paired',...checks.map(c=>[c.timing.mode,c.surface,c.focus].join('-')),'web-closed'],
    webClosed:true,desktopResponsive:true,pairFragmentCleared:true,backendExited:true,fixtureRemoved:true};
  assert.equal(wait(base).status,'untested');
  assert.equal(wait([...base,extra]).status,'pass');
  assert.equal(wait([...base,extra]).panelAtResume,'untested');
  assert.equal(wait([...base,extra,extra]).field,'duplicate');
  for(const change of [
    r=>r.result.checks.splice(8,4),r=>r.result.checks[5]=r.result.checks[4],
    r=>r.result.sharedListener[1]='wrong',r=>r.result.backendExited=false,r=>r.cleaned=false,
    r=>r.defaultReproduced=false,r=>r.package.commit='f'.repeat(40),r=>r.result.checks[4].timing.reason='release',
    r=>r.result.checks[8].timing.editedWhilePending=false,r=>r.result.checks[11].focusID='activity-tab',
    r=>r.result.checks[6].sessionMatches=false,r=>r.result.checks[0]=null,
    r=>r.result.checks[1].timing.mode='timeout',r=>r.result.checks[2].timing=null,
    r=>r.passed=false,
  ]) {
    const r=structuredClone(extra);
    change(r);
    assert.equal(wait([...base,r]).status,'fail',String(change));
  }
  for (const c of checks) c.timing.panelMatches=true;
  assert.equal(wait([...base,extra]).panelAtResume,'observed');
  checks[1].timing.panelMatches=false;
  assert.equal(wait([...base,extra]).panelAtResume,'mismatch');
});

test('a failed wait reports the first failed check independently of restoration and cleanup', async () => {
  const {verifyWaitEvidence} = await import('../browser-use/acceptance/paired-evidence.cjs');
  const base = reports();
  const extra = structuredClone(base[2]);
  extra.fixture = 'wait';
  extra.passed = false;
  delete extra.cleaned;
  delete extra.result;
  const groups = ['release','timeout'].flatMap(mode =>
    ['Web','Desktop'].flatMap(surface => ['draft','tab'].map(focus => ({
      mode,surface,focus,cleanup:{visibility:true,manifest:true,request:true,observer:true,tracker:true,
        focusObserver:surface === 'Desktop' ? true : null},
    }))));
  const last = groups.at(-1);
  last.failure = {step:'native-beforeHide',ms:4814};
  extra.diagnostics = {failure:{step:'exercise'},groups,cleanup:{browser:true,desktop:true,fixture:true,backend:true}};
  const score = () => verifyWaitEvidence([...base,extra]);
  assert.deepEqual(score(),{status:'fail',field:'native-beforeHide',group:8,notRun:4,
    cleanup:{group:'pass',outer:'pass'}});
  last.cleanup.visibility = false;
  extra.diagnostics.cleanup.backend = null;
  assert.deepEqual(score().cleanup,{group:'fail',outer:'untested'});
  assert.equal(score().field,'native-beforeHide');
  delete last.cleanup.visibility;
  extra.diagnostics.cleanup.browser = false;
  assert.deepEqual(score().cleanup,{group:'untested',outer:'fail'});
  last.failure.step = 'sensitive input';
  assert.equal(score().field,'exercise');
  assert.doesNotMatch(JSON.stringify(score()),/sensitive/);
  delete extra.diagnostics;
  assert.deepEqual(score(),{status:'fail',field:'exercise'});
  extra.cleaned = false;
  assert.equal(score().field,'cleanup');
});
