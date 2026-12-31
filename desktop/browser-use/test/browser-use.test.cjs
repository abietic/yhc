'use strict';

const assert = require('node:assert/strict');
const { once } = require('node:events');
const { spawn } = require('node:child_process');
const fsp = require('node:fs/promises');
const http = require('node:http');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const { after, before, describe, test } = require('node:test');
const { BrowserUseSession, control } = require('../lib.cjs');
const { browserControl, previewFrame, previewInput, releasePreviewInput } = require('../../browser_control.cjs');
const { Client } = require('@modelcontextprotocol/sdk/client/index.js');
const { StdioClientTransport } = require('@modelcontextprotocol/sdk/client/stdio.js');

const directories = [];
let server;
let evil;
let origin;
let writes = 0;
let externalRequests = 0;
let delayedReceipt;
let delayedDispatch;
let session;
let controlDir;

async function listen(handler) {
  const instance = http.createServer(handler).listen(0, '127.0.0.1');
  await once(instance, 'listening');
  return instance;
}

async function waitForSocket(directory) {
  const socketPath = path.join(directory, 'browser-use.sock');
  for (let attempt = 0; attempt < 400; attempt += 1) {
    try {
      await fsp.stat(socketPath);
      return socketPath;
    } catch (_) {
      await new Promise(resolve => setTimeout(resolve, 25));
    }
  }
  throw new Error('control socket did not appear');
}
before(async () => {
  evil = await listen((_request, response) => { externalRequests++; response.end('external'); });
  const evilOrigin = `http://127.0.0.1:${evil.address().port}`;
  server = await listen((request, response) => {
    if (request.url === '/save' && request.method === 'POST') {
      writes += 1;
      response.writeHead(204).end();
      return;
    }
    if (request.url === '/delayed' && request.method === 'POST') {
      delayedDispatch(response);
      return;
    }
    if (request.url === '/form') {
      response.setHeader('content-type', 'text/html');
      response.end('<form action="/delayed" method="post"><button>Apply</button></form>');
      return;
    }
    if (request.url === '/canvas') {
      response.setHeader('content-type', 'text/html');
      response.end(`<!doctype html>
        <canvas id="drawing" width="200" height="120" style="display:block;border:1px solid black"></canvas>
        <output>waiting</output><div style="height:2000px"></div>
        <script>
          const canvas = document.querySelector('canvas');
          const output = document.querySelector('output');
          let dragging = false;
          canvas.addEventListener('pointerdown', event => { dragging = true; canvas.setPointerCapture(event.pointerId); });
          canvas.addEventListener('pointerup', event => {
            if (!dragging) return;
            dragging = false;
            const bounds = canvas.getBoundingClientRect();
            output.textContent = 'drag ' + Math.round(event.clientX - bounds.left) + ',' + Math.round(event.clientY - bounds.top);
          });
        </script>`);
      return;
    }
    if (request.url === '/redirect') {
      response.writeHead(302, { location: evilOrigin }).end();
      return;
    }
    response.setHeader('content-type', 'text/html');
    response.end(`<!doctype html>
      <button style="display:none">Save</button>
      <button id="save" onclick="fetch('/save',{method:'POST'}).then(()=>document.querySelector('output').textContent='saved')">Save</button>
      <input aria-label="Name"><input type="password" aria-label="Secret"><input type="file">
      <output>${writes ? 'saved' : 'pending'}</output>`);
  });
  origin = `http://127.0.0.1:${server.address().port}`;
  controlDir = await controlDirectory('yhc-browser-control-');
  session = new BrowserUseSession(origin, controlDir, { executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE });
  await session.start();
});
after(async () => {
  await session?.close();
  if (server) await new Promise(resolve => server.close(resolve));
  if (evil) await new Promise(resolve => evil.close(resolve));
  await Promise.all(directories.map(directory => fsp.rmdir(directory)));
});

test('writes once, refreshes, and preserves an auditable action boundary', async () => {
  await session.open('/');
  const first = await session.observe();
  const saves = first.elements.filter(element => element.text === 'Save');
  assert.equal(saves.length, 1);
  assert.equal(first.elements.some(element => element.inputType === 'password' || element.inputType === 'file'), false);
  const save = saves[0];
  assert.ok(save);
  await session.click(first.session, first.version, save.ref);
  await session.page.waitForFunction(() => document.querySelector('output').textContent === 'saved');
  assert.equal(writes, 1);
  await session.observe();
  assert.equal(await session.page.locator('output').textContent(), 'saved');
  await session.open('/');
  assert.equal(writes, 1);
  assert.deepEqual((await session.observe()).status, ['saved']);
});

