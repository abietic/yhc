'use strict';

// Read local reports only. No discovery, retries, live calls or release decision.
const fs = require('node:fs');
const { createHash } = require('node:crypto');
const { packageKey, samePackage } = require('./package-identity.cjs');
const { boundsIssue } = require('../../scripts/workbench_bounds.cjs');
const { quietTraceOK } = require('./preview-observer.cjs');
const { recoveryVerified } = require('./cross-window-recovery.cjs');

const groups = {
  desktop:['workbench',1], web:['workbench',1], ownership:['local-scenario',1],
  recovery:['scripted',2], orders:['live',6], text:['live',6], pixels:['live',6],
  fixed:['live',6], offset:['live',1],
};
const allTrue = (value,...keys) => keys.every(key => value?.[key] === true);

function workbenchOK(report) {
  const {result,fixture} = report;
  const panel = result?.panel;
  if (panel && Object.hasOwn(panel,'transport') && (panel.transport?.failures !== 2 ||
      !allTrue(panel.transport,'noticeVisible','recovered','draftFocusSelection'))) return false;
  if (panel && Object.hasOwn(panel,'switching') && (panel.switching?.projects !== 2 ||
      panel.switching.sessions !== 2 ||
      !allTrue(panel.switching,'lateCatalog','activeFacts','draftsIsolated','fallbackFocused'))) return false;
  const notices = Array.isArray(panel?.steps) && panel.steps.some(step => step && Object.hasOwn(step,'noticeVisible'));
  const steps = ['initial','installed','damaged','repaired','disabled'];
  if (!allTrue(report,'passed','cleaned','defaultReproduced') || report.cliCommit !== report.package.commit ||
      !Array.isArray(report.linked) || report.linked.length !== 0 ||
      !allTrue(panel,'sessionVerified','draftFocusSelection','nativePanelsPreserved') ||
      !Array.isArray(panel.steps) || panel.steps.length !== steps.length ||
      !panel.steps.every((s,i) => s?.step === steps[i] && s.count === [0,1,1,1,0][i] && s.stale === (i===2) &&
        (!notices || s.noticeVisible === s.stale))) return false;
  if (fixture === 'web') return allTrue(result,'oneTimePairing','noDesktopBridge','actionPanelsHidden');
  // A legacy report cannot certify native geometry. Reject mixed or partial samples.
  if (Object.hasOwn(report,'boundsFailure')) return false;
  if (result.schema === 3) {
    if (boundsIssue(result.bounds,result.viewport) || boundsIssue(panel.bounds,result.viewport)) return false;
  } else if (Object.hasOwn(result,'bounds') || Object.hasOwn(panel,'bounds') ||
      (Object.hasOwn(result,'schema') && ![1,2].includes(result.schema))) return false;
  return result.mode === 'virtualized' && result.messages === 206 && result.finalMessages === 208 &&
    result.image?.width === 640 && result.image.height === 360 && result.diffLines === 1607 &&
    allTrue(result,'historyRetainedOnAttach','streamTailComplete') && result.streamDeltasDuringSample > 0 &&
    result.selection?.mode === 'cross' && allTrue(result.selection,'stableAway','stableReturned','anchorStable','focusStable');
}

function ownershipOK({native, handoff}) {
  return allTrue(native,'oldAuthorizationRejected','pairedReadback','replayRejected',
    'originalUnavailable','replacementUnchanged','socketsRemoved') && native.changes === 1 &&
    native.replacementOutcome === 'rejected' && native.foregroundCharacters > 0 &&
    allTrue(handoff,'writeBlocked','staleResumeRejected') &&
    handoff.approvals === 2 && JSON.stringify(handoff.epochs) === '[0,1,2]';
}

