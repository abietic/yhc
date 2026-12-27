'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const { setTimeout: delay } = require('node:timers/promises');
const { checkWorkbenchBounds } = require('../../scripts/workbench_bounds.cjs');

// Interrupt only this host's catalog reads. Keep the polling timer, IPC and recovery fetch.
async function checkTransport(host, checkState) {
  const faults = await host.evaluateHandle(() => {
    const original = globalThis.fetch;
    let failed = 0;
    const intercept = async (url, options) => {
      if (typeof url === 'string' && new URL(url, 'http://localhost').pathname === '/v1/workbench/panels' &&
          options?.method === 'GET') {
        if (++failed === 2) globalThis.fetch = original;
        throw new Error('simulated panel connection failure');
      }
      return original(url, options);
    };
    globalThis.fetch = intercept;
    return {count:() => failed, restore:() => { if (globalThis.fetch === intercept) globalThis.fetch = original; }};
  });
  try {
    await checkState(true);
    await checkState(false);
    const failures = await faults.evaluate(handle => handle.count());
    assert.equal(failures, 2);
    return {failures, noticeVisible:true, recovered:true, draftFocusSelection:true};
  } finally {
    await faults.evaluate(handle => handle.restore());
    await faults.dispose();
  }
}

// Hold the next real catalog response across one session change. Restore the
// original fetch on both success and failure. Never substitute panel content.
async function holdCatalog(host, expectedTitle) {
  const gate = await host.evaluateHandle((first, second) => {
    // Electron passes its module first. A browser page passes just the argument.
    const expected = typeof first === 'string' ? first : second;
    const original = globalThis.fetch;
    let release, held = false;
    const pause = new Promise(resolve => { release = resolve; });
    const intercept = async (url, options) => {
      if (typeof url !== 'string' || options?.method !== 'GET' ||
          new URL(url,'http://localhost').pathname !== '/v1/workbench/panels') return original(url, options);
      if (!expected) globalThis.fetch = original;
      const result = await original(url, options);
      if (expected) {
        const catalog = await result.clone().json();
        if (globalThis.fetch !== intercept || !catalog.panels?.some(panel => panel.title === expected)) return result;
        globalThis.fetch = original;
      }
      held = result.ok;
      await pause;
      return result;
    };
    globalThis.fetch = intercept;
    return {held:() => held, restore() {
      if (globalThis.fetch === intercept) globalThis.fetch = original;
      release();
    }};
  }, expectedTitle);
  return {
    async wait() {
      const end = Date.now()+12_000;
      while (!await gate.evaluate(g => g.held())) {
        if (Date.now() >= end) throw new Error('catalog response was not held');
        await delay(100);
      }
    },
    async release() {
      await gate.evaluate(g => g.restore());
      await gate.dispose();
    },
  };
}

