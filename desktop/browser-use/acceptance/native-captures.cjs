'use strict';

// Opt-in local probe for cross-session and single-window runs. Match actual descendants, not other
// apps (or other copies of YHC) active in the same time interval.
const {spawn} = require('node:child_process');
const path = require('node:path');
const {createInterface} = require('node:readline');

function captureCounts(owners, events, scope = 'cross-session') {
  const single = scope === 'single-window';
  if (!single && scope !== 'cross-session') return null;
  const kinds = [...owners.values()].sort();
  if (kinds.join(',') !== (single ? 'computer' : 'computer,textedit,textedit')) return null;
  const times = single ? {scope,computer:[],textedit:null} : {computer:[],textedit:[]};
  const ready = new Set();
  for (const {pid,kind,name,ms} of events) {
    if (!owners.has(pid)) continue;
    if (owners.get(pid) !== kind || !Number.isSafeInteger(ms) || ms < 0) return null;
    if (name === 'ready' && !ready.has(pid)) ready.add(pid);
    else if (name === 'capture' && ready.has(pid)) times[kind].push(ms);
    else return null;
  }
  return ready.size === owners.size ? times : null;
}

function observeCaptures(app, scope) {
  const start = Date.now(), owners = new Map(), events = [];
  const bin = path.join(app,'Contents/Resources/bin');
  const child = spawn('/usr/bin/log', ['stream','--style','ndjson','--level','debug','--predicate',
    'subsystem == "com.abietic.yhc.native" AND category IN {"computer","textedit"}'],
    {stdio:['ignore','pipe','ignore']});
  let lost = false, stopping = false;
  const closed = new Promise(resolve => {
    child.once('error', () => { lost = true; });
    child.once('exit', () => { if (!stopping) lost = true; });
    child.once('close', resolve);
  });
  const lines = createInterface({input:child.stdout});
  lines.on('line', line => {
    let row;
    try { row = JSON.parse(line); } catch { return; }
    if (row.eventType === 'lossEvent') lost = true;
    const kind = row.category;
    if (!['computer','textedit'].includes(kind) ||
        row.processImagePath !== path.join(bin, 'yhc-' + kind)) return;
    if (!['ready','capture'].includes(row.eventMessage)) return;
    events.push({pid:row.processID,kind,name:row.eventMessage,ms:Date.parse(row.timestamp)-start});
  });
  return {
    sample(rows) {
      for (const {command,pid} of rows) {
        if (command.startsWith(path.join(bin,'yhc-computer')+' --window ')) owners.set(pid,'computer');
        if (command.startsWith(path.join(bin,'yhc-textedit')+' --document ')) owners.set(pid,'textedit');
      }
    },
    async finish() {
      stopping = true;
      if (!child.kill('SIGTERM')) lost = true;
      const timer = setTimeout(() => { lost = true; child.kill('SIGKILL'); }, 2000);
      try { await closed; } finally { clearTimeout(timer); }
      return lost ? null : captureCounts(owners,events,scope);
    },
  };
}

module.exports = {captureCounts, observeCaptures};