function liveOK({turn, pixelSHA256, localScript, native, plugins, handoff}, fixture, provider) {
  const pixels = ['pixels','fixed','offset'].includes(fixture);
  if (localScript || native || plugins || handoff || provider?.name !== 'deepseek' ||
      provider.model !== (pixels ? 'deepseek-flash' : 'deepseek-v4-pro')) return false;
  const mounted = name => typeof name === 'string' && /^mcp__yhc-(chat-browser|computer-use)__[a-z][a-z0-9_]*$/.test(name);
  const batches = turn.toolBatches;
  if ((fixture === 'orders' && turn.pixelEvidence) || (pixels && turn.orderEvidence)) return false;
  if (!Number.isSafeInteger(turn.trustedPanelClicks) || turn.trustedPanelClicks < 1 ||
      turn.panelClicks !== turn.trustedPanelClicks || turn.answeredPermissions !== turn.panelClicks) return false;
  if (!Array.isArray(batches) || !batches.every(Array.isArray) ||
      ![batches.flat(), turn.requestedTools, turn.executedTools].every(names =>
        Array.isArray(names) && names.length > 0 && names.every(mounted)) ||
      batches.flat().filter(t=>t==='mcp__yhc-computer-use__type_text').length !== 1 ||
      turn.firstWriteShape?.kind !== 'match' || !allTrue(turn.writeComparison,'argumentMatchesExpected',
        'fieldMatchesArgument','fieldMatchesExpected','observationMatchesField')) return false;
  if (pixels) return typeof pixelSHA256 === 'string' && /^[a-f0-9]{64}$/.test(pixelSHA256) &&
    turn.pixelEvidence?.writeRequests === 1 && allTrue(turn.pixelEvidence,'pageImageAttached',
      'pageScreenshotBeforeWrite','noTextReadBeforeWrite','onlyPixelTools','readBackField');
  if (fixture === 'orders') return turn.orderEvidence?.writeRequests === 1 &&
    allTrue(turn.orderEvidence,'firstObserveBeforeWrite','pendingRowObserved','decoyRowObserved','confirmedField');
  return turn.browserRead === true && !turn.orderEvidence && !turn.pixelEvidence;
}

// Validate the recorded steps independently of the runner's overall verdict.
// Ownership also selects the original editor and reconnects to it.
function pickerProblem(pickers, count) {
  if (!Array.isArray(pickers) || pickers.length !== count) return 'pickers';
  const stages = ['popup','target','selection','allow'];
  for (const [i, trace] of pickers.entries()) {
    if (!Array.isArray(trace) || trace.length !== stages.length) return `pickers[${i}]`;
    let elapsed = 0;
    for (const [j, stage] of stages.entries()) {
      const step = trace[j];
      if (step?.stage !== stage || step.result !== 'one' ||
          !Number.isSafeInteger(step.elapsedMs) || step.elapsedMs < elapsed) return `pickers[${i}].${stage}`;
      elapsed = step.elapsedMs;
    }
  }
}

function inspectRounds(report, planned, record) {
  return inspectAttemptContract(report, planned, record, true);
}

// Watching scenarios run outside the scorecard. They validate their own preview
// policy while sharing the exact picker, turn and teardown checks.
function inspectCrossSession(report, record) {
  if (report.fixture !== 'cross-session' || report.mode !== 'local-scenario') return 'mode';
  return inspectAttemptContract(report, 1, record, report.noPreview);
}

// Keep business scores and the scope of the preview observation independent.
// Missing telemetry must not be reported as zero screen captures.
function frameSources(attempt) {
  const windows = (attempt.preview?.trace ?? attempt.cross?.trace)?.windows;
  const native = attempt.nativeCaptures;
  const validTimes = times => Array.isArray(times) && times.every(ms => Number.isSafeInteger(ms) && ms >= 0);
  let counts = null;
  if (validTimes(native?.computer)) {
    if (!attempt.cross && native.scope === 'single-window' && native.textedit === null) {
      counts = {computer:native.computer.length, textedit:null};
    } else if (native.scope === undefined && validTimes(native.textedit)) {
      counts = {computer:native.computer.length, textedit:native.textedit.length};
    }
  }
  const batches = attempt.turn?.toolBatches;
  const tools = Array.isArray(batches) && batches.every(Array.isArray) ? batches.flat() : null;
  const preview = Array.isArray(windows) ? Object.fromEntries(
    ['requested','replies','rejected','late','replyAfterClose','rejectAfterClose'].map(key => [
      key, windows.every(w => Number.isSafeInteger(w?.[key]) && w[key] >= 0) ?
        windows.reduce((n,w) => n+w[key], 0) : null,
    ])) : null;
  return {
    preview,
    native: counts,
    screenshotTools: tools && {
      computer:tools.filter(n => n === 'mcp__yhc-computer-use__screenshot').length,
      cdp:tools.filter(n => n === 'mcp__yhc-chat-browser__screenshot').length,
    },
  };
}

