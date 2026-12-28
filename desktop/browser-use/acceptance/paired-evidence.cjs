'use strict';

// Additional observation only. The default workbench and auxiliary scores
// remain comparable with reports from before --paired was introduced.
const fs = require('node:fs');
const {isDeepStrictEqual: same} = require('node:util');
const {verifyWait} = require('./paired-wait.cjs');
const {samePackage} = require('./package-identity.cjs');
const {summarizeEvidence} = require('./summarize-evidence.cjs');

const steps = ['installed','swapped','released','damaged','repaired','restored','disabled'];
const surfaces = ['Desktop','Web'];

function pairedIssue(report,base) {
  if (report.mode !== 'workbench' || !samePackage(report.package,base) || report.cliCommit !== base.commit ||
      report.defaultReproduced !== true || !same(report.linked,[])) return 'package';
  const r = report.result;
  if (report.passed !== true) return report.cleaned === false ? 'cleanup' : 'exercise';
  if (report.cleaned !== true || r?.fixtureRemoved !== true ||
      r.backendExited !== true) return 'cleanup';
  if (r.pairFragmentCleared !== true || !same(r.sharedListener,['paired',...steps,'web-closed'])) return 'listener';
  if (r.realResponsesReleasedAfterSwitch !== 2) return 'release';
  if (r.webClosed !== true || r.desktopResponsive !== true || r.fallbackFocused !== true) return 'disconnect';
  if (!Array.isArray(r.observations) || r.observations.length !== 14) return 'observations';
  if (!Array.isArray(r.switches) || r.switches.length !== 4) return 'switches';
  // Older pairs measured passive refresh only. A current receipt must
  // independently demonstrate keyboard return, first edit and pointer entry.
  if (base.resourceVersion || Object.hasOwn(r,'returns')) {
    if (r.switches.some(item => item?.focused !== false) ||
        !same(r.returns,surfaces.map(surface => ({surface,keyboard:{focused:true,range:[1,3]},
          firstInput:true,mouse:{focused:true,range:[0,0]}})))) return 'returns';
  }
  let n = 0, m = 0;
  for (const [index,step] of steps.entries()) {
    for (const [i,surface] of surfaces.entries()) {
      const row = r.observations[n++];
      const project = ['alpha','beta'][index >= 1 && index <= 4 ? 1-i : i];
      if (row?.step !== step || row.surface !== surface || row.project !== project ||
          row.activeTab !== (step === 'disabled' ? 'Activity' : 'Session facts') ||
          row.sessionMatches !== true || row.stale !== (step === 'damaged') ||
          row.ownDraftAndFocus !== true || !same(row.selection,[1,3]) ||
          (i && row.noDesktopBridge !== true)) return step+'.'+surface;
      if (step !== 'swapped' && step !== 'restored') continue;
      const sample = r.switches[m++];
      const range = sample?.selection;
      if (sample?.step !== step || sample.surface !== surface || sample.draftMatches !== true ||
          typeof sample.focused !== 'boolean' || !Array.isArray(range) || range.length !== 2 ||
          !range.every(Number.isSafeInteger) || range[0] < 0 || range[1] < range[0] ||
          range[1] > (step === 'swapped' ? 0 : (surface+' 独立草稿 '+project).length)) return 'switches';
    }
  }
}

function verifyPairedEvidence(reports) {
  const pairs = reports.filter(r => r?.fixture === 'paired');
  const defaults = reports.filter(r => r?.fixture !== 'paired');
  const {issues,results} = summarizeEvidence(defaults);
  if (issues.length || defaults.length !== 2 || results.desktop.status !== 'pass' || results.web.status !== 'pass') {
    return {status:'fail',field:'defaults'};
  }
  if (!pairs.length) return {status:'untested'};
  if (pairs.length !== 1) return {status:'fail',field:'duplicate'};
  const field = pairedIssue(pairs[0],defaults[0].package);
  return field ? {status:'fail',field} : {status:'pass',commit:defaults[0].package.commit,steps:7,observations:14,
    ...(pairs[0].result.returns ? {editingReturns:2} : {})};
}

// Check transitions separately, on the same package as a complete --paired run.
function verifyTransitions(reports) {
  return verifyMatrix(reports,'transition');
}

function verifyWaitEvidence(reports) {
  return verifyMatrix(reports,'wait');
}

// A thrown exercise has no result or success marker. Only diagnose rejected
// receipts here. Diagnostic data can never make the original checks pass.
function cleanupStatus(record,keys) {
  if (keys.some(key => record?.[key] === false)) return 'fail';
  return keys.every(key => record?.[key] === true) ? 'pass' : 'untested';
}