// Observe the UI's own refreshes on Web. Never give it access to the desktop bridge.
async function panelRefresh({desktop, page, root, workspace, environment, cli, sessionID, otherID, latestWeb, viewport}) {
  assert.equal(environment.HOME, path.join(root,'home'));
  const plugin = path.join(root,'session-facts');
  fs.cpSync(path.resolve(__dirname,'../../../examples/plugins/session-facts'),plugin,{recursive:true});
  const command = (...args) => execFileSync(cli,['plugins',...args,'--output-format','json'],
    {cwd:workspace, env:environment, stdio:'ignore', timeout:20_000});
  const read = latestWeb || (() => page.evaluate(() => window.yhcDesktop.api('listWorkbenchPanels')));
  const steps = [];
  const prompt = page.locator('#prompt');
  const tab = page.getByRole('tab',{name:'Session facts',exact:true});
  const firstDraft = '保留面板测试草稿';
  let draft = firstDraft;
  async function focusDraft() {
    await prompt.fill(draft);
    await prompt.evaluate(node => { node.focus(); node.setSelectionRange(2,4); });
  }
  const currentSession = () => page.locator('.session-row.active').getAttribute('data-session-id');
  let selected = await currentSession();
  assert.ok(selected && selected === sessionID);
  const view = page.locator('[id^="contributed-panel-"][role=tabpanel]:visible');
  async function facts() {
    assert.equal(await tab.getAttribute('aria-selected'),'true');
    await view.waitFor({timeout:5000});
    const values = await view.locator('dd').allTextContents();
    assert.deepEqual(values.slice(0,2),[selected === sessionID ? path.basename(workspace) : 'other-project', selected]);
    assert.equal(await currentSession(),selected);
  }
  let nativePanels;
  async function expectState(step, count, stale = false) {
    const end = Date.now() + 16_000;
    for (;;) {
      const state = await read();
      if (state?.live_updates === true && (state.panels || []).length === count && !!state.stale === stale) {
        if (!steps.length) nativePanels = state.native_panels;
        assert.deepEqual(state.native_panels, nativePanels);
        break;
      }
      if (Date.now() >= end) throw new Error('panel refresh timed out at ' + step);
      await delay(150);
    }
    const noticeVisible = await checkState(step,count,stale);
    steps.push({step,count,stale,noticeVisible});
  }
  async function checkState(step, count, stale) {
    // Wait for the renderer, not just the API response or one polling interval.
    const notice = page.locator('#panel-refresh-status[role=status]');
    await page.waitForFunction(expected =>
      document.getElementById('panel-refresh-status')?.textContent === expected,
      stale ? '面板刷新失败，正在显示上次结果。' : '', {timeout:16_000});
    if (stale) await notice.waitFor({state:'visible',timeout:3000});
    const noticeVisible = await notice.isVisible();
    assert.equal(noticeVisible,stale);
    await tab.waitFor({state:count ? 'visible' : 'detached', timeout:16_000});
    assert.equal(await currentSession(), selected);
    assert.ok(await prompt.evaluate((n,value) => document.activeElement === n && n.value === value &&
      n.selectionStart === 2 && n.selectionEnd === 4, draft), 'draft/focus/selection changed at ' + step);
    if (latestWeb) {
      assert.ok(await page.evaluate(() => !window.yhcDesktop && ['browser','computer'].every(kind =>
        document.getElementById('chat-'+kind).hidden &&
        document.getElementById('chat-'+kind+'-state').dataset.active !== 'true')));
    }
    if (count && step !== 'installed') await facts();
    if (step === 'disabled') {
      await page.locator('#activity-tab[aria-selected=true]').waitFor({timeout:3000});
    }
    return noticeVisible;
  }
  await focusDraft();
  await expectState('initial',0);
  command('install',plugin);
  await expectState('installed',1);
  if (!latestWeb) {
    const list = page.locator('.inspector-tabs');
    await list.hover();
    await page.mouse.wheel(460,0);
    await page.waitForFunction(() => {
      const n = document.querySelector('.inspector-tabs');
      return Math.abs(n.scrollWidth - n.clientWidth - n.scrollLeft) <= 1;
    });
    assert.ok(await tab.evaluate(el => {
      const box = el.getBoundingClientRect();
      return document.elementFromPoint(box.left + box.width/2, box.top + box.height/2) === el;
    }), 'contributed tab center covered');
  }
  await tab.click({timeout:3000});
  await facts();
  await focusDraft();
  const bounds = desktop ? await checkWorkbenchBounds(desktop, page, viewport) : undefined;
  const transport = await checkTransport(desktop ?? page, stale => checkState('transport',1,stale));
  const file = path.join(plugin,'plugin.json');
  const good = fs.readFileSync(file);
  const gate = await holdCatalog(desktop ?? page);
  try {
    fs.writeFileSync(file,'{');
    await gate.wait();
    await facts();
    if (latestWeb) {
      await page.locator('[data-session-id="'+otherID+'"] .session-select').click();
    } else {
      const other = path.join(root,'other-project');
      fs.mkdirSync(other);
      await desktop.evaluate(({dialog}, dir) => {
        dialog.showOpenDialog = async () => ({canceled:false,filePaths:[dir]});
      }, other);
      await page.locator('#new-session').click();
      await page.waitForFunction(id => {
        const current = document.querySelector('.session-row.active');
        return current && current.dataset.sessionId !== id;
      }, sessionID);
      otherID = await currentSession();
    }
    assert.ok(otherID && otherID !== sessionID);
    selected = otherID;
    await facts();
    assert.equal(await prompt.inputValue(),'');
    draft = '第二项目面板草稿';
    await focusDraft();
  } finally {
    await gate.release();
  }
  await expectState('damaged',1,true);
  fs.writeFileSync(file,good);
  await expectState('repaired',1);
  await page.locator('[data-session-id="'+sessionID+'"] .session-select').click();
  selected = sessionID;
  await facts();
  assert.equal(await prompt.inputValue(),firstDraft);
  draft = firstDraft;
  await focusDraft();
  command('disable','session-facts');
  await expectState('disabled',0);
  // The first removal kept focus in the draft. Exercise removal while the
  // selected plugin tab itself owns keyboard focus as a separate control.
  command('enable','session-facts');
  await tab.waitFor({state:'visible',timeout:16_000});
  await tab.click();
  await facts();
  await tab.focus();
  command('disable','session-facts');
  await tab.waitFor({state:'detached',timeout:16_000});
  await page.locator('#activity-tab[aria-selected=true]:focus').waitFor({timeout:3000});
  assert.equal(await prompt.inputValue(),firstDraft);
  const switching = {projects:2, sessions:2, lateCatalog:true, activeFacts:true, draftsIsolated:true, fallbackFocused:true};
  return {steps, transport, switching, bounds, sessionVerified:true, draftFocusSelection:true, nativePanelsPreserved:true};
}

async function desktopPanels(ctx) {
  const {page, sessionID} = ctx;
  const count = () => page.evaluate(async id => {
    let cursor = '', total = 0;
    for (let i = 0; i < 5; i++) {
      const result = await window.yhcDesktop.api('transcriptPage',{sessionID:id,cursor,limit:128});
      total += result.messages.length;
      if (!result.next_cursor) return total;
      cursor = result.next_cursor;
    }
    throw new Error('history pagination did not finish');
  }, sessionID);
  assert.equal(await count(),208);
  const panel = await panelRefresh(ctx);
  const finalMessages = await count();
  assert.equal(finalMessages,208);
  return {panel,finalMessages};
}

module.exports = {panelRefresh,desktopPanels,holdCatalog};