function inspectAttemptContract(report, planned, record, requireSilence) {
  const {attempts,fixture} = report;
  if (!Array.isArray(attempts)) return 'missing-attempts';
  const strict = report.quietBatch === true;
  record.previewMode = strict ? 'quiet-batch' : report.noPreview ? 'no-preview' :
    report.closePreview ? 'close-preview' : 'automatic';
  record.quietTrace = !strict ? 'untested' :
    report.noPreview === true && report.closePreview === false && attempts.length === planned &&
    attempts.every(a => allTrue(a?.preview,'neverOpened','stayedClosed','traceVerified') &&
      quietTraceOK(a.preview.trace)) ? 'pass' : 'fail';
  record.frames = attempts.map(frameSources);
  const failed = attempts.find(a=>a?.failedPhase);
  if (['browser-panel','computer-panel','native-pick','native-reconnect','select-receipt','model'].includes(failed?.failedPhase)) {
    record.failedPhase = failed.failedPhase;
  }
  record.businessPassed = attempts.filter(a=>a?.turn?.passed === true).length;
  if (report.planned !== planned || attempts.length !== planned || attempts.some((a,i)=>a?.index !== i+1)) return 'rounds';
  if (!allTrue(report,'fixtureRemoved','dailyChromePreserved') || report.addedDockTiles !== 0) return 'cleanup';
  if (report.interrupted !== false || report.failedPhase || attempts.some(a=>a.bothMounted !== true)) return 'incomplete';
  if (requireSilence && (report.noPreview !== true || report.closePreview || attempts.some(a => !allTrue(a.preview,'neverOpened','stayedClosed')))) return 'preview';
  if (report.quietBatch && record.quietTrace !== 'pass') return 'preview-trace';
  for (const attempt of attempts) {
    const cleanup = attempt.cleanup;
    const missing = ['passed','browserDetached','windowStillReady','windowDetached','fixtureRemoved']
      .find(key => cleanup?.[key] !== true) ??
      ['remainingProcesses','remainingControlDirectories'].find(key => cleanup[key] !== 0);
    if (missing) {
      record.round = attempt.index;
      record.field = 'cleanup.' + missing;
      return 'cleanup';
    }
    const problem = pickerProblem(attempt.pickers, fixture === 'ownership' ? 3 : 1);
    if (problem) {
      record.round = attempt.index;
      record.field = problem;
      return 'picker-evidence';
    }
  }
  if (fixture === 'recovery') {
    record.recoveryVerified = report.recoveryVerified === true && recoveryVerified(attempts);
    return record.recoveryVerified && report.passed === false && record.businessPassed === 1 ? null : 'recovery';
  }
  if (report.passed !== true || attempts.some(a=>a.failedPhase || a.passed !== true ||
    a.turn?.terminal !== 'completed' || a.turn.fieldChanges !== 1 || !allTrue(a.turn,'passed','businessComplete',
      'strictToolSelection','allApprovalsTrusted','readBack','answerMatches'))) return 'task';
  return null;
}