test('observe relates each order to its state and omits private fields from reading content', async () => {
  await session.open('/');
  await session.page.evaluate(html => { document.body.innerHTML = html; }, `<main><h1>Orders</h1><p>Review today</p>
    <table><tr><th>Number</th><th>Status</th></tr>
    <tr><td>ORD-71</td><td>Approved</td></tr><tr><td>ORD-13</td><td>Pending</td></tr></table>
    <span id="reminder">Reminders</span><input type="checkbox" aria-labelledby="reminder" checked>
    <button aria-expanded="true" aria-label="Options">Options</button>
    <p><a href="https://example.invalid/private-destination">Read instructions</a></p>
    <input type="password" value="secret-value"><input type="file"><input value="private-input">
    <p hidden>hidden-value</p><iframe srcdoc="<p>frame-value</p>"></iframe></main>`);
  const {content, elements} = await session.observe();
  assert.match(content, /heading[^\n]*Orders/);
  assert.match(content, /Review today/);
  const rows = content.split(/^\s*- row\s*$/m).slice(1);
  assert.equal(rows.length, 3);
  assert.match(rows[0], /columnheader[^\n]*Number/);
  assert.match(rows[1], /ORD-71[\s\S]*Approved/);
  assert.match(rows[2], /ORD-13[\s\S]*Pending/);
  assert.match(content, /checkbox[^\n]*Reminders[^\n]*checked/);
  assert.match(content, /Read instructions/);
  assert.equal(elements.find(item => item.inputType === 'checkbox')?.text, 'Reminders');
  assert.equal(elements.find(item => item.text === 'Options')?.expanded, true);
  assert.doesNotMatch(content, /secret-value|hidden-value|frame-value|private-destination|private-input/);
});

test('observe keeps editable references without publishing draft values', async () => {
  await session.open('/');
  await session.page.evaluate(html => { document.body.innerHTML = html; }, `
    <p>Compose</p><div role="status" contenteditable="true"><p>private-draft</p></div>
    <textarea placeholder="Notes">private-notes</textarea>`);
  const { content, elements, status } = await session.observe();
  assert.match(content, /Compose/);
  assert.ok(elements.find(item => item.editable)?.ref);
  assert.equal(elements.find(item => item.tag === 'textarea')?.text, 'Notes');
  assert.doesNotMatch(JSON.stringify({ content, elements, status }), /private-draft|private-notes/);
});

test('observe reads a document without controls and marks truncated content', async () => {
  await session.open('/');
  await session.page.evaluate(() => {
    document.body.textContent = 'Notice: ' + 'x'.repeat(9000) + 'end-marker';
  });
  const { content, elements, status } = await session.observe();
  assert.deepEqual(elements, []);
  assert.deepEqual(status, []);
  assert.match(content, /Notice: /);
  assert.match(content, /\[… truncated\]$/);
  assert.ok(content.length <= 8192 + '\n[… truncated]'.length);
  assert.doesNotMatch(content, /end-marker/);
});

test('rejects stale references, cross-origin navigation, and paused use', async () => {
  await session.open('/');
  const observation = await session.observe();
  const input = observation.elements.find(element => element.tag === 'input');
  await session.type(observation.session, observation.version, input.ref, 'first');
  await assert.rejects(() => session.type(observation.session, observation.version, input.ref, 'second'), /stale observation/);
  const current = await session.observe();
  await session.page.evaluate(() => document.body.setAttribute('data-fixture-change', '1'));
  await session.page.waitForTimeout(0);
  await assert.rejects(() => session.type(current.session, current.version, input.ref, 'dom changed'), /stale observation/);
  await assert.rejects(() => session.open('/redirect'), /outcome unknown/i);
  await session.open('/');
  assert.equal(await control(controlDir, 'pause'), 'paused');
  await assert.rejects(() => session.observe(), /paused/);
  await assert.rejects(() => session.screenshot(), /paused/);
  assert.equal(await control(controlDir, 'resume'), 'resumed');
  const fresh = await session.observe();
  await assert.rejects(() => session.type(observation.session, observation.version, input.ref, 'after resume'), /stale observation/);
  assert.ok(fresh.version > observation.version);
});

test('drags only inside a fresh, uncovered canvas in canvas-relative CSS pixels', async () => {
  await session.open('/canvas');
  const observed = await session.observe();
  const canvas = observed.elements.find(element => element.canvas);
  assert.deepEqual(canvas?.bounds && { width: canvas.bounds.width, height: canvas.bounds.height }, { width: 202, height: 122 });
  await session.drag(observed.session, observed.version, canvas.ref, 10, 10, 160, 90);
  assert.equal(await session.page.locator('output').textContent(), 'drag 160,90');

  const stale = await session.observe();
  await session.page.evaluate(() => window.scrollTo(0, 1));
  await assert.rejects(
    () => session.drag(stale.session, stale.version, stale.elements.find(element => element.canvas).ref, 10, 10, 20, 20),
    /canvas moved|stale observation/,
  );

  await session.page.evaluate(() => window.scrollTo(0, 0));
  const covered = await session.observe();
  await session.page.evaluate(() => {
    const blocker = document.createElement('div');
    blocker.style.cssText = 'position:fixed;inset:0;z-index:2';
    document.body.append(blocker);
  });
  await assert.rejects(
    () => session.drag(covered.session, covered.version, covered.elements.find(element => element.canvas).ref, 10, 10, 20, 20),
    /stale observation|covered/,
  );

  await session.open('/canvas');
  const fresh = await session.observe();
  const freshCanvas = fresh.elements.find(element => element.canvas);
  await assert.rejects(
    () => session.drag(fresh.session, fresh.version, freshCanvas.ref, -1, 0, 20, 20),
    /inside the observed canvas bounds/,
  );
  await control(controlDir, 'pause');
  await assert.rejects(
    () => session.drag(fresh.session, fresh.version, freshCanvas.ref, 10, 10, 20, 20),
    /paused/,
  );
  await control(controlDir, 'resume');
});

