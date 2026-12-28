'use strict';

const assert = require('node:assert/strict');
const {runScenario} = require('./run-cross-window.cjs');
const {transfer} = require('./scripted-targets.cjs');

// Local transfer and real controls only. This report never counts as a live or human task.
const draft = Array(10).fill('保留这段中文草稿和选区。').join('\n');

// Check before Playwright can scroll a clipped target into view. A clickable
// centre alone misses a truncated Send button or a hidden Disconnect action.
function measureLayout(kind) {
  const byID = id => document.getElementById(id);
  const box = id => byID(id).getBoundingClientRect();
  // Limit diagnostics to known controls and numeric geometry. Never copy text.
  const panels = ['browser-capability','computer-capability','goal-capability'];
  const targets = ['prompt','send','tools-toggle',...(kind ? ['chat-'+kind+'-disconnect'] : [])];
  const identify = node => targets.find(id => byID(id)?.contains(node)) || 'other';
  const bounds = {};
  const visible = id => {
    const b = box(id);
    const hit = [b.top + 6, b.bottom - 6].map(y => document.elementFromPoint(b.left + b.width / 2, y));
    bounds[id] = {left:b.left,top:b.top,right:b.right,bottom:b.bottom,hits:hit.map(identify)};
    return b.width > 0 && b.height > 0 && b.left >= 0 && b.right <= innerWidth &&
      b.top >= 0 && b.bottom <= innerHeight &&
      hit.every(node => byID(id).contains(node));
  };
  const bar = byID('capability-bar');
  return {
    gap:innerHeight - box('composer').bottom,
    scroll:bar.scrollHeight - bar.clientHeight,
    width:innerWidth, height:innerHeight, focus:identify(document.activeElement),
    selection:[byID('prompt').selectionStart,byID('prompt').selectionEnd],
    clipped:targets.filter(id => !visible(id)), bounds,
    open:[...bar.querySelectorAll('details[open]')].map(node => panels.includes(node.id) ? node.id : 'other'),
    singleRow:box('chat-browser-state').top === box('chat-computer-state').top,
  };
}

function checkGeometry(layout,panel) {
  assert.ok(layout.gap >= 8);
  assert.equal(layout.scroll,0);
  assert.deepEqual(layout.clipped,[]);
  assert.deepEqual(layout.open,panel ? [panel+'-capability'] : []);
  assert.equal(layout.singleRow,true);
  return layout.gap;
}

async function checkLayout(main, panel) {
  return checkGeometry(await main.evaluate(measureLayout,panel),panel);
}

// Keep the first failed operation even when no size row could be appended.
// A failed layout check must retain its original observation, not a later frame.
async function inspectSize({main,prompt,receipt,resize,checkDraft},width,height) {
  const start = performance.now();
  let step = 'resize', sample;
  try {
    await resize(width,height);
    step = 'focus';
    await prompt.focus();
    step = 'draft';
    await checkDraft();
    step = 'composition';
    // Synthetic composition checks the submit shortcut, not physical IME placement.
    const submitted = await prompt.evaluate(node => {
      let attempted = false;
      const guard = e => { e.preventDefault(); e.stopImmediatePropagation(); attempted = true; };
      node.form.addEventListener('submit',guard,true);
      try {
        node.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',metaKey:true,isComposing:true,bubbles:true,cancelable:true}));
        return attempted;
      } finally { node.form.removeEventListener('submit',guard,true); }
    });
    assert.equal(submitted,false);
    step = 'layout';
    sample = await main.evaluate(measureLayout);
    const draftGap = checkGeometry(sample);
    step = 'send';
    await main.locator('#send').click({trial:true,timeout:5000});
    step = 'geometry';
    const row = await main.evaluate(() => {
      const el = id => document.getElementById(id);
      const hit = node => {
        const box = node.getBoundingClientRect();
        return box.width > 0 && box.height > 0 && node.contains(document.elementFromPoint(
          box.left+box.width/2, box.top+box.height/2));
      };
      const composer = el('composer');
      const bar = el('capability-bar');
      const draft = composer.getBoundingClientRect();
      const pane = el('timeline').getBoundingClientRect();
      return {
        width:innerWidth,height:innerHeight,composer:composer.offsetHeight,prompt:el('prompt').offsetHeight,
        promptVisible:hit(el('prompt')),sendVisible:hit(el('send')),toolsVisible:hit(el('tools-toggle')),
        focused:document.activeElement === el('prompt'),
        insets:[draft.left-pane.left,pane.right-draft.right],
        collapsedVisible:[...bar.querySelectorAll('.capability-state')].filter(n => n.getClientRects().length).length,
        overflow:Math.max(document.body.scrollWidth-innerWidth,composer.scrollWidth-composer.clientWidth,bar.scrollWidth-bar.clientWidth),
      };
    });
    row.draftGap = draftGap;
    receipt.composer.push(row);
    assert.ok(row.promptVisible && row.toolsVisible && row.sendVisible && row.focused);
    assert.equal(row.collapsedVisible,0);
    assert.ok(row.insets.every(px => px >= 0 && px <= 16));
    assert.equal(row.overflow,0);
    return row;
  } catch (error) {
    const failure = {step,width,height,elapsedMs:Math.round(performance.now()-start)};
    receipt.resizeFailure = failure;
    if (step === 'layout') {
      if (sample) failure.sample = sample;
    } else {
      try { failure.after = await main.evaluate(measureLayout); } catch { /* page may have closed */ }
    }
    throw error;
  }
}