function failedExercise(report,fixture) {
  const {diagnostics:d} = report;
  const outer = ['browser','desktop','fixture','backend'];
  const inner = ['visibility','manifest','request','observer','tracker','focusObserver'];
  const groups = d?.groups;
  const count = fixture === 'wait' ? 12 : 4;
  const index = Array.isArray(groups) ? groups.findIndex(row => row?.failure) : -1;
  const step = d?.failure?.step;
  const failure = {status:'fail',field:report.cleaned === false || outer.includes(step) ? 'cleanup' :
    step === 'launch' ? 'launch' : 'exercise'};
  if (!d) return failure;
  failure.cleanup = {outer:cleanupStatus(d.cleanup,outer)};
  if (index < 0 || groups.length > count || index !== groups.length-1) return failure;
  const row = groups[index];
  // Do not echo arbitrary diagnostic text from a user-provided report.
  const known = ['observe','prepare','hold','switch','dom-beforeHide','native-beforeHide','hide',
    'disable','measure','settled','visibility-events','native-returned','dom-returned','draft','reenable',...inner];
  if (known.includes(row.failure.step)) failure.field = row.failure.step;
  failure.group = index+1;
  failure.notRun = count-groups.length;
  failure.cleanup.group = cleanupStatus(row.cleanup,row.surface === 'Web' ? inner.slice(0,-1) : inner);
  return failure;
}

function verifyMatrix(reports,fixture) {
  const extra = reports.filter(r => r?.fixture === fixture);
  const pair = verifyPairedEvidence(reports.filter(r => r?.fixture !== fixture));
  if (pair.status !== 'pass') return {status:'fail',field:'paired'};
  if (!extra.length) return {status:'untested'};
  if (extra.length !== 1) return {status:'fail',field:'duplicate'};
  const [report] = extra;
  const base = reports.find(r => r.fixture === 'paired').package;
  if (report.mode !== 'workbench' || !samePackage(report.package,base) || report.cliCommit !== base.commit ||
      report.defaultReproduced !== true || !same(report.linked,[])) return {status:'fail',field:'package'};
  const r = report.result;
  if (report.passed !== true) return failedExercise(report,fixture);
  if (report.cleaned !== true || r?.fixtureRemoved !== true ||
      r.backendExited !== true || r.webClosed !== true || r.desktopResponsive !== true) {
    return {status:'fail',field:'cleanup'};
  }
  const checks = ['Web','Desktop'].flatMap(surface => ['draft','tab'].map(focus => ({
    surface,project:(surface==='Web') === (focus==='draft') ? 'alpha' : 'beta',
    focus,focusID:focus==='draft' ? 'prompt' : 'activity-tab',
    focused:true,held:true,peerDisabled:true,events:['hidden','visible'],rendered:false,draftPreserved:true,sessionMatches:true,
  })));
  const modes = fixture==='wait' ? ['release','timeout','edit'] : [null];
  const matrix = modes.flatMap(mode => checks.map(check=>({mode,check})));
  const listener = ['paired',...matrix.map(({mode,check}) =>
    [mode,check.surface,check.focus].filter(Boolean).join('-')),'web-closed'];
  if (r.pairFragmentCleared !== true || !same(r.sharedListener,listener)) return {status:'fail',field:'listener'};
  if (fixture==='wait') {
    if (!Array.isArray(r.checks) || r.checks.length !== matrix.length) return {status:'fail',field:'checks'};
    let observed=0, mismatch=false;
    for (const [i,{mode,check}] of matrix.entries()) {
      const {timing,...actual} = r.checks[i] ?? {};
      const expected = mode==='edit' ? {...check,focusID:'prompt'} : check;
      if (!same(actual,expected)) return {status:'fail',field:'checks['+i+']'};
      if (timing?.mode !== mode) return {status:'fail',field:'checks['+i+'].timing.mode'};
      try { verifyWait(timing); }
      catch { return {status:'fail',field:'checks['+i+'].timing'}; }
      if (timing.panelMatches === true) observed++;
      if (timing.panelMatches === false) mismatch=true;
    }
    // Reading panel content is a new observation, not a historical score.
    const panelAtResume = mismatch ? 'mismatch' : observed===matrix.length ? 'observed' : 'untested';
    return {status:'pass',commit:base.commit,waits:matrix.length,panelAtResume};
  }
  if (!same(r.checks,checks)) return {status:'fail',field:'checks'};
  return {status:'pass',commit:base.commit,transitions:checks.length};
}

if (require.main === module) {
  const transition = process.argv[2] === '--transition';
  const wait = process.argv[2] === '--wait';
  const verify = wait ? verifyWaitEvidence : transition ? verifyTransitions : verifyPairedEvidence;
  const result = verify(process.argv.slice(transition || wait ? 3 : 2).map(file => {
    try { return JSON.parse(fs.readFileSync(file,'utf8')); } catch { return null; }
  }));
  console.log(JSON.stringify(result,null,2));
  if (result.status === 'fail') process.exitCode = 1;
}
module.exports = {verifyPairedEvidence,verifyTransitions,verifyWaitEvidence};