test('releases a pressed button when a dispatched drag is cancelled', async t => {
  await session.open('/canvas');
  const observed = await session.observe();
  const canvas = observed.elements.find(element => element.canvas);
  const abort = new AbortController();
  const mouse = session.page.mouse;
  const down = mouse.down.bind(mouse);
  t.mock.method(mouse, 'down', async () => {
    await down();
    abort.abort();
  });
  await assert.rejects(
    session.drag(observed.session, observed.version, canvas.ref, 10, 10, 160, 90, abort.signal),
    /outcome unknown/i,
  );
  assert.equal(await session.page.locator('output').textContent(), 'drag 10,10');
  await assert.rejects(session.drag(observed.session, observed.version, canvas.ref, 10, 10, 20, 20), /stale/);
});

test('reports a redacted control status and requires a current binding for transitions', async () => {
  await session.open('/?private=not-reported#fragment');
  const status = await browserControl(controlDir, 'status');
  assert.equal(status.state, 'active');
  assert.equal(status.origin, origin);
  assert.equal(status.page, '/');
  await assert.rejects(() => browserControl(controlDir, 'pause'), /require a current session and epoch/);
  await assert.rejects(
    () => browserControl(controlDir, 'pause', { session: require('node:crypto').randomUUID(), epoch: status.epoch }),
    /rejected/,
  );
  await assert.rejects(
    () => browserControl(controlDir, 'pause', { session: status.session, epoch: status.epoch + 1 }),
    /rejected/,
  );
  const paused = await browserControl(controlDir, 'pause', status);
  assert.equal(paused.state, 'paused');
  await assert.rejects(() => browserControl(controlDir, 'resume', status), /rejected/);
  const resumed = await browserControl(controlDir, 'resume', paused);
  assert.equal(resumed.state, 'active');
});

test('isolated preview and model screenshot both include the right edge of a 960px document', async t => {
  const directory = await controlDirectory('yhc-preview-control-');
  const preview = new BrowserUseSession(origin, directory, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: true,
  });
  t.after(() => preview.close());
  await preview.start();
  await preview.open('/canvas');
  await preview.page.evaluate(() => {
    const canvas = document.querySelector('canvas');
    canvas.width = 960;
    const context = canvas.getContext('2d');
    context.fillStyle = '#ff0000';
    context.fillRect(920, 20, 40, 40);
  });
  const shot = await preview.screenshot();
  const frame = await previewFrame(directory, await browserControl(directory, 'status'));
  const dimensions = await preview.page.evaluate(async data => {
    const bytes = Uint8Array.from(atob(data), ch => ch.charCodeAt(0));
    const image = await createImageBitmap(new Blob([bytes], {type:'image/png'}));
    const context = new OffscreenCanvas(1, 1).getContext('2d');
    context.drawImage(image, -948, -48);
    return {width:image.width, height:image.height, pixel:[...context.getImageData(0, 0, 1, 1).data]};
  }, shot.data);
  assert.deepEqual(dimensions, {width:1280, height:720, pixel:[255, 0, 0, 255]});
  assert.deepEqual([frame.width, frame.height], [dimensions.width, dimensions.height]);
});

