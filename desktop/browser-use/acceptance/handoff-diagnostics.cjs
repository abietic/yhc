'use strict';

// Offline diagnostics only. The selectedFrame, permission and cleanup gates
// stay in verify-auxiliary-evidence.cjs, including for receipts without a trace.
const fs = require('node:fs');
const {isDeepStrictEqual: same} = require('node:util');

function chromeDelta(before, after) {
  const added = after.filter(pid => !before.includes(pid)).length;
  const missing = before.filter(pid => !after.includes(pid)).length;
  return {count:after.length, added, missing};
}

function diagnoseTrace(trace) {
  if (trace == null) return {status:'untested'};
  const missing = new Set(), inconsistent = new Set(), afterClickMs = {};
  const valid = n => Number.isSafeInteger(n) && n >= 0;
  const read = key => {
    if (trace[key] == null) missing.add(key);
    else if (!valid(trace[key])) inconsistent.add(key);
    else return trace[key];
  };
  const click = read('click'), readback = read('readback'), handbackEpoch = read('handbackEpoch');
  function rows(key) {
    if (trace[key] != null && !Array.isArray(trace[key])) inconsistent.add(key);
    return Array.isArray(trace[key]) ? trace[key] : [];
  }
  function record(key, time) {
    if (!valid(time)) inconsistent.add(key);
    else if (valid(click) && time >= click && afterClickMs[key] === undefined) afterClickMs[key] = time - click;
  }
  function purple(rgb, key, size = 3) {
    if (rgb == null) return false;
    if (!Array.isArray(rgb) || rgb.length !== size || !rgb.every(n => valid(n) && n < 256)) {
      inconsistent.add(key);
      return false;
    }
    return rgb[0] > rgb[1] && rgb[2] > rgb[1];
  }
  if (valid(readback)) {
    if (readback < click) inconsistent.add('readback');
    record('readback', readback);
  }
  for (const row of rows('source')) {
    if (row?.purple === true) record('source', row.ms);
  }
  let previewEpoch;
  for (const [i,row] of rows('replies').entries()) {
    if (row?.seq !== i + 1) inconsistent.add('sequence');
    if (row?.sameViewer !== true || row.second !== true) continue;
    if (row.previewEpoch !== 0) {
      inconsistent.add('previewEpoch');
      continue;
    }
    if (row.reply == null) continue;
    if (!valid(row.request) || row.reply < row.request) inconsistent.add('reply');
    if (!purple(row.rgb,'reply')) continue;
    record('reply', row.reply);
    if (row.reply >= click) previewEpoch = row.previewEpoch;
  }
  for (const row of rows('viewer')) {
    if ((row?.event === 'decode' || row?.event === 'load') && purple(row.rgb, row.event)) record(row.event, row.ms);
  }
  for (const row of rows('samples')) {
    if (!purple(row?.color,'sample',4)) continue;
    if (row.ms < readback) inconsistent.add('sample');
    record('sample', row.ms);
  }
  for (const key of ['source','reply','decode','load','sample']) {
    if (afterClickMs[key] === undefined && !inconsistent.has(key)) missing.add(key);
  }
  return {status:inconsistent.size ? 'inconsistent' : missing.size ? 'incomplete' : 'observed',
    handbackEpoch, previewEpoch, afterClickMs, missing:[...missing], inconsistent:[...inconsistent]};
}

// Only the scripted provider emits these four markers in order. A page
// POST can finish on either side of tool output. Never order its clock here.
function diagnoseAction(trace) {
  if (trace == null) return {status:'untested'};
  const valid = n => Number.isSafeInteger(n) && n >= 0;
  let missing, previous = 0;
  for (const field of ['clickRequested','clickOutput','actionComplete','readback']) {
    const value = trace[field];
    if (value === undefined) {
      missing ??= field;
      continue;
    }
    if (!valid(value) || value < previous) return {status:'inconsistent',field};
    previous = value;
  }
  const events = trace.buttonEvents;
  if (events === undefined || (Array.isArray(events) && !events.length)) missing ??= 'buttonEvents';
  else if (!Array.isArray(events) || events.length !== 1 || !valid(events[0]?.ms) ||
           typeof events[0]?.trusted !== 'boolean') return {status:'inconsistent',field:'buttonEvents'};
  return missing ? {status:'untested',field:missing} : {status:'observed'};
}

