'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {holdCatalog} = require('./panel-refresh.cjs');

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

async function transitions({pages,desktop,ids,command,file,good,verifyListener,tab,facts,projects,select,draft}) {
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
      const gate = await holdCatalog(i ? page : desktop,title);
      let cover;
      try {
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
      } finally {
        try {
          if (cover) await cover.close();
          if (!i) await win.evaluate(w => w.show());
          await page.bringToFront();
          await page.waitForFunction(() => !document.hidden && document.hasFocus());
        } finally {
          fs.writeFileSync(file,good);
          await gate.release();
        }
      }
      await disabled(page);
      const trace = await tracker.evaluate(finish => finish());
      await tracker.dispose();
      assert.deepEqual(trace,{events:['hidden','visible'],rendered:false});
      if (!i) assert.ok(await win.evaluate(w => w.isFocused()));
      assert.ok(await page.evaluate(() => document.hasFocus()));
      const focusID = await page.evaluate(() => document.activeElement.id);
      assert.equal(focusID,focus==='tab' ? 'activity-tab' : 'prompt');
      assert.equal(await page.locator('#prompt').inputValue(),draft(i,j));
      if (focus==='draft') assert.deepEqual(await page.locator('#prompt').evaluate(n => [n.selectionStart,n.selectionEnd]),[1,3]);
      command('enable','session-facts');
      await tab(page).click();
      await facts(page,projects[j],ids[j]);
      await tab(peer).waitFor();
      assert.equal(await peer.locator('#prompt').inputValue(),otherDraft);
      assert.equal(await page.locator('#prompt').inputValue(),draft(i,j));
      verifyListener(surface+'-'+focus);
      results.push({surface,project:projects[j],focus,focusID,focused:true,held:true,peerDisabled:true,...trace,draftPreserved:true,sessionMatches:true});
    }
  }
  return results;
}
module.exports = {transitions};