function inspect(report, planned, record) {
  if (report.mode === 'workbench') return workbenchOK(report) ? null : 'workbench';
  const problem = inspectRounds(report, planned, record);
  if (problem || report.fixture === 'recovery') return problem;
  const {attempts,fixture} = report;
  if (fixture === 'ownership') return ownershipOK(attempts[0]) ? null : 'ownership';
  // Real batches select a window for each separate attempt. Renumbering a
  // copied attempt must not silently turn it into another sample.
  const picks = attempts.map(a=>a.preview.pickerAt);
  if (!picks.every(n=>Number.isSafeInteger(n) && n>0) || new Set(picks).size !== planned) return 'picker-evidence';
  if (['pixels','fixed','offset'].includes(fixture) &&
      new Set(attempts.map(a=>a.pixelSHA256)).size !== planned) return 'duplicate-image';
  return attempts.every(a=>liveOK(a,fixture,report.provider)) ? null : 'live-evidence';
}

function summarizeEvidence(reports) {
  const results = Object.fromEntries(Object.entries(groups).map(([key,[,planned]])=>[key,{planned,status:'untested'}]));
  results.human = {status:'untested'};
  const records = [], issues = [];
  let baseline;
  for (const report of reports) {
    const record = {input:records.length+1};
    records.push(record);
    const reject = reason => { record.status = reason; issues.push(reason+':'+record.input); };
    if (!packageKey(report?.package)) { reject('unassigned'); continue; }
    record.packageID = createHash('sha256').update(packageKey(report.package)).digest('hex');
    if (report.package.modified) {
      if (report.mode === 'local-scenario' && ['plugins','project'].includes(report.fixture) &&
          report.package.comparison?.backendOnly === true) {
        record.status = 'special-package';
        record.fixture = report.fixture;
        record.reportedPass = report.passed === true;
      } else reject('modified');
      continue;
    }
    const key = report.fixture;
    if (report.mode === 'mount-only') {
      record.status = 'mount-only';
      record.reportedPass = report.passed === true;
      continue;
    }
    if (typeof key !== 'string' || !Object.hasOwn(groups,key) || groups[key][0] !== report.mode) {
      reject('unsupported-mode'); continue;
    }
    baseline ??= report.package;
    record.fixture = key;
    if (!samePackage(baseline,report.package)) { reject('mixed-package'); continue; }
    const result = results[key];
    let reason;
    try { reason = inspect(report,result.planned,record); }
    catch { reason = 'malformed'; }
    record.status = reason ? 'fail' : 'pass';
    if (reason) { record.reason = reason; issues.push(reason+':'+key); }
    if (result.status !== 'untested') {
      issues.push('duplicate:'+key);
      result.status = 'fail';
    } else result.status = record.status;
  }
  // Auxiliary reports may precede the first scored input. They never select
  // a default or contribute to it, but must still belong to the same build.
  if (!baseline) issues.push('no-default-package');
  else for (const record of records) {
    if (!['mount-only','special-package'].includes(record.status)) continue;
    const pkg = reports[record.input-1].package;
    const original = pkg.comparison?.baseline;
    const matches = record.status === 'mount-only' ? samePackage(baseline,pkg) :
      original?.reproduced === true && Array.isArray(original.linked) && original.linked.length === 0 &&
      pkg.backendSHA256 !== baseline.backendSHA256 &&
      samePackage(baseline,{...pkg,modified:false,backendSHA256:original.backendSHA256});
    if (!matches) issues.push('mixed-package:'+record.input);
  }
  return {commit:baseline?.commit, results, records, issues};
}

if (require.main === module) {
  const files = process.argv.slice(2);
  if (!files.length) {
    console.error('usage: node summarize-evidence.cjs REPORT.json [...]');
    process.exitCode = 2;
  } else {
    const summary = summarizeEvidence(files.map(file => {
      try { return JSON.parse(fs.readFileSync(file,'utf8')); } catch { return null; }
    }));
    console.log(JSON.stringify(summary,null,2));
    if (summary.issues.length) process.exitCode = 1;
  }
}

module.exports = {summarizeEvidence, inspectRounds, inspectCrossSession, frameSources};