// The sampled window counters and the held page are independent of the
// colour timeline. Never promote a diagnostic into a business score.
function diagnoseConsistency(report) {
  const h = report?.cases?.handoff;
  const watch = report?.watchOnly;
  const frame = h?.frameTrace;
  const closed = frame?.closedTab;
  const valid = n => Number.isSafeInteger(n) && n >= 0;
  let missing, conflict, pending = 0;
  function check(field,value,ok) {
    if (value === undefined) missing ??= field;
    else if (!ok) conflict ??= field;
  }
  check('watchOnly',watch,typeof watch === 'boolean');
  check('closedTabHandbackRejected',h?.closedTabHandbackRejected,h?.closedTabHandbackRejected === true);
  check('closedTab.state',closed?.state,closed?.state === 'paused');
  check('closedTab.pausedEpoch',closed?.pausedEpoch,valid(closed?.pausedEpoch));
  check('closedTab.epoch',closed?.epoch,valid(closed?.epoch) &&
    (closed?.pausedEpoch === undefined || closed.epoch === closed.pausedEpoch));

  function inspect(windows,key) {
    check(key,windows,Array.isArray(windows) && windows.length === 2);
    if (!Array.isArray(windows) || windows.length !== 2) return;
    for (const [index,row] of windows.entries()) {
      const at = key + '[' + index + '].';
      const expected = watch ? 'watch' : index === 0 ? 'status' : 'resume';
      check(at+'owner',row?.owner,row?.owner === 'A');
      check(at+'kind',row?.kind,row?.kind === 'chrome');
      check(at+'action',row?.action,watch === undefined || row?.action === expected);
      for (const name of ['late','replyAfterClose']) check(at+name,row?.[name],row?.[name] === 0);
      for (const name of ['created','firstRequest','lastRequest','firstReply','closed',
        'requested','replies','rejected','rejectAfterClose']) check(at+name,row?.[name],valid(row?.[name]));
      if (!row) continue;
      if (row.created > row.firstRequest || row.firstRequest > row.lastRequest ||
          row.lastRequest > row.closed || row.firstReply < row.firstRequest ||
          row.firstReply > row.closed) conflict ??= at+'time';
      if (row.rejectAfterClose > row.rejected) conflict ??= at+'rejectAfterClose';
      // Closing the viewer may leave requests whose handlers have not yet settled.
      if (row.replies === 0 || row.requested < row.replies + row.rejected) conflict ??= at+'counts';
      if (key === 'frameTrace.windows' && [row.requested,row.replies,row.rejected].every(valid)) {
        pending += row.requested - row.replies - row.rejected;
      }
    }
  }
  inspect(frame?.windows,'frameTrace.windows');
  if (watch === true) {
    const copy = h?.watchTrace?.windows;
    inspect(copy,'watchTrace.windows');
    if (frame?.windows && copy && !same(frame.windows,copy)) conflict ??= 'watchTrace.windows';
  } else if (watch === false && h?.watchTrace !== undefined) conflict ??= 'watchTrace';
  if (conflict) return {status:'inconsistent',field:conflict};
  if (missing) return {status:'untested',field:missing};
  if (pending) return {status:'pending',pending};
  return {status:'consistent'};
}

if (require.main === module) {
  const inputs = process.argv.slice(2);
  if (!inputs.length) throw new Error('supply handoff receipts');
  const results = inputs.map(file => {
    const r = JSON.parse(fs.readFileSync(file, 'utf8'));
    return {watchOnly:r.watchOnly === true, trace:diagnoseTrace(r.cases?.handoff?.frameTrace),
      action:diagnoseAction(r.cases?.handoff?.frameTrace), consistency:diagnoseConsistency(r)};
  });
  console.log(JSON.stringify(results, null, 2));
}
module.exports = {chromeDelta, diagnoseTrace, diagnoseAction, diagnoseConsistency};
