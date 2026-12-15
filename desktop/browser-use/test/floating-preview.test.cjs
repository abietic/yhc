'use strict';

const assert = require('node:assert/strict');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { test } = require('node:test');
const { chromium } = require('playwright-core');

for (const [button, action] of [['control', 'resume'], ['hide', 'hide']]) {
  test('operator can finish typing before ' + action, async t => {
    const browser = await chromium.launch({ headless:true, executablePath:process.env.BROWSER_USE_CHROMIUM_EXECUTABLE });
    t.after(() => browser.close());
    const page = await browser.newPage();
    await page.addInitScript(() => {
      const jpeg = document.createElement('canvas').toDataURL('image/jpeg').split(',')[1];
      const calls = [];
      let acknowledge;
      window.fixture = { calls, next: () => { acknowledge(); acknowledge = null; }, waiting: () => Boolean(acknowledge) };
      window.yhcPreview = {
        frame: async () => ({ state:'paused', session:'fixture', epoch:1, document:1,
          origin:'http://127.0.0.1:4173', page:'/', width:300, height:150, jpeg, marker:null }),
        input: async (_binding, input) => {
          calls.push(input.kind === 'click' ? 'click' : input.text ?? input.key);
          await new Promise(resolve => { acknowledge = resolve; });
        },
        control: async action => { calls.push(action); },
        hide: async () => { calls.push('hide'); },
      };
    });
    await page.goto(pathToFileURL(path.join(__dirname,'../../floating-preview/index.html')).href);
    await page.locator('#frame.ready').waitFor();
    await clickAndCheckCompositionAnchor(page, action === 'hide');
    await page.keyboard.type('ab');
    await page.locator('#composition').evaluate(proxy => {
      proxy.dispatchEvent(new CompositionEvent('compositionstart'));
      proxy.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter',isComposing:true}));
      proxy.dispatchEvent(new CompositionEvent('compositionend', {data:'好'}));
      proxy.dispatchEvent(new InputEvent('beforeinput', {inputType:'insertText',data:'好',cancelable:true}));
    });
    await page.keyboard.press('Shift+Tab');
    await page.locator('#' + button).click();
    assert.deepEqual(await page.evaluate(()=>window.fixture.calls), ['click']);
    for (let i=0; i<5; i++) {
      await page.waitForFunction(()=>window.fixture.waiting());
      await page.evaluate(()=>window.fixture.next());
    }
    await page.waitForFunction(action => window.fixture.calls.includes(action), action);
    assert.deepEqual(await page.evaluate(()=>window.fixture.calls), ['click','a','b','好','Shift+Tab',action]);
  });
}

test('signed-in Chrome labels the current safe tab and clears a missing target', async t => {
  const browser = await chromium.launch({ headless:true, executablePath:process.env.BROWSER_USE_CHROMIUM_EXECUTABLE });
  t.after(() => browser.close());
  const page = await browser.newPage();
  await page.addInitScript(() => {
    const jpeg = document.createElement('canvas').toDataURL('image/jpeg').split(',')[1];
    window.fixture = { frame: {kind:'chrome', state:'active', session:'fixture', epoch:0, document:1,
      origin:'https://first.example', page:'/one', width:300, height:150, jpeg, marker:null} };
    window.yhcPreview = {
      frame: async () => window.fixture.frame,
      input: async () => {}, control: async () => {}, hide: async () => {},
    };
  });
  await page.goto(pathToFileURL(path.join(__dirname,'../../floating-preview/index.html')).href);
  await page.locator('#frame.ready').waitFor();
  assert.equal(await page.locator('#target').textContent(), 'Signed-in Chrome · https://first.example/one');
  await page.evaluate(() => { window.fixture.frame = {...window.fixture.frame, document:2, origin:'https://second.example', page:'/two'}; });
  await page.waitForFunction(() => document.querySelector('#target').textContent === 'Signed-in Chrome · https://second.example/two');
  await page.evaluate(() => { window.fixture.frame = {...window.fixture.frame, document:3, origin:undefined, page:undefined}; });
  await page.waitForFunction(() => document.querySelector('#target').textContent === 'Signed-in Chrome');
});

async function clickAndCheckCompositionAnchor(page, offCenter) {
  const screen = page.locator('#screen');
  const frame = await screen.boundingBox();
  const position = {
    x: Math.floor(frame.width * (offCenter ? 0.25 : 0.5)),
    y: Math.floor(frame.height * (offCenter ? 0.7 : 0.5)),
  };
  await screen.click({position});
  const anchor = await page.locator('#composition').boundingBox();
  assert.ok(Math.abs(anchor.x - (frame.x + position.x)) < 2);
  assert.ok(Math.abs(anchor.y - (frame.y + position.y)) < 2);
}
