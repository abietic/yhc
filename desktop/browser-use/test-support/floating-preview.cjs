'use strict';

const assert = require('node:assert/strict');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { after, before, test } = require('node:test');
const { chromium } = require('playwright-core');

let browser;
before(async () => {
  browser = await chromium.launch({
    headless:true, executablePath:process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
  });
});
after(() => browser?.close());

async function newPage(t, options) {
  const context = await browser.newContext(options);
  t.after(() => context.close());
  return context.newPage();
}

for (const [button, action] of [['control', 'resume'], ['hide', 'hide']]) {
  test('operator can finish typing before ' + action, async t => {
    const page = await newPage(t);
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
  const page = await newPage(t);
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

for (const scale of [1, 2]) {
  test('keyboard caret follows the scaled page, ignoring late replies at ' + scale + 'x', async t => {
    const page = await newPage(t, {deviceScaleFactor:scale, viewport:{width:900, height:650}});
    await page.addInitScript(() => {
      const frame = {state:'paused', session:'first', epoch:1, document:1, origin:location.href, page:'/one',
        width:300, height:150, jpeg:document.createElement('canvas').toDataURL('image/jpeg').split(',')[1]};
      window.fixture = {frame, events:[]};
      window.yhcPreview = {
        frame: async () => frame,
        input: async (_, event) => {
          fixture.events.push(event.text ?? event.key ?? event.kind);
          if (event.key === 'ArrowLeft') return {x:60, y:90};
          if (event.key === 'ArrowRight') return new Promise(resolve => { fixture.release = resolve; });
        },
      };
    });
    await page.goto(pathToFileURL(path.join(__dirname,'../../floating-preview/index.html')).href);
    await page.locator('#frame.ready').waitFor();
    const screen = page.locator('#screen');
    await screen.evaluate(el => { el.style.width = '600px'; el.style.height = '500px'; });
    const box = await screen.boundingBox();
    await clickAndCheckCompositionAnchor(page, true);
    await page.keyboard.press('ArrowLeft');
    const anchor = () => page.locator('#composition').boundingBox();
    const moved = await anchor();
    assert.ok(Math.abs(moved.x - box.x - 120) < 2 && Math.abs(moved.y - box.y - 280) < 2);
    // An input can succeed with no usable caret. Preserve the previous
    // anchor throughout pre-edit and the (single) acknowledged commit.
    const proxy = page.locator('#composition');
    await proxy.evaluate(el => {
      el.dispatchEvent(new CompositionEvent('compositionstart'));
      el.dispatchEvent(new InputEvent('beforeinput', {inputType:'insertCompositionText', data:'hao', isComposing:true}));
      el.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', isComposing:true}));
    });
    assert.deepEqual(await page.evaluate(() => fixture.events), ['click','ArrowLeft']);
    assert.deepEqual(await anchor(), moved);
    await proxy.evaluate(el => {
      el.dispatchEvent(new CompositionEvent('compositionend', {data:'好'}));
      el.dispatchEvent(new InputEvent('beforeinput', {inputType:'insertText', data:'好', cancelable:true}));
    });
    await page.waitForFunction(() => fixture.events.includes('好'));
    assert.deepEqual(await anchor(), moved);
    await page.keyboard.press('ArrowRight');
    await page.waitForFunction(() => fixture.release);
    assert.deepEqual(await page.evaluate(() => fixture.events), ['click','ArrowLeft','好','ArrowRight']);
    await page.evaluate(() => Object.assign(fixture.frame, {document:2, page:'/two'}));
    await page.waitForFunction(() => document.querySelector('#target').textContent.endsWith('/two'));
    await clickAndCheckCompositionAnchor(page, false);
    const next = await anchor();
    await page.evaluate(() => fixture.release({x:20, y:40}));
    assert.deepEqual(await anchor(), next);
  });

  test('hidden preview drops late frames and canceled input at ' + scale + 'x', async t => {
    const page = await newPage(t, {deviceScaleFactor:scale, viewport:{width:900, height:500}});
    await page.addInitScript(() => {
      const fixture = window.fixture = {
        next: {state:'active', session:'first', epoch:1, document:1,
          origin:location.href, page:'/one', width:300, height:150,
          jpeg:document.createElement('canvas').toDataURL('image/jpeg').split(',')[1]},
        requests:0, calls:[],
        visibility(hidden) {
          Object.defineProperty(document, 'hidden', {configurable:true, value:hidden});
          document.dispatchEvent(new Event('visibilitychange'));
        },
      };
      // Drive one poll at a time, including a response delivered after hiding.
      const interval = window.setInterval;
      window.setInterval = (fn, ms, ...args) => {
        if (ms !== 250) return interval(fn, ms, ...args);
        fixture.tick = fn;
        return 1;
      };
      window.yhcPreview = {
        frame: async () => { fixture.requests++; return fixture.next; },
        input: async (owner, event) => { fixture.calls.push({...owner, ...event}); },
        hide: async () => {},
      };
    });
    await page.goto(pathToFileURL(path.join(__dirname,'../../floating-preview/index.html')).href);
    await page.locator('#frame.ready').waitFor();
    // Keep a 2:1 content area so the off-center click has a known page point.
    await page.locator('#screen').evaluate(el => {
      el.style.width = '800px';
      el.style.height = '400px';
    });
    await page.locator('#screen').click();
    await page.keyboard.type('x');
    assert.deepEqual(await page.evaluate(() => fixture.calls), []);
    await page.evaluate(() => {
      fixture.next = {...fixture.next, state:'paused', epoch:2};
      fixture.tick();
    });
    await page.locator('#monitor.paused').waitFor();
    await clickAndCheckCompositionAnchor(page, true);
    await page.evaluate(async () => {
      const proxy = document.querySelector('#composition');
      proxy.dispatchEvent(new CompositionEvent('compositionstart'));
      const previous = fixture.next;
      let release;
      fixture.next = new Promise(resolve => { release = resolve; });
      fixture.tick();
      fixture.visibility(true);
      release(previous);
      await new Promise(resolve => requestAnimationFrame(resolve));
      fixture.tick();
      fixture.next = {...previous, session:'second', document:2, page:'/two'};
    });
    assert.equal(await page.evaluate(() => fixture.requests), 3);
    assert.equal(await page.locator('#frame.ready').count(), 0);
    await page.evaluate(() => fixture.visibility(false));
    await page.waitForFunction(() => document.querySelector('#target').textContent === location.host + '/two');
    await clickAndCheckCompositionAnchor(page, true);
    await page.locator('#composition').evaluate(proxy => {
      proxy.dispatchEvent(new CompositionEvent('compositionend', {data:'旧'}));
      proxy.dispatchEvent(new InputEvent('beforeinput', {inputType:'insertText', data:'旧', cancelable:true}));
    });
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.type('a');
    await page.locator('#hide').click();
    const calls = await page.evaluate(() => { fixture.tick(); return fixture.calls; });
    assert.equal(await page.evaluate(() => fixture.requests), 4);
    assert.deepEqual(calls.map(c => [c.session,c.document,c.text ?? c.key ?? c.kind]), [
      ['first',1,'click'], ['second',2,'click'], ['second',2,'ArrowLeft'], ['second',2,'a'],
    ]);
    assert.ok(Math.abs(calls[0].x - 75) < 2 && Math.abs(calls[0].y - 105) < 2);
  });
}
