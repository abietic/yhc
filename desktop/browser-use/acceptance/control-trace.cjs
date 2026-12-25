'use strict';
const fs = require('node:fs');
const {processIdentity} = require('./packaged-cleanup.cjs');

// Observe only B's four known mounts. Paths, inode numbers and process IDs
// stay in this closure, never in the persisted receipt. No cleanup here.
function controlTrace(receipt, now = () => Math.round(performance.now())) {
  const start = now();
  const ms = () => now() - start;
  const records = receipt.directories = [];
  const tracked = new Map();
  function track(path, pid, role) {
    if (tracked.has(path)) return;
    const identity = fs.lstatSync(path);
    if (!identity.isDirectory()) throw Error('private directory unavailable');
    const row = {role, seen:ms()};
    tracked.set(path,{identity,pid,started:processIdentity(pid),row});
    records.push(row);
  }
  function state(path) {
    const {identity,row} = tracked.get(path);
    try {
      const current = fs.lstatSync(path,{throwIfNoEntry:false});
      if (!current) {
        row.absent ??= ms();
        return 'absent';
      }
      if (current.dev !== identity.dev || current.ino !== identity.ino || !current.isDirectory()) {
        row.replaced ??= ms();
        return 'replaced';
      }
      return 'present';
    } catch {
      row.inspectFailed ??= ms();
      return 'unknown';
    }
  }
  function sample(stage) {
    for (const [path,{pid,started,row}] of tracked) {
      if (started && row.processGone === undefined) {
        try {
          process.kill(pid,0);
          if (stage) {
            const current = processIdentity(pid);
            if (current && current !== started) row.processGone = ms();
          }
        }
        catch (error) { if (error.code === 'ESRCH') row.processGone = ms(); }
      }
      const status = state(path);
      if (stage) row[stage] = status;
    }
  }
  function released(paths) {
    // Check every directory even when an earlier one is still present.
    return paths.map(state).every(status => status === 'absent');
  }
  function mark(event) { receipt[event] = ms(); sample(event); }
  return {track, sample, released, mark};
}

module.exports = {controlTrace};
