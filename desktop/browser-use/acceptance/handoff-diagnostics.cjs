'use strict';

// Offline diagnostics only. The selectedFrame, permission and cleanup gates
// stay in verify-auxiliary-evidence.cjs, including for receipts without a trace.
const fs = require('node:fs');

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

if (require.main === module) {
  const inputs = process.argv.slice(2);
  if (!inputs.length) throw new Error('supply handoff receipts');
  const results = inputs.map(file => {
    const r = JSON.parse(fs.readFileSync(file, 'utf8'));
    return {watchOnly:r.watchOnly === true, trace:diagnoseTrace(r.cases?.handoff?.frameTrace)};
  });
  console.log(JSON.stringify(results, null, 2));
}
module.exports = {chromeDelta, diagnoseTrace};
