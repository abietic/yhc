'use strict';

// Read only the supplied JSON. A matching observation never becomes a scored round.
const {createHash} = require('node:crypto');
const fs = require('node:fs');
const {isDeepStrictEqual: same} = require('node:util');
const {packageKey, samePackage} = require('./package-identity.cjs');
const {validateTrace} = require('./preview-evidence.cjs');
const {summarizeEvidence, inspectCrossSession, frameSources} = require('./summarize-evidence.cjs');
const {verifyPluginEvidence} = require('./verify-plugin-evidence.cjs');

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
  if (!all(r,'passed','fixtureRemoved','dailyChromePreserved') || r.failedCase || r.remainingProfileProcesses !== 0) return 'cleanup';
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

function verifyAuxiliaryEvidence(reports) {
  const defaults = [], plugins = [], observations = [], issues = [];
  const results = Object.fromEntries(['quiet','watch','manual','auto','cancel','twins','twinsWatch']
    .map(key => [key,{status:'untested'}]));
  for (const r of reports) {
    if (r?.fixture === 'cross-session') observations.push([crossGroup(r.attempts?.[0]?.cross),r]);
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
      else if (key === 'cancel') field = cancelIssue(r,base);
      else if (key.startsWith('twins')) field = twinIssue(r,base,key === 'twinsWatch');
      else field = samePackage(r.package,base) ? crossIssue(r,key) : 'package';
    } catch { field = 'malformed'; }
    if (field) {
      results[key] = {status:'fail',field};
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
  const result = verifyAuxiliaryEvidence(process.argv.slice(2).map(file => {
    try { return JSON.parse(fs.readFileSync(file,'utf8')); } catch { return null; }
  }));
  console.log(JSON.stringify(result,null,2));
  if (result.issues.length) process.exitCode = 1;
}
module.exports = {verifyAuxiliaryEvidence};
