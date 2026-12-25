'use strict';

// Read only the supplied JSON. A matching observation never becomes a scored round.
const {createHash} = require('node:crypto');
const fs = require('node:fs');
const {isDeepStrictEqual: same} = require('node:util');
const {packageKey, samePackage} = require('./package-identity.cjs');
const {releaseEvidence} = require('./release-evidence.cjs');
const {validateTrace} = require('./preview-evidence.cjs');
const {summarizeEvidence, inspectCrossSession, inspectRounds, frameSources} = require('./summarize-evidence.cjs');
const {transferIssue, verifyPluginEvidence} = require('./verify-plugin-evidence.cjs');

const steps = [
  'both-mounted', 'visible-actions', 'native-epoch', 'new-workspace', 'no-inheritance',
  'legacy-textedit', 'name-conflict', 'remove-via-new', 'new-textedit-legacy-browser',
  'stale-id-cross-session', 'concurrent-remount', 'remove-via-legacy', 'close-b-while-attached',
  'return-a', 'authorized-copy-after-return',
];
const all = (obj, ...keys) => keys.every(key => obj?.[key] === true);
const crossGroup = c => c?.quietBatch ? 'quiet' : c?.checkWatch ? 'watch' : c?.automatic ? 'auto' : 'manual';

function crossIssue(report, group) {
  const a = report.attempts?.[0], c = a?.cross;
  if (report.closePreview !== false || report.noPreview !== (group === 'quiet') ||
      (report.quietBatch ?? false) !== (group === 'quiet') || c?.automatic !== (group === 'auto') ||
      (c.quietBatch ?? false) !== (group === 'quiet') || (c.checkWatch ?? false) !== (group === 'watch')) return 'mode';
  const record = {};
  const problem = inspectCrossSession(report, record);
  if (problem) return record.field ?? problem;
  if (Object.hasOwn(a, 'nativeCaptures')) {
    const {native} = frameSources(a);
    if (!native || (group === 'quiet' && (native.computer || native.textedit)) ||
        (group === 'watch' && (!native.computer || !native.textedit))) return 'nativeCaptures';
  }
  if (c.passed !== true || !same(c.checks,steps) || c.step !== steps.at(-1)) return 'cross.checks';
  if (!all(c,'pauseHidesNativeOnly','visibleAfterResume') || !same(c.projected,[false,true,true,true]) ||
      !same(c.browserActions,['observe','click','type','select_text','insert_text','drag','scroll']) ||
      !same(c.nativeActions,['observe','press','type_text','scroll','press_key']) ||
      !same(c.legacyTextActions,['observe_document','append_text'])) return 'cross.actions';
  if (c.originalDirs !== 2 || c.privateDirectoriesReleased !== 4) return 'cross.directories';
  const trace = c.trace;
  if (group === 'quiet' && !same(trace,a.preview.trace)) return 'cross.trace';
  const denied = trace?.denials;
  if (!Array.isArray(denied) || denied.some((d,i) => d.owner !== (i ? 'B' : 'A') ||
      d.action !== (i === 3 ? 'preview' : i ? 'disconnect' : 'resume'))) return 'cross.trace.denials';
  try { validateTrace(trace, c.automatic, c); } catch { return 'cross.trace'; }
  if (['manual','auto'].includes(group) && trace.windows.some(w => w.owner === 'B' && w.action !== 'status'))
    return 'cross.trace.action';
}

function cancelIssue(r, base) {
  if (r.package !== createHash('sha256').update(packageKey(base)).digest('hex')) return 'package';
  if (r.passed !== true || !same(r.steps,['launch','cancel-pending','reject-old-id','cancel-active-turn'])) return 'steps';
  if (r.directories !== 2 || !all(r.advertised,'observe','Bash','WebFetch')) return 'advertised';
  if (!all(r.cleanup,'fixtureRemoved','controlDirectoriesRemoved','sampledProcessesRemoved','dailyChromePreserved')) return 'cleanup';
}

