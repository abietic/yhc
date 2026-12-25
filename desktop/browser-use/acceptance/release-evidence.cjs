'use strict';

// Times are relative to a single attempt. A mark is written just before
// sampling the rows, so a row may change during a mark or in the same ms.
const stages = ['dropOldText','oldTextDetached','dropBrowser','browserDetached','dropReplacement',
  'replacementDetached','closeB','removedFromList','confirmed','endScenario','beforeCleanup','beforeSweep','afterSweep'];
const mounts = [
  ['textedit1',null,'dropOldText'],
  ['textedit2','oldTextDetached','dropBrowser','closeB'],
  ['browser1','oldTextDetached','dropBrowser'],
  ['browser2','browserDetached','dropReplacement'],
];
const time = n => Number.isSafeInteger(n) && n >= 0;
const fail = field => ({status:'fail',field});

function releaseEvidence(cross, required = false) {
  const versioned = Object.hasOwn(cross,'releaseVersion');
  if (versioned && cross.releaseVersion !== 1) return fail('version');
  if (!Object.hasOwn(cross,'release')) return required || versioned ? fail('missing') : {status:'untested'};
  const r = cross.release;
  if (!r || !Array.isArray(r.directories)) return fail('directories');
  if (Object.hasOwn(r,'timedOut')) return fail('timedOut');
  let previous = 0;
  for (const stage of stages) {
    if (!time(r[stage]) || r[stage] < previous) return fail(stage);
    previous = r[stage];
  }
  // The second wait starts after removal from the list, not at closeB.
  const afterRemovalMs = r.confirmed - r.removedFromList;
  if (afterRemovalMs >= 10000) return fail('confirmed');
  if (r.directories.length > mounts.length) return fail('directories');
  for (const [role,start,first,disconnect=first] of mounts) {
    const rows = r.directories.filter(d => d?.role === role);
    if (rows.length !== 1) return fail(role);
    const [row] = rows;
    for (const key of ['replaced','inspectFailed']) {
      if (Object.hasOwn(row,key)) return fail(role+'.'+key);
    }
    if (!time(row.seen) || row.seen < (start ? r[start] : 0) || row.seen > r[first]) return fail(role+'.seen');
    if (!time(row.processGone) || row.processGone < r[disconnect] || row.processGone > r.afterSweep) return fail(role+'.processGone');
    if (!time(row.absent) || row.absent < row.seen || row.absent > r.confirmed) return fail(role+'.absent');
    // The original TextEdit is awaited separately before the next mount.
    if (role === 'textedit1' && (row.absent - r.oldTextDetached >= 10000 ||
        r.directories.some(d => (d?.role === 'textedit2' || d?.role === 'browser1') && d.seen < row.absent))) {
      return fail(role+'.absent');
    }
    // Each mark samples the directory before invoking the disconnect.
    // The second TextEdit remains attached throughout both browser drops.
    const lastAttached = stages.indexOf(disconnect);
    let gone = false;
    for (let i = stages.indexOf(first); i < stages.length; i++) {
      const key = stages[i], value = row[key];
      if (value === 'absent') {
        if (i <= lastAttached || (!gone && row.absent > r[stages[i+1]])) return fail(role+'.'+key);
        gone = true;
      } else if (value !== 'present' || gone || row.absent < r[key] ||
          i >= stages.indexOf('confirmed') || (role === 'textedit1' && i >= stages.indexOf('dropBrowser'))) {
        return fail(role+'.'+key);
      }
    }
  }
  return {status:'pass',sinceCloseMs:r.confirmed-r.closeB,afterRemovalMs};
}

module.exports = {releaseEvidence};
