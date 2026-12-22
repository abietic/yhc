'use strict';

const assert = require('node:assert/strict');
const {runScenario} = require('./run-cross-window.cjs');
const {transfer} = require('./scripted-targets.cjs');

// Local transfer and real controls only. This report never counts as a live or human task.
const draft = Array(10).fill('保留这段中文草稿和选区。').join('\n');

async function exercise(ctx) {
  const {main, app, receipt, phase} = ctx;
  const win = await app.browserWindow(main);
  const prompt = main.locator('#prompt');
  const tools = main.locator('#tools-toggle');
  const state = kind => main.locator('#chat-' + kind + '-state');
  const summary = kind => main.locator('#' + kind + '-capability > summary');
  const disconnect = kind => main.locator('#chat-' + kind + '-disconnect');
  const control = main.locator('#chat-computer-control');
  const rows = receipt.composer = [];
  phase('composer-transfer');
  await transfer(ctx);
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
    await win.evaluate((window, size) => window.setSize(...size, false), [width,height]);
    await main.waitForFunction(([w,h]) => innerWidth === w && innerHeight === h, [width,height]);
    await prompt.focus();
    await checkDraft();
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
    await main.locator('#send').click({trial:true,timeout:5000});
    const row = await main.evaluate(() => {
      const el = id => document.getElementById(id);
      const hit = node => {
        const box = node.getBoundingClientRect();
        return box.width > 0 && box.height > 0 && node.contains(document.elementFromPoint(
          box.left+box.width/2, box.top+box.height/2));
      };
      const composer = el('composer');
      const bar = composer.querySelector('.capability-bar');
      return {
        width:innerWidth,height:innerHeight,composer:composer.offsetHeight,prompt:el('prompt').offsetHeight,
        promptVisible:hit(el('prompt')),sendVisible:hit(el('send')),toolsVisible:hit(el('tools-toggle')),
        focused:document.activeElement === el('prompt'),
        active:['browser','computer'].map(kind => hit(el('chat-'+kind+'-state'))),
        visible:[...bar.querySelectorAll('.capability')].filter(n => n.getClientRects().length).length,
        overflow:Math.max(document.body.scrollWidth-innerWidth,composer.scrollWidth-composer.clientWidth,bar.scrollWidth-bar.clientWidth),
      };
    });
    rows.push(row);
    assert.ok(row.promptVisible && row.toolsVisible && row.sendVisible && row.focused);
    assert.deepEqual(row.active,[true,true]);
    assert.equal(row.visible,2);
    assert.equal(row.overflow,0);
    phase('composer-controls-' + width);
    await tools.press('Enter');
    assert.equal(await main.locator('#browser-capability > summary:focus').count(),1);
    await summary('browser').press('Enter');
    await disconnect('browser').click({trial:true, timeout:5000});
    await summary('browser').press('Enter');
    await summary('computer').press('Enter');
    await disconnect('computer').click({trial:true, timeout:5000});
    await control.click({timeout:5000});
    await main.waitForFunction(() => document.querySelector('#chat-computer-state').textContent === 'You control');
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
  phase('composer-disconnect');
  await summary('browser').click();
  await disconnect('browser').click();
  await main.waitForFunction(() => document.querySelector('#chat-browser-state').dataset.active === 'false');
  assert.equal(await state('computer').getAttribute('data-active'),'true');
  await checkDraft();
  assert.deepEqual(ctx.readField(), {value:ctx.number,changes:1});
  // The existing attempt cleanup verifies the remaining mount and disconnects it.
  receipt.composerBrowserDetached = true;
}

if (require.main === module) {
  runScenario({name:'dual-composer',exercise}).catch(() => { process.exitCode = 1; });
}