test('streams bounded passive frames and accepts only paused, current preview input', async (t) => {
  const previewServer = await listen((_request, response) => {
    response.setHeader('content-type', 'text/html');
    response.end('<input autofocus aria-label="Draft"><button>Save</button><output>waiting</output><script>addEventListener("wheel", event => document.querySelector("output").textContent = "wheel " + Math.round(event.clientX) + "," + Math.round(event.clientY))</script>');
  });
  const previewOrigin = `http://127.0.0.1:${previewServer.address().port}`;
  const directory = await controlDirectory('yhc-preview-control-');
  const preview = new BrowserUseSession(previewOrigin, directory, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: true,
  });
  t.after(async () => {
    await preview.close();
    await new Promise(resolve => previewServer.close(resolve));
  });
  await preview.start();
  await preview.open('/');
  const active = await browserControl(directory, 'status');
  const initial = await previewFrame(directory, active);
  assert.equal(initial.state, 'active');
  assert.ok(initial.width > 0 && initial.height > 0);
  assert.ok(Buffer.from(initial.jpeg, 'base64').byteLength > 100);
  assert.ok(Buffer.from(initial.jpeg, 'base64').byteLength <= 1024 * 1024);
  assert.equal(initial.marker, null);
  await assert.rejects(
    () => previewInput(directory, active, { kind: 'text', text: 'not paused', document: initial.document }),
    /rejected/i,
  );
  const observed = await preview.observe();
  const input = observed.elements.find(element => element.tag === 'input');
  await previewFrame(directory, active);
  await preview.type(observed.session, observed.version, input.ref, 'agent draft');
  const marked = await previewFrame(directory, active);
  assert.deepEqual(marked.marker?.kind, 'type');
  const paused = await browserControl(directory, 'pause', active);
  const pausedFrame = await previewFrame(directory, paused);
  assert.equal(pausedFrame.state, 'paused');
  await previewInput(directory, paused, { kind: 'text', text: '-operator', document: pausedFrame.document });
  assert.equal(await preview.page.locator('input').inputValue(), 'agent draft-operator');
  await previewInput(directory, paused, { kind: 'key', key: 'Backspace', document: pausedFrame.document });
  assert.equal(await preview.page.locator('input').inputValue(), 'agent draft-operato');
  const unicode = '😀'.repeat(2048);
  await previewInput(directory, paused, { kind: 'text', text: unicode, document: pausedFrame.document });
  assert.ok((await preview.page.locator('input').inputValue()).endsWith(unicode));
  await previewInput(directory, paused, { kind: 'wheel', x: 31, y: 29, deltaY: 1, document: pausedFrame.document });
  await preview.page.locator('output').getByText('wheel 31,29').waitFor();
  await assert.rejects(
    () => previewInput(directory, paused, { kind: 'click', x: pausedFrame.width, y: 0, document: pausedFrame.document }),
    /rejected/i,
  );
  await preview.page.goto(previewOrigin + '/');
  await assert.rejects(
    () => previewInput(directory, paused, { kind: 'key', key: 'Enter', document: pausedFrame.document }),
    /rejected/i,
  );
  await assert.rejects(() => previewFrame(directory, active), /unavailable|invalid|rejected/i);
  const resumed = await browserControl(directory, 'resume', paused);
  assert.equal(resumed.state, 'active');
});

test('does not present a frame captured before a same-origin navigation', async (t) => {
  const previewServer = await listen((_request, response) => {
    response.setHeader('content-type', 'text/html');
    response.end('<output>Preview fixture</output>');
  });
  const previewOrigin = `http://127.0.0.1:${previewServer.address().port}`;
  const directory = await controlDirectory('yhc-preview-navigation-');
  const preview = new BrowserUseSession(previewOrigin, directory, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: true,
  });
  t.after(async () => {
    await preview.close();
    await new Promise(resolve => previewServer.close(resolve));
  });
  await preview.start();
  await preview.open('/');
  const active = await browserControl(directory, 'status');
  const screenshot = preview.page.screenshot.bind(preview.page);
  t.mock.method(preview.page, 'screenshot', async options => {
    const frame = await screenshot(options);
    await preview.page.goto(previewOrigin + '/next');
    return frame;
  });
  await assert.rejects(() => previewFrame(directory, active), /unavailable|rejected/i);
});

test('resume closes preview input admission and drains accepted input', async (t) => {
  const previewServer = await listen((_request, response) => {
    response.setHeader('content-type', 'text/html');
    response.end('<input autofocus aria-label="Draft">');
  });
  const previewOrigin = `http://127.0.0.1:${previewServer.address().port}`;
  const directory = await controlDirectory('yhc-preview-resume-');
  const preview = new BrowserUseSession(previewOrigin, directory, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: true,
  });
  let release;
  let unblock;
  t.after(async () => {
    // A failed assertion must not leave close() waiting on a test-owned barrier.
    release?.();
    unblock?.();
    await preview.close();
    await new Promise(resolve => previewServer.close(resolve));
  });
  await preview.start();
  await preview.open('/');
  const active = await browserControl(directory, 'status');
  const paused = await browserControl(directory, 'pause', active);
  const frame = await previewFrame(directory, paused);
  let entered;
  const delayed = new Promise(resolve => { entered = resolve; });
  const hold = new Promise(resolve => { release = resolve; });
  const insertText = preview.page.keyboard.insertText.bind(preview.page.keyboard);
  t.mock.method(preview.page.keyboard, 'insertText', async value => { entered(); await hold; return insertText(value); });
  const accepted = previewInput(directory, paused, { kind: 'text', text: 'kept', document: frame.document });
  await Promise.race([delayed, accepted]);
  const resume = browserControl(directory, 'resume', paused);
  // The two socket connections can complete their filesystem checks out of order.
  await t.waitFor(() => assert.equal(preview.resuming, true), { timeout: 3000 });
  await assert.rejects(
    () => previewInput(directory, paused, { kind: 'text', text: 'new', document: frame.document }),
    /rejected/i,
  );
  await assert.rejects(() => browserControl(directory, 'resume', paused), /rejected/i);
  release();
  await accepted;
  const resumed = await resume;
  assert.equal(resumed.state, 'active');
  assert.equal(await preview.page.locator('input').inputValue(), 'kept');

  const again = await browserControl(directory, 'pause', resumed);
  preview.inputTail = new Promise(resolve => { unblock = resolve; });
  const pending = preview.previewInput(again, {kind:'text', text:'discard', document:frame.document});
  const rejected = assert.rejects(pending, /stale/);
  const released = releasePreviewInput(directory, again);
  await new Promise((resolve, reject) => {
    const deadline = Date.now() + 3000;
    const check = () => {
      if (preview.epoch !== again.epoch) resolve();
      else if (Date.now() >= deadline) reject(new Error('release did not revoke input'));
      else setTimeout(check, 5);
    };
    check();
  });
  await assert.rejects(() => control(directory, 'resume'), /transition/);
  unblock();
  await Promise.all([released, rejected]);
  assert.equal(await preview.page.locator('input').inputValue(), 'kept');
  const fresh = await browserControl(directory, 'status');
  assert.equal(fresh.state, 'paused');
  assert.equal(await control(directory, 'resume'), 'resumed');
});

