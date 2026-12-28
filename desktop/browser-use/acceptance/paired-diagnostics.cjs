'use strict';

const assert = require('node:assert/strict');

// Record only test-defined stage names and relative times. Browser errors may
// contain a pairing URL, session ID or the draft, even on an assertion failure.
function failed(record,step) {
  record.failure ??= {step,ms:Math.round(performance.now()-record.start)};
}

// Nested scopes share a first failure but attempt all their own finalizers.
// null means the resource was never observed. It is not a successful check.
async function withCleanup(record,run,finalizers) {
  let result, first, rejected = false;
  try {
    result = await run();
  } catch (error) {
    first = error;
    rejected = true;
    failed(record,record.step);
  } finally {
    for (const [name,finish] of Object.entries(finalizers)) {
      record.cleanup[name] = null;
      try {
        if (await finish() !== null) record.cleanup[name] = true;
      } catch (error) {
        record.cleanup[name] = false;
        failed(record,name);
        if (!rejected) first = error;
        rejected = true;
      }
    }
  }
  if (rejected) throw first;
  return result;
}

// Runs on a handle to this test's BrowserWindow, never other windows.
function observeNative(win) {
  const start = performance.now();
  const events = [];
  const read = () => ({ms:Math.round(performance.now()-start),visible:win.isVisible(),focused:win.isFocused()});
  const listeners = ['show','hide','focus','blur'].map(name => {
    const listener = () => {
      if (events.length < 64) events.push({name,...read()});
    };
    win.on(name,listener);
    return [name,listener];
  });
  events.push({name:'initial',...read()});
  return {
    read,
    finish() {
      for (const [name,listener] of listeners) win.removeListener(name,listener);
      return events;
    },
  };
}

function pageFocus() {
  const node = document.activeElement;
  const control = node?.id === 'prompt' ? 'draft' : node?.id === 'activity-tab' ? 'activity' :
    node?.matches('.inspector-tab[data-panel-id]') ? 'tab' : 'other';
  return {hidden:document.hidden,focused:document.hasFocus(),control};
}

async function observeGroup(diagnostics,group,page,win,run) {
  const record = {...group,start:performance.now(),step:'observe',cleanup:{}};
  diagnostics.groups.push(record);
  let monitor;
  async function check(label,nativeFirst = false) {
    const snapshot = record[label] = {};
    async function dom() {
      record.step = 'dom-'+label;
      snapshot.page = await page.evaluate(pageFocus);
      assert.ok(snapshot.page.focused);
    }
    if (!nativeFirst) await dom();
    if (monitor) {
      record.step = 'native-'+label;
      snapshot.native = await monitor.evaluate(api=>api.read());
      assert.ok(snapshot.native.focused);
    }
    if (nativeFirst) await dom();
  }
  try {
    return await withCleanup(record,async () => {
      if (win) monitor = await win.evaluateHandle(observeNative);
      record.step = 'prepare';
      return run(record,check);
    },{
      focusObserver:async () => {
        if (!monitor) return null;
        try { record.nativeEvents = await monitor.evaluate(api=>api.finish()); }
        finally { await monitor.dispose(); }
      },
    });
  } finally {
    record.elapsedMs = Math.round(performance.now()-record.start);
    delete record.start;
    delete record.step;
  }
}

module.exports = {withCleanup,observeGroup,observeNative};