function twinIssue(r, base, watch) {
  if (r.appArchiveSHA256 !== base.appArchiveSHA256 || r.backendSHA256 !== base.backendSHA256 ||
      (Object.hasOwn(r,'watchOnly') && !Object.hasOwn(r,'package')) ||
      (Object.hasOwn(r,'package') && !samePackage(base,r.package)) ||
      r.platform !== 'darwin-' + (base.arch === 'amd64' ? 'x64' : base.arch)) return 'package';
  if (!all(r,'fixtureRemoved','dailyChromePreserved') || r.remainingProfileProcesses !== 0) return 'cleanup';
  if (r.failedCase) return r.failedCase === 'handoff' ? 'handoff' : 'failedCase';
  if (r.passed !== true) return 'passed';
  const h = r.cases.handoff;
  if (Object.keys(r.cases).length !== 1 || !all(h,'localhostOnly','firstTabSelected','secondTabSelected',
      'clearedTarget','closedTabHandbackRejected','identicalURL','crossClientStaleEpochRejected',
      'pausedToolRejected','manualMarkerAccepted','disconnected') ||
      h.profileType !== 'generated' || h.model !== 'scripted-localhost') return 'handoff';
  if (h.selectedActionClicks !== 1 || h.clickRequests !== 1 || h.snapshots !== 3) return 'handoff.actions';
  const f = h.foregroundTyping, {before,after} = h.selectedFrame ?? {};
  if (!Number.isSafeInteger(f?.keysSent) || f.keysSent < 10 || f.keysSent !== f.keysReceived ||
      f.outside !== 0 || f.allExpected !== true || !same(h.passive,[true,true,false,false])) return 'handoff.focus';
  const color = v => Array.isArray(v) && v.length === 4 && v.every(n => Number.isInteger(n) && n >= 0 && n <= 255);
  if (!color(before) || !color(after) || before[2] <= before[0] ||
      after[0] <= after[1] || after[2] <= after[1]) return 'handoff.selectedFrame';
  const t = h.watchTrace;
  if (watch) {
    if (r.watchOnly !== true || t?.watchRequests !== 2 || t.unattributedRequest !== undefined ||
        !Array.isArray(t.windows) || t.windows.length !== 2 || !t.windows.every(w =>
          w.kind === 'chrome' && w.action === 'watch' && w.replies > 0 && w.focused === false &&
          w.late === 0 && w.replyAfterClose === 0 && w.lastRequest <= w.closed)) return 'handoff.watchTrace';
  } else if (t !== undefined || (r.watchOnly ?? false) !== false) return 'handoff.watchTrace';
}

// Older appearance.json files predate the fixture tag. They can only be
// observations and must never establish a baseline by themselves.
function isAppearance(r) {
  return r?.fixture === 'appearance' || (r && !Object.hasOwn(r,'fixture') &&
    !Object.hasOwn(r,'mode') && ['initial','draft','narrow','viewer','restart'].some(k => Object.hasOwn(r,k)));
}

function appearanceIssue(r, base) {
  if (!samePackage(r.package,base)) return 'package';
  if (r.fixture === 'appearance' && r.mode !== 'local-scenario') return 'mode';
  const themeIssue = (value, mode, key) => {
    if (value?.native !== mode) return key+'.native';
    if (value.renderer !== (mode === 'light' ? 'daybreak' : 'polar-night')) return key+'.renderer';
  };
  const initial = themeIssue(r.initial,'light','initial');
  if (initial) return initial;
  for (const [key,width,height] of [['draft',1220,810],['narrow',700,560]]) {
    const size = r[key];
    for (const [field,value] of Object.entries({width,height,visible:0,cancel:0,bodyOverflow:0,scrollOverflow:0})) {
      if (size?.[field] !== value) return key+'.'+field;
    }
    for (const field of ['composer','prompt']) {
      if (!Number.isFinite(size[field]) || size[field] <= 0) return key+'.'+field;
    }
  }
  if (r.narrow.prompt <= r.draft.prompt) return 'narrow.prompt';
  if (r.keyboard !== true) return 'keyboard';
  if (r.activeVisible !== true) return 'activeVisible';
  if (!Array.isArray(r.viewer) || r.viewer.length !== 3) return 'viewer';
  for (const [i,mode] of ['light','dark','light'].entries()) {
    const v = r.viewer[i], key = 'viewer['+i+']';
    if (v?.mode !== mode) return key+'.mode';
    const field = themeIssue(v,mode,key);
    if (field) return field;
    const surface = mode === 'light' ? 'rgb(255, 255, 255)' : 'rgb(21, 29, 49)';
    if (!same(v.colors,[surface,surface])) return key+'.colors';
  }
  const restart = themeIssue(r.restart,'dark','restart');
  if (restart) return restart;
  return ['disconnect','dailyChromePreserved','fixtureRemoved','passed'].find(key => r[key] !== true);
}

// Before #420 no geometry was saved. The first unversioned layout saved
// only Browser at 890 px. Any footprint of a contract requires all of it.
function dualLayoutIssue(a, result) {
  const gaps = ['draftGap','browserGap','computerGap','pausedGap'];
  const versioned = Object.hasOwn(a,'layoutVersion') || Object.hasOwn(a,'sidebarComputerGap');
  if (versioned && a.layoutVersion !== 1) return 'layoutVersion';
  if (!versioned && !Object.hasOwn(a,'approvalLayout') && !Object.hasOwn(a,'sidebarGap') &&
      !a.composer.some(row => gaps.some(key => Object.hasOwn(row,key)))) {
    result.layout = {status:'untested'};
    return;
  }
  const validGap = value => Number.isFinite(value) && value >= 8;
  if (!Array.isArray(a.approvalLayout) || a.approvalLayout.length !== 4) return 'approvalLayout';
  for (const [i,card] of a.approvalLayout.entries()) {
    if (!validGap(card?.gap)) return 'approvalLayout['+i+'].gap';
    for (const key of ['separated','readable','actions']) {
      if (card[key] !== true) return 'approvalLayout['+i+'].'+key;
    }
  }
  for (const [i,row] of a.composer.entries()) {
    for (const key of gaps) if (!validGap(row[key])) return 'composer['+i+'].'+key;
  }
  if (!validGap(a.sidebarGap)) return 'sidebarGap';
  if (versioned && !validGap(a.sidebarComputerGap)) return 'sidebarComputerGap';
  result.layout = {status:'pass',sidebarComputer:versioned ? 'pass' : 'untested'};
}