test('does not expose the floating-preview transport from a headed session', async () => {
  const headed = new BrowserUseSession('http://127.0.0.1:4173', '/private/tmp/yhc-unstarted-headed-preview', {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
  });
  await assert.rejects(() => headed.previewFrame({ session: headed.session, epoch: 0 }), /unavailable/);
  await assert.rejects(
    () => headed.previewInput({ session: headed.session, epoch: 0 }, { kind: 'text', text: 'x', document: 0 }),
    /paused local control/,
  );
});

test('paused input reports only the visible caret after a keyboard move', async t => {
  const directory = await controlDirectory('yhc-caret-');
  const preview = new BrowserUseSession(origin, directory, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: true,
  });
  t.after(() => preview.close());
  await preview.start();
  await preview.open('/');
  await preview.page.evaluate(() => {
    const style = document.createElement('style');
    style.textContent = 'input,textarea{position:absolute;left:100px;top:80px;padding:0;border:0;font:20px/32px monospace;width:300px;height:96px}';
    document.head.append(style);
    const area = document.createElement('textarea');
    area.value = 'abcde\nabcdef';
    document.body.replaceChildren(area);
  });
  const paused = await browserControl(directory, 'pause', await browserControl(directory, 'status'));
  const frame = await previewFrame(directory, paused);
  const press = key => previewInput(directory, paused, {kind:'key', key, document:frame.document});
  await preview.page.evaluate(() => {
    const el = document.querySelector('textarea');
    el.focus();
    el.setSelectionRange(9, 9);
  });
  const {caret} = await press('ArrowLeft');
  assert.ok(caret, 'two characters into the second row');
  assert.deepEqual(Object.keys(caret).sort(), ['x', 'y']);
  assert.ok(Math.abs(caret.x - 124) < 2 && Math.abs(caret.y - 128) < 3);
  const previous = await press('ArrowUp');
  assert.ok(Math.abs(previous.caret.x - caret.x) < 2 && Math.abs(previous.caret.y - caret.y + 32) < 2);
  await preview.page.evaluate(() => {
    const input = document.createElement('input');
    input.value = 'abcd';
    document.body.replaceChildren(input);
    input.focus();
    input.setSelectionRange(2,2);
  });
  const single = await press('ArrowRight');
  assert.ok(Math.abs(single.caret.x - 136) < 2 && Math.abs(single.caret.y - 128) < 3);
  await preview.page.evaluate(() => { document.activeElement.type = 'password'; });
  assert.equal((await press('ArrowLeft')).caret, undefined);
  await preview.page.evaluate(() => { document.activeElement.type = 'text'; });
  const outside = t.mock.method(preview.page, 'previewCaret', async () => ({x:frame.width, y:1}));
  assert.equal((await press('ArrowRight')).caret, undefined);
  outside.mock.mockImplementation(async () => ({x:1, y:frame.height}));
  assert.equal((await press('ArrowLeft')).caret, undefined);
  outside.mock.restore();

  let finish;
  const delayed = new Promise(resolve => { finish = resolve; });
  const stalled = t.mock.method(preview.page, 'previewCaret', () => delayed);
  try {
    const receipt = await previewInput(directory, paused, {kind:'text', text:'Z', document:frame.document});
    assert.equal(receipt.caret, undefined);
    assert.equal(await preview.page.locator('input').inputValue(), 'abZcd');
  } finally { finish({x:10, y:20}); }
  stalled.mock.restore();

  // A history navigation can change the document token while retaining a
  // usable JS context. Do not evaluate against the new target with the old ID.
  await preview.page.goto(origin + '/next');
  const send = preview.page.send.bind(preview.page);
  let navigated = false;
  t.mock.method(preview.page, 'send', async (method, params, id) => {
    const result = await send(method, params, id);
    if (method === 'Page.createIsolatedWorld') {
      await preview.page.evaluate(() => history.pushState(null, '', '/other'));
      navigated = true;
    }
    return result;
  });
  assert.equal(await preview.page.previewCaret(), undefined);
  assert.ok(navigated);
  assert.equal(preview.page.caretContext, undefined);
});