async function exercise(ctx) {
  const {main, app, receipt, phase} = ctx;
  const win = await app.browserWindow(main);
  const prompt = main.locator('#prompt');
  const tools = main.locator('#tools-toggle');
  const state = kind => main.locator('#chat-' + kind + '-state');
  const summary = kind => main.locator('#' + kind + '-capability > summary');
  const disconnect = kind => main.locator('#chat-' + kind + '-disconnect');
  const control = main.locator('#chat-computer-control');
  receipt.layoutVersion = 1;
  receipt.composer = [];
  phase('composer-transfer');
  async function resize(width,height) {
    await win.evaluate((window, size) => window.setSize(...size, false), [width,height]);
    await main.waitForFunction(([w,h]) => innerWidth === w && innerHeight === h, [width,height]);
  }
  await resize(700,560);
  assert.equal(await main.locator('.capability[open]').count(),1);
  const approvals = await main.evaluateHandle(() => {
    const panel = document.querySelector('#interaction-panel');
    const rows = [];
    function measure(event) {
      if (!event.isTrusted || !event.target.closest('#interaction-actions button')) return;
      const rect = selector => document.querySelector(selector).getBoundingClientRect();
      rows.push({
        gap:innerHeight - rect('#composer').bottom,
        separated:rect('#interaction-panel').bottom < rect('#composer').top,
        readable:rect('#interaction-body').height > 0 && rect('#interaction-panel').top >= rect('.topbar').bottom,
        actions:[...panel.querySelectorAll('#interaction-actions button')].every(button => {
          const b = button.getBoundingClientRect();
          return button.contains(document.elementFromPoint(b.left+b.width/2, b.top+b.height/2));
        }),
      });
    }
    panel.addEventListener('click',measure,true);
    return () => {
      panel.removeEventListener('click',measure,true);
      return rows;
    };
  });
  await transfer(ctx);
  receipt.approvalLayout = await approvals.evaluate(read => read());
  await approvals.dispose();
  assert.equal(receipt.approvalLayout.length,4);
  for (const a of receipt.approvalLayout) assert.ok(a.gap >= 8 && a.separated && a.readable && a.actions);
  await main.locator('#prompt:enabled').waitFor();
  for (const kind of ['browser','computer']) {
    await main.locator('#chat-' + kind + '-state[data-active=true]').waitFor({state:'attached'});
  }
  await summary('computer').press('Escape');
  await prompt.fill(draft);
  await main.locator('#send:enabled').waitFor();
  await prompt.evaluate(node => node.setSelectionRange(2, 6));
  async function checkDraft() {
    assert.ok(await prompt.evaluate((node, value) => node.value === value &&
      node.selectionStart === 2 && node.selectionEnd === 6, draft), 'selection');
  }
  for (const [width,height] of [[1220,810],[700,560]]) {
    phase('composer-size-' + width);
    const row = await inspectSize({main,prompt,receipt,resize,checkDraft},width,height);
    phase('composer-controls-' + width);
    await tools.press('Enter');
    assert.equal(await main.locator('#browser-capability > summary:focus').count(),1);
    // Observe both connected targets where they are displayed, before opening either detail.
    Object.assign(row,await main.locator('#capability-bar').evaluate(bar => {
      const hit = node => {
        const b = node.getBoundingClientRect();
        return b.width > 0 && b.height > 0 && node.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2));
      };
      return {
        active:['browser','computer'].map(kind => hit(bar.querySelector('#chat-'+kind+'-state'))),
        visible:[...bar.querySelectorAll('.capability-state[data-active=true]')].filter(hit).length,
        summaries:[...bar.querySelectorAll('.capability > summary')].filter(hit).length,
        toolsOverflow:bar.scrollWidth-bar.clientWidth,
      };
    }));
    assert.deepEqual(row.active,[true,true]);
    assert.equal(row.visible,2);
    assert.equal(row.summaries,4);
    assert.equal(row.toolsOverflow,0);
    await summary('browser').press('Enter');
    row.browserGap = await checkLayout(main,'browser');
    await disconnect('browser').click({trial:true, timeout:5000});
    await summary('browser').press('Enter');
    await summary('computer').press('Enter');
    row.computerGap = await checkLayout(main,'computer');
    await disconnect('computer').click({trial:true, timeout:5000});
    await control.click({timeout:5000});
    await main.waitForFunction(() => document.querySelector('#chat-computer-state').textContent === 'You control');
    row.pausedGap = await checkLayout(main,'computer');
    assert.equal(await state('browser').getAttribute('data-active'),'true');
    await control.click({timeout:5000});
    await main.waitForFunction(() => document.querySelector('#chat-computer-state').textContent === 'Ready');
    await control.press('Escape');
    assert.equal(await main.locator('#tools-toggle:focus').count(),1);
    await checkDraft();
    await prompt.focus();
    await checkDraft();
    Object.assign(row, {keyboard:true, noComposingSubmit:true, pauseResume:true, selection:true});
  }
  phase('composer-sidebar');
  await resize(890,620);
  await tools.click();
  await summary('browser').click();
  receipt.sidebarGap = await checkLayout(main,'browser');
  await summary('computer').click();
  receipt.sidebarComputerGap = await checkLayout(main,'computer');
  await summary('computer').press('Escape');
  await checkDraft();
  phase('composer-disconnect');
  await tools.click();
  await summary('browser').click();
  await disconnect('browser').click();
  await main.waitForFunction(() => document.querySelector('#chat-browser-state').dataset.active === 'false');
  assert.equal(await state('computer').getAttribute('data-active'),'true');
  await checkDraft();
  assert.deepEqual(ctx.readField(), {value:ctx.number,changes:1});
  // The existing attempt cleanup verifies the remaining mount and disconnects it.
  receipt.composerBrowserDetached = true;
}

module.exports = { inspectSize };

if (require.main === module) {
  runScenario({name:'dual-composer',exercise}).catch(() => { process.exitCode = 1; });
}
