'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {holdCatalog} = require('./panel-refresh.cjs');
const {measureCatalog} = require('./paired-wait.cjs');

// Playwright forces visibility on its own CDP session. A second session
// cannot undo it. This opt-in test depends on the pinned in-process driver.
// Fail closed if the driver changes. Never synthesize a visibility event.
async function useNativeVisibility(page) {
  const impl = page._connection?.toImpl?.(page);
  const client = impl?.delegate?._mainFrameSession?._client;
  assert.ok(client,'native visibility unavailable');
  await client.send('Emulation.setFocusEmulationEnabled',{enabled:false});
}

async function observe(page, title) {
  return page.evaluateHandle(title => {
    const events = [];
    const onChange = event => { if (event.isTrusted) events.push(document.visibilityState); };
    document.addEventListener('visibilitychange',onChange);
    let rendered = false;
    const observer = new MutationObserver(changes => {
      for (const change of changes) {
        if ([...change.addedNodes].some(n => n.textContent.includes(title))) rendered = true;
      }
    });
    observer.observe(document.querySelector('.inspector-tabs'), {subtree:true,childList:true});
    return () => {
      observer.disconnect();
      document.removeEventListener('visibilitychange',onChange);
      return {events,rendered};
    };
  },title);
}

// Always restore visibility and the real manifest before releasing the
// response. A failed observation must also disconnect its DOM listeners.
async function observeTransition({tracker,gate,hide,show,restore,measure,settled}) {
  let trace;
  try {
    try {
      try { await hide(); }
      finally {
        try { await show(); }
        finally { restore(); }
      }
      if (measure) await measure();
    } finally {
      await gate.release();
    }
    if (settled) await settled();
  } finally {
    try { trace = await tracker.evaluate(finish => finish()); }
    finally { await tracker.dispose(); }
  }
  return trace;
}

async function transitions({pages,desktop,ids,command,file,good,verifyListener,tab,facts,projects,select,draft,mode}) {
  const results = [];
  const pane = page => page.locator('.inspector-tab[data-panel-id]');
  const disabled = async page => {
    await pane(page).waitFor({state:'detached'});
    await page.locator('#activity-tab[aria-selected=true]').waitFor();
  };
  for (const page of pages) await useNativeVisibility(page);
  const win = await desktop.browserWindow(pages[0]);
  for (const [i,page] of pages.entries()) await page.locator('#prompt').fill(draft(i,i));
  for (const i of [1,0]) {
    const page = pages[i], peer = pages[1-i];
    const surface = i ? 'Web' : 'Desktop';
    for (const focus of ['draft','tab']) {
      const j = focus==='draft' ? 1-i : i;
      for (const p of pages) await tab(p).click();
      if (!i) await win.evaluate(w => w.show());
      await page.bringToFront();
      await page.waitForFunction(() => !document.hidden && document.hasFocus());
      const otherDraft = await peer.locator('#prompt').inputValue();
      assert.equal(otherDraft,draft(1-i,1-i));
      const title = 'Delayed ' + surface + ' ' + focus;
      const marker = JSON.parse(good);
      marker.workbenchPanels[0].title = title;
      const tracker = await observe(page,title);
      const host = i ? page : desktop;
      const gate = mode ? await measureCatalog(host,page,title,mode) : await holdCatalog(host,title);
      const editing = mode === 'edit';
      const original = draft(i,j);
      const expected = editing ? original.slice(0,1)+'z'+original.slice(3) : original;
      let cover, timing;
      const trace = await observeTransition({
        tracker,gate,
        async hide() {
          fs.writeFileSync(file,JSON.stringify(marker));
          await gate.wait();
          assert.equal(await page.evaluate(() => document.hidden),false);
          assert.equal(await page.locator('.session-row.active').getAttribute('data-session-id'),ids[1-j]);
          await select(page,i,j);
          await facts(page,projects[j],ids[j]);
          const input = page.locator('#prompt');
          await input.fill(draft(i,j));
          await input.evaluate(n => n.setSelectionRange(1,3));
          if (focus==='tab') await tab(page).focus();
          assert.equal(await page.evaluate(() => document.activeElement.id),
            focus==='tab' ? await tab(page).getAttribute('id') : 'prompt');
          // A background Electron window can expose a DOM selection without
          // owning native focus. Never count that as a keyboard return.
          assert.ok(await page.evaluate(() => document.hasFocus()));
          if (!i) assert.ok(await win.evaluate(w => w.isFocused()));
          if (i) {
            cover = await page.context().newPage();
            await cover.bringToFront();
          } else await win.evaluate(w => w.hide());
          await page.waitForFunction(() => document.hidden,undefined,{polling:80,timeout:4500});
          command('disable','session-facts');
          await disabled(peer);
          assert.equal(await page.evaluate(() => document.hidden),true);
        },
        async show() {
          if (cover) await cover.close();
          if (!i) await win.evaluate(w => w.show());
          await page.bringToFront();
          await page.waitForFunction(() => !document.hidden && document.hasFocus());
        },
        restore:() => fs.writeFileSync(file,good),
        measure:mode && (async () => {
          await gate.resume(expected,focus);
          await disabled(page);
          timing = await gate.finish();
        }),
        settled:!mode && (() => disabled(page)),
      });
      assert.deepEqual(trace,{events:['hidden','visible'],rendered:false});
      if (!i) assert.ok(await win.evaluate(w => w.isFocused()));
      assert.ok(await page.evaluate(() => document.hasFocus()));
      const focusID = await page.evaluate(() => document.activeElement.id);
      assert.equal(focusID,!editing && focus==='tab' ? 'activity-tab' : 'prompt');
      const input = page.locator('#prompt');
      assert.equal(await input.inputValue(),expected);
      if (mode || focus==='draft') {
        assert.deepEqual(await input.evaluate(n => [n.selectionStart,n.selectionEnd]),editing ? [2,2] : [1,3]);
      }
      if (mode) assert.equal(await page.locator('.session-row.active').getAttribute('data-session-id'),ids[j]);
      command('enable','session-facts');
      await tab(page).click();
      await facts(page,projects[j],ids[j]);
      await tab(peer).waitFor();
      assert.equal(await peer.locator('#prompt').inputValue(),otherDraft);
      assert.equal(await input.inputValue(),expected);
      if (editing) await input.fill(original);
      verifyListener((mode ? mode+'-' : '')+surface+'-'+focus);
      results.push({surface,project:projects[j],focus,focusID,focused:true,held:true,peerDisabled:true,...trace,draftPreserved:true,sessionMatches:true,...(timing ? {timing} : {})});
    }
  }
  return results;
}
module.exports = {transitions,observeTransition};