test('paused preview omits unreliable coordinates without losing the input receipt', async t => {
  const directory = await controlDirectory('yhc-caret-');
  const preview = new BrowserUseSession(origin, directory, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: true,
  });
  t.after(() => preview.close());
  await preview.start();
  await preview.open('/');
  const paused = await browserControl(directory, 'pause', await browserControl(directory, 'status'));
  const frame = await previewFrame(directory, paused);
  for (const mode of ['rtl', 'vertical-rl', 'covered']) {
    await t.test(mode, async () => {
      const layout = await preview.page.evaluate(mode => {
        const field = document.createElement('textarea');
        field.style.cssText = 'width:300px;height:96px;font:20px/32px monospace';
        if (mode === 'rtl') field.dir = 'rtl';
        if (mode === 'vertical-rl') field.style.writingMode = mode;
        field.value = 'abcd';
        document.body.replaceChildren(field);
        field.focus();
        field.setSelectionRange(2, 2);
        if (mode === 'covered') {
          const cover = document.createElement('div');
          cover.style.cssText = 'position:fixed;inset:0;background:white;z-index:1';
          document.body.append(cover);
        }
        const style = getComputedStyle(field);
        const box = field.getBoundingClientRect();
        const hit = document.elementFromPoint(box.x + box.width/2, box.y + box.height/2);
        return [style.direction, style.writingMode, hit === field];
      }, mode);
      assert.deepEqual(layout, [
        mode === 'rtl' ? 'rtl' : 'ltr',
        mode === 'vertical-rl' ? mode : 'horizontal-tb',
        mode !== 'covered',
      ]);
      // Check the isolated-world result directly too. A timeout or a swallowed
      // exception in the optional input probe must not satisfy this assertion.
      assert.equal(await preview.page.previewCaret(), undefined);
      const receipt = await previewInput(directory, paused, {kind:'text', text:'好', document:frame.document});
      assert.equal(receipt.caret, undefined);
      assert.deepEqual(await preview.page.evaluate(() => {
        const field = document.activeElement;
        return [field.value, field.selectionStart, field.selectionEnd];
      }), ['ab好cd', 3, 3]);
      const restored = await preview.page.evaluate(() => {
        const field = document.activeElement;
        field.dir = 'ltr';
        field.style.writingMode = 'horizontal-tb';
        document.querySelector('div')?.remove();
        return field === document.activeElement;
      });
      assert.equal(restored, true);
      assert.ok(await preview.page.previewCaret(), 'same insertion point is measurable after restoring the field');
    });
  }
});

test('pause revokes an in-flight queue and resume requires fresh observation', async () => {
  await session.open('/');
  let release;
  const running = session.enqueue(() => new Promise(resolve => { release = resolve; }));
  while (!release) await new Promise(resolve => setTimeout(resolve, 5));
  const queued = session.screenshot();
  const pausing = control(controlDir, 'pause');
  while (session.controlState !== 'pausing') await new Promise(resolve => setTimeout(resolve, 5));
  try {
    const status = await browserControl(controlDir, 'status');
    assert.equal(status.state, 'pausing');
    await assert.rejects(() => browserControl(controlDir, 'resume', status), /rejected/);
  } finally {
    release();
  }
  await assert.rejects(running, /paus|revoked/);
  await assert.rejects(queued, /paus|revoked/);
  assert.equal(await pausing, 'paused');
  assert.equal(await control(controlDir, 'resume'), 'resumed');
  const observed = await session.observe();
  assert.ok(observed.elements.length > 0);
});

test('a second session cannot take the existing local control socket', async () => {
  assert.equal(externalRequests, 0);
  const mode = (await fsp.stat(path.join(controlDir, 'browser-use.sock'))).mode & 0o777;
  assert.equal(mode, 0o600);
  const second = new BrowserUseSession(origin, controlDir, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
  });
  await assert.rejects(() => second.start(), /control socket already exists/);
  assert.equal(await control(controlDir, 'pause'), 'paused');
  assert.equal(await control(controlDir, 'resume'), 'resumed');
});

test('an interrupted dispatched write requires reconciliation', async () => {
  await session.open('/form');
  const observed = await session.observe();
  const arrived = new Promise(resolve => { delayedDispatch = resolve; });
  const click = session.click(observed.session, observed.version, observed.elements[0].ref);
  const checked = assert.rejects(click, /outcome unknown/);
  delayedReceipt = await arrived;
  const pause = control(controlDir, 'pause');
  while (session.controlState !== 'pausing') await new Promise(resolve => setImmediate(resolve));
  delayedReceipt.end('saved');
  await checked;
  assert.equal(await pause, 'paused');
  await control(controlDir, 'resume');
  await assert.rejects(session.click(observed.session, observed.version, observed.elements[0].ref), /stale observation/);
});