function dualIssue(report, base, result) {
  if (!samePackage(report.package,base)) return 'package';
  if (report.mode !== 'local-scenario' || report.noPreview !== true || report.closePreview !== false ||
      (report.quietBatch ?? false) !== false) return 'mode';
  const record = {};
  const problem = inspectRounds(report,1,record);
  if (problem) return record.field ?? problem;
  const a = report.attempts[0];
  if (a.browserReady !== true) return 'browserReady';
  if (a.composerBrowserDetached !== true) return 'composerBrowserDetached';
  if (a.turn.browserRead !== true) return 'turn.browserRead';
  if (a.turn.firstWriteShape?.kind !== 'match') return 'turn.firstWriteShape';
  const transfer = transferIssue(a.turn);
  if (transfer) return transfer;
  const sizes = [[1220,810],[700,560]];
  if (!Array.isArray(a.composer) || a.composer.length !== sizes.length) return 'composer';
  for (const [i,[width,height]] of sizes.entries()) {
    const row = a.composer[i], key = 'composer['+i+'].';
    for (const [field,value] of Object.entries({width,height,visible:2,overflow:0})) {
      if (row?.[field] !== value) return key+field;
    }
    if (!same(row.active,[true,true])) return key+'active';
    for (const field of ['prompt','composer']) {
      if (!Number.isFinite(row[field]) || row[field] <= 0) return key+field;
    }
    for (const field of ['promptVisible','sendVisible','toolsVisible','focused','keyboard',
      'noComposingSubmit','pauseResume','selection']) {
      if (row[field] !== true) return key+field;
    }
  }
  return dualLayoutIssue(a,result);
}

function verifyAuxiliaryEvidence(reports, {requireRelease = false} = {}) {
  const defaults = [], plugins = [], observations = [], issues = [];
  const results = Object.fromEntries(['quiet','watch','manual','auto','cancel','twins','twinsWatch','appearance','dual']
    .map(key => [key,{status:'untested'}]));
  for (const r of reports) {
    if (r?.fixture === 'dual-composer') observations.push(['dual',r]);
    else if (isAppearance(r)) observations.push(['appearance',r]);
    else if (r?.fixture === 'cross-session') observations.push([crossGroup(r.attempts?.[0]?.cross),r]);
    else if (r?.cases?.handoff) observations.push([r.watchOnly ? 'twinsWatch' : 'twins',r]);
    else if (typeof r?.package === 'string') observations.push(['cancel',r]);
    else if (['plugins','project'].includes(r?.fixture)) plugins.push(r);
    else defaults.push(r);
  }
  const scored = summarizeEvidence(defaults);
  issues.push(...scored.issues);
  const source = scored.records.find(r => r.status === 'pass');
  const base = source && defaults[source.input-1].package;
  if (!base && !issues.includes('no-default-package')) issues.push('no-default-package');
  for (const [key,r] of observations) {
    const record = results[key];
    let field;
    try {
      if (record.status !== 'untested') field = 'duplicate';
      else if (!base) field = 'no-default-package';
      else if (key === 'dual') field = dualIssue(r,base,record);
      else if (key === 'appearance') field = appearanceIssue(r,base);
      else if (key === 'cancel') field = cancelIssue(r,base);
      else if (key.startsWith('twins')) field = twinIssue(r,base,key === 'twinsWatch');
      else if (!samePackage(r.package,base)) field = 'package';
      else {
        field = crossIssue(r,key);
        const cross = r.attempts?.[0]?.cross;
        if (cross) {
          record.release = releaseEvidence(cross,requireRelease);
          if (record.release.status === 'fail') field ??= 'cross.release.' + record.release.field;
        }
      }
    } catch { field = 'malformed'; }
    if (field) {
      results[key] = {status:'fail',field,...(record.release && field !== 'duplicate' ? {release:record.release} : {})};
      issues.push(key+'.'+field);
    } else {
      if (r.fixture === 'cross-session') record.frames = frameSources(r.attempts[0]);
      record.status = key.startsWith('twins') && !r.package ? 'partial' : 'pass';
    }
  }
  const special = verifyPluginEvidence(base,plugins);
  issues.push(...special.issues);
  return {schemaVersion:1, scored, auxiliary:results, special:special.results, issues};
}

if (require.main === module) {
  const requireRelease = process.argv[2] === '--require-release';
  const result = verifyAuxiliaryEvidence(process.argv.slice(requireRelease ? 3 : 2).map(file => {
    try { return JSON.parse(fs.readFileSync(file,'utf8')); } catch { return null; }
  }), {requireRelease});
  console.log(JSON.stringify(result,null,2));
  if (result.issues.length) process.exitCode = 1;
}
module.exports = {verifyAuxiliaryEvidence,releaseEvidence};
