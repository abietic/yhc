'use strict';

const assert = require('node:assert/strict');
const {setTimeout: delay} = require('node:timers/promises');

// Installed only in the disposable Electron main process or paired Web page.
// Hold a genuine response. Neither the clock nor the transport deadline changes.
function installCatalogWait(first, second) {
  const {title,mode} = second ?? first;
  const original = globalThis.fetch;
  const timing = {mode};
  let start, signal, release;
  const held = new Promise(resolve => { release = resolve; });
  const elapsed = () => Math.round(performance.now()-start);
  function abort() {
    timing.endMs = elapsed();
    timing.reason = signal.reason?.name;
    release();
  }
  const intercept = async (url, options) => {
    if (typeof url !== 'string' || options?.method !== 'GET' ||
        new URL(url,globalThis.location?.href).pathname !== '/v1/workbench/panels') return original(url,options);
    const sent = performance.now();
    const result = await original(url,options);
    const received = performance.now();
    if (globalThis.fetch !== intercept) return result;
    if (!signal && result.ok && (await result.clone().json()).panels?.some(p=>p.title === title)) {
      start = sent;
      signal = options.signal;
      timing.observedMs = Math.round(received-start);
      if (!signal || signal.aborted) throw new Error('missing live catalog signal');
      signal.addEventListener('abort',abort,{once:true});
      await held;
      signal.throwIfAborted();
    } else if (timing.endMs !== undefined && timing.responseMs === undefined) {
      timing.responseMs = Math.round(received-start);
      timing.recovered = result.ok && (await result.clone().json()).panels?.length === 0;
      if (globalThis.fetch === intercept) globalThis.fetch = original;
    }
    return result;
  };
  globalThis.fetch = intercept;
  return {
    held:() => !!signal,
    pending:() => !!signal && !signal.aborted && timing.endMs === undefined,
    resume() {
      timing.resumeMs = elapsed();
      if (signal?.aborted) throw new Error('old request already ended');
      if (mode === 'release') {
        signal.removeEventListener('abort',abort);
        timing.endMs = elapsed();
        timing.reason = 'release';
        release();
      }
    },
    read:() => ({...timing}),
    restore() {
      signal?.removeEventListener('abort',abort);
      if (globalThis.fetch === intercept) globalThis.fetch = original;
      release();
    },
  };
}

// DOM metrics use the renderer's own clock. The fetch hook may live in
// another process, so never subtract timestamps from different observers.
function observeRecovery(expected) {
  const notice = document.querySelector('#panel-refresh-status');
  const tab = () => document.querySelector('.inspector-tab[data-panel-id]');
  const prompt = document.querySelector('#prompt');
  const data = {staleNotice:!!notice.textContent};
  const start = performance.now();
  const elapsed = () => Math.round(performance.now()-start);
  const notices = new MutationObserver(records => {
    if (notice.textContent || records.some(r=>r.oldValue || [...r.addedNodes].some(n=>n.textContent))) {
      data.staleNotice = true;
    }
  });
  notices.observe(notice,{childList:true,subtree:true,characterData:true,characterDataOldValue:true});
  function hit(node) {
    if (!node || node.disabled || node.closest('[inert]')) return false;
    const r = node.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && node.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2));
  }
  data.activeAtResume = tab()?.getAttribute('aria-selected') === 'true';
  data.tabHitAtResume = hit(tab());
  if (data.activeAtResume && expected) {
    const facts = [...document.querySelectorAll('.contributed-panel-facts dd')].filter(n=>n.getClientRects().length);
    data.panelMatches = facts[0]?.textContent === expected.project && facts[1]?.textContent === expected.session &&
      document.querySelector('.session-row.active')?.dataset.sessionId === expected.session;
  }
  const update = () => {
    if (!tab() && document.querySelector('#activity-tab[aria-selected=true]')) data.uiMs ??= elapsed();
  };
  const observer = new MutationObserver(update);
  observer.observe(document.querySelector('.inspector-tabs'),{childList:true,subtree:true,attributes:true});
  return {
    ready() {
      if (prompt.readOnly || !hit(prompt) || document.hidden || !document.hasFocus()) {
        throw new Error('draft unavailable on return');
      }
      data.readyMs = elapsed();
    },
    edited() { data.editMs = elapsed(); },
    finish() {
      update();
      observer.disconnect();
      notices.disconnect();
      return data;
    },
  };
}

function verifyWait(row) {
  const ms = n => Number.isSafeInteger(n) && n >= 0;
  assert.ok(['release','timeout','edit'].includes(row.mode));
  assert.ok([row.observedMs,row.resumeMs,row.endMs,row.responseMs,row.readyMs,row.uiMs].every(ms));
  assert.ok(row.observedMs <= row.resumeMs && row.resumeMs <= row.endMs && row.endMs <= row.responseMs);
  if (row.mode === 'release') assert.equal(row.reason,'release');
  else {
    assert.equal(row.reason,'AbortError');
    assert.ok(row.endMs >= 14900);
  }
  assert.equal(row.recovered,true);
  assert.equal(row.staleNotice,false);
  assert.equal(typeof row.activeAtResume,'boolean');
  assert.equal(typeof row.tabHitAtResume,'boolean');
  if (row.mode === 'edit') {
    assert.ok(ms(row.editMs) && row.readyMs <= row.editMs && row.editMs <= row.uiMs);
    assert.equal(row.editedWhilePending,true);
  }
}

async function measureCatalog(host,page,title,mode) {
  const gate = await host.evaluateHandle(installCatalogWait,{title,mode});
  let ui, editedWhilePending;
  return {
    async wait() {
      const end = Date.now()+12_000;
      while (!await gate.evaluate(g=>g.held())) {
        if (Date.now() >= end) throw new Error('catalog response was not held');
        await delay(100);
      }
    },
    async resume(expected,focus,panel) {
      ui = await page.evaluateHandle(observeRecovery,panel);
      await gate.evaluate(g=>g.resume());
      await ui.evaluate(u=>u.ready());
      if (mode === 'edit') {
        const input = page.locator('#prompt');
        if (focus === 'tab') await input.focus();
        assert.ok(await input.evaluate(n=>document.activeElement === n));
        assert.deepEqual(await input.evaluate(n=>[n.selectionStart,n.selectionEnd]),[1,3]);
        await page.keyboard.press('z');
        assert.equal(await input.inputValue(),expected);
        await ui.evaluate(u=>u.edited());
        editedWhilePending = await gate.evaluate(g=>g.pending());
        assert.ok(editedWhilePending);
      }
    },
    async finish() {
      const row = {...await gate.evaluate(g=>g.read()),...await ui.evaluate(u=>u.finish())};
      if (mode === 'edit') row.editedWhilePending = editedWhilePending;
      verifyWait(row);
      return row;
    },
    async release() {
      try {
        await gate.evaluate(g=>g.restore());
      } finally {
        await gate.dispose();
        if (ui) {
          try { await ui.evaluate(u=>u.finish()); } finally { await ui.dispose(); }
        }
      }
    },
  };
}

module.exports = {measureCatalog,installCatalogWait,verifyWait};