test('publishes the fixed MCP tools and text readback guidance with screenshots', async t => {
  const directory = await controlDirectory('yhc-browser-mcp-');
  const client = new Client({ name: 'fixture', version: '1' });
  t.after(() => client.close());
  const transport = new StdioClientTransport({ command: process.execPath, args: ['cli.cjs', 'serve', '--origin', origin, '--control-dir', directory], cwd: path.join(__dirname, '..'), env: { ...process.env } });
  await client.connect(transport);
  const listed = await client.listTools();
  assert.deepEqual(listed.tools.map(tool => tool.name).sort(), ['click', 'close', 'drag', 'insert_text', 'observe', 'open', 'screenshot', 'scroll', 'select_text', 'type']);
  await client.callTool({ name: 'open', arguments: { path: '/' } });
  const call = (name, args) => client.callTool({name, arguments:args});
  assert.equal((await call('observe', {unexpected:true})).isError, true);
  const observed = JSON.parse((await call('observe', {})).content[0].text);
  const field = observed.elements.find(e => e.actions.includes('type'));
  const target = {session:observed.session, version:observed.version, ref:field.ref};
  for (const args of [{...target, text:'reject', extra:1}, {...target, text:42}, target]) {
    const rejected = await call('type', args);
    assert.equal(rejected.isError, true);
    assert.equal(rejected.content[0].text, 'Invalid browser tool arguments.');
  }
  const offsets = listed.tools.find(t => t.name === 'select_text').inputSchema.properties;
  for (const key of ['start','end']) {
    assert.deepEqual(offsets[key], {type:'integer', minimum:0, maximum:2147483647});
  }
  for (const end of [-1, 0.5, 2147483648]) {
    assert.equal((await call('select_text', {...target, start:0, end})).isError, true);
  }
  // Malformed writes must not consume the observation or change the field.
  assert.equal((await call('type', {...target, text:'accepted'})).isError, undefined);
  const shot = await client.callTool({ name: 'screenshot', arguments: {} });
  assert.equal(shot.content[0].type, 'image');
  assert.equal(shot.content[0].mimeType, 'image/png');
  assert.equal(shot.content[1]?.type, 'text');
  assert.match(shot.content[1].text, /read.*directly from the attached image/i);
  assert.match(shot.content[1].text, /observe.*status/);
  const closed = await client.callTool({ name: 'close', arguments: {} });
  assert.equal(closed.isError, undefined);
});

test('stdio EOF closes the fresh browser session without leaving a control socket', async () => {
  const directory = await controlDirectory('yhc-browser-eof-');
  const child = spawn(
    process.execPath,
    ['cli.cjs', 'serve', '--origin', origin, '--control-dir', directory],
    {
      cwd: path.join(__dirname, '..'),
      env: process.env,
      stdio: ['pipe', 'ignore', 'pipe'],
    },
  );
  let stderr = '';
  child.stderr.on('data', data => { stderr += data; });
  await waitForSocket(directory);
  const idleClient = net.createConnection(path.join(directory, 'browser-use.sock'));
  await new Promise((resolve, reject) => idleClient.once('connect', resolve).once('error', reject));
  const exited = new Promise((resolve, reject) => {
    const timeout = setTimeout(() => reject(new Error(`EOF child did not exit: ${stderr}`)), 5000);
    child.once('exit', code => {
      clearTimeout(timeout);
      resolve(code);
    });
  });
  child.stdin.end();
  assert.equal(await exited, 0);
  idleClient.destroy();
  await assert.rejects(() => fsp.stat(path.join(directory, 'browser-use.sock')));
});

test('only the isolated macOS Chrome for Testing process uses a mock keychain', {skip: process.platform !== 'darwin'}, async t => {
  const {startChromiumOwner} = require('../owner-client.cjs');
  for (const name of ['Google Chrome for Testing', 'Google Chrome']) {
    const directory = await fsp.mkdtemp(path.join(os.tmpdir(), 'test-owner-'));
    t.after(() => fsp.rm(directory, {recursive:true, force:true}));
    const executablePath = path.join(directory, name + '.app', 'Contents', 'MacOS', name);
    await fsp.mkdir(path.dirname(executablePath), {recursive:true});
    const file = executablePath + '.result';
    const script = [
      '#!/bin/sh',
      'mock=no',
      'for arg do if [ "$arg" = "--use-mock-keychain" ]; then mock=yes; fi; done',
      'echo "$mock" > "$0.result"',
      '',
    ].join('\n');
    await fsp.writeFile(executablePath, script, {mode:0o700});
    const owner = await startChromiumOwner({controlDir:directory, executablePath});
    try {
      await t.waitFor(async () => assert.match(await fsp.readFile(file, 'utf8'), /^(yes|no)/), {timeout:5000});
      assert.equal((await fsp.readFile(file, 'utf8')).trim(), name === 'Google Chrome' ? 'no' : 'yes');
    } finally {
      await owner.close();
    }
  }
});

