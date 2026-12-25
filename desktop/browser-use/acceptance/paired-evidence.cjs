'use strict';

// Additional observation only. The default workbench and auxiliary scores
// remain comparable with reports from before --paired was introduced.
const fs = require('node:fs');
const {isDeepStrictEqual: same} = require('node:util');
const {samePackage} = require('./package-identity.cjs');
const {summarizeEvidence} = require('./summarize-evidence.cjs');

const steps = ['installed','swapped','released','damaged','repaired','restored','disabled'];
const surfaces = ['Desktop','Web'];

function pairedIssue(report,base) {
  if (report.mode !== 'workbench' || !samePackage(report.package,base) || report.cliCommit !== base.commit ||
      report.defaultReproduced !== true || !same(report.linked,[])) return 'package';
  const r = report.result;
  if (report.passed !== true || report.cleaned !== true || r?.fixtureRemoved !== true ||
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

if (require.main === module) {
  const result = verifyPairedEvidence(process.argv.slice(2).map(file => {
    try { return JSON.parse(fs.readFileSync(file,'utf8')); } catch { return null; }
  }));
  console.log(JSON.stringify(result,null,2));
  if (result.status === 'fail') process.exitCode = 1;
}
module.exports = {verifyPairedEvidence};