test('observed actions constrain editing, selection and element scrolling to a current target', async () => {
  await session.open('/');
  await session.page.evaluate(() => {
    document.body.innerHTML = `<textarea rows="2">private</textarea>
      <input disabled><input readonly><input type="password">
      <section role="region" style="overflow:auto;height:40px"><div style="height:300px"></div></section>`;
  });
  const start = await session.observe();
  const [field, disabled, readonly, region] = start.elements;
  assert.deepEqual(field.actions, ['click', 'type', 'select_text', 'insert_text']);
  assert.deepEqual(disabled.actions, []);
  assert.deepEqual(readonly.actions, ['click']);
  assert.equal(disabled.unavailableReason, 'disabled');
  assert.equal(readonly.unavailableReason, 'read-only');
  assert.deepEqual(region.actions, ['scroll']);
  assert.equal(start.elements.length, 4);
  assert.doesNotMatch(JSON.stringify(start), /private/);
  const args = (snap, item = field) => [snap.session, snap.version, item.ref];
  await assert.rejects(session.insertText('other', start.version, field.ref, 'oops'), /stale/);
  await assert.rejects(session.insertText(...args(start, readonly), 'oops'), /element/);
  await assert.rejects(session.click(...args(start, region)), /element/);
  await assert.rejects(session.selectText(...args(start), -1, 2), /invalid/);
  await session.selectText(...args(start), 1, 6);
  await assert.rejects(session.insertText(...args(start), 'oops'), /stale/);
  const next = await session.observe();
  await session.insertText(...args(next), '中文🙂');
  assert.equal(await session.page.evaluate(() => document.querySelector('textarea').value), 'p中文🙂e');
  await assert.rejects(session.selectText(...args(await session.observe()), 4, 4), /unknown/);
  await session.type(...args(await session.observe()), '替换');
  assert.equal(await session.page.evaluate(() => document.querySelector('textarea').value), '替换');
  const current = await session.observe();
  await assert.rejects(session.scroll(...args(current, region), 'diagonal'), /invalid/);
  await session.scroll(...args(current, region), 'down');
  assert.ok(await session.page.evaluate(() => document.querySelector('section').scrollTop > 0 && window.scrollY === 0));
  await assert.rejects(session.scroll(...args(current, region), 'down'), /stale/);
});

test('editing refuses a covered target and a focus handler that redirects input', async t => {
  await session.page.send('Emulation.setFocusEmulationEnabled', {enabled:true});
  t.after(() => session.page.send('Emulation.setFocusEmulationEnabled', {enabled:false}));
  await session.open('/');
  await session.page.evaluate(() => {
    document.body.innerHTML = '<input><input type="password"><div style="position:fixed;inset:0"></div>';
    document.querySelector('input').onfocus = () => document.querySelector('input[type=password]').focus();
  });
  const insert = async () => {
    const s = await session.observe();
    await session.insertText(s.session, s.version, s.elements[0].ref, 'not delivered');
  };
  await assert.rejects(insert, /covered|unavailable|unknown/);
  await session.page.evaluate(() => document.querySelector('div').remove());
  await assert.rejects(insert, /unavailable|unknown/);
  const latest = await session.observe();
  await assert.rejects(session.type(latest.session, latest.version, latest.elements[0].ref, 'not delivered'), /unknown/);
  assert.deepEqual(await session.page.evaluate(() => Array.from(document.querySelectorAll('input'), n => n.value)), ['', '']);
});


test('non-scrolling regions cannot exhaust the ordinary control budget', async () => {
  await session.open('/');
  await session.page.evaluate(() => {
    document.body.innerHTML = '<section role="region"></section>'.repeat(257) + '<button>Keep</button>';
  });
  const { elements } = await session.observe();
  assert.deepEqual(elements.map(e => e.text), ['Keep']);
});

test('a scroll at the edge reports no movement and never scrolls the outer page', async () => {
  await session.open('/');
  await session.page.evaluate(() => {
    document.body.innerHTML = '<section role="region" style="overflow:auto;height:40px"><div style="height:80px"></div></section>';
  });
  for (const [direction, moved] of [['up', false], ['down', true], ['down', false]]) {
    const snap = await session.observe();
    const reply = await session.scroll(snap.session, snap.version, snap.elements[0].ref, direction);
    assert.equal(reply.moved, moved);
    assert.equal(await session.page.evaluate(() => window.scrollY), 0);
  }
});

// Run both groups behind the same loopback and browser setup. A second test
// file would be an independent process even if the first before hook failed.
describe('floating preview', () => require('../test-support/floating-preview.cjs'));

async function controlDirectory(prefix) {
  const directory = await fsp.mkdtemp(path.join(os.tmpdir(), prefix));
  directories.push(directory);
  return directory;
}
