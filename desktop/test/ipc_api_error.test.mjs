import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath, pathToFileURL } from 'node:url';
import vm from 'node:vm';

import { createTransport } from '../../internal/webui/assets/transport.mjs';

const mainPath = new URL('../main.cjs', import.meta.url);
const preloadPath = new URL('../preload.cjs', import.meta.url);
const rendererPath = new URL('../../internal/webui/assets/index.html', import.meta.url);
const mainRequire = createRequire(mainPath);
const message = 'settings changed elsewhere; reload before saving';
const permissionRequests = [
  ['getPermissionSettings', { scope: 'user' }, 'GET'],
  ['updatePermissionSettings', {
    scope: 'user', revision: 'a'.repeat(64),
    changes: [{ operation: 'add', action: 'deny', rule: 'Write' }],
  }, 'PATCH'],
];

// Electron copies plain return data, but only the message of a thrown Error
// survives either IPC or contextBridge. Model both boundaries independently.
async function copyBoundary(invoke) {
  try {
    return structuredClone(await invoke());
  } catch (error) {
    throw new Error(error.message);
  }
}

function controlledTimers() {
  const timers = [];
  return {
    timers,
    setTimeout(callback, delay) {
      const timer = { callback, delay, cleared: false };
      timers.push(timer);
      return timer;
    },
    clearTimeout(timer) {
      timer.cleared = true;
    },
    fire(index = 0) {
      const timer = timers[index];
      if (!timer.cleared) timer.callback();
    },
  };
}

function hostFixture(fetch, timers = globalThis, control = async (_directory, action) => ({
  state: action === 'pause' ? 'paused' : 'active', session: 'fixture-driver', epoch: 1,
}), switches = []) {
  let renderer = 'workbench';
  const ipcMessages = new EventEmitter();
  if (typeof control === 'string') { renderer = control; control = async (_directory, action) => ({ state: action === 'pause' ? 'paused' : 'active', session: 'fixture-driver', epoch: 1 }); }
  const handlers = new Map();
  const sender = { mainFrame: { url: pathToFileURL(fileURLToPath(rendererPath)).href } };
  class BrowserWindow extends EventEmitter {
    constructor(options) {
      super();
      this.options = options;
      this.webContents = new EventEmitter();
      this.webContents.session = { setPermissionCheckHandler() {}, setPermissionRequestHandler() {} };
      this.webContents.mainFrame = { url: 'file:///fixture/floating-preview/index.html' };
      this.webContents.setWindowOpenHandler = () => {};
    }
    async loadFile() {}
    setMenuBarVisibility() {}
    showInactive() {}
    isDestroyed() { return false; }
    destroy() { this.emit('closed'); }
    isFocused() { return false; }
    setFocusable() {}
    getBounds() { return {x:0, y:0, width:400, height:300}; }
    setBounds() {}
  }
  const electron = {
    nativeTheme: {},
    app: { commandLine: {hasSwitch: name => switches.includes(name)}, requestSingleInstanceLock: () => false, quit: () => {} },
    ipcMain: { handle: (channel, handler) => handlers.set(channel, handler) },
    BrowserWindow,
    screen: { getDisplayMatching: () => ({workArea:{x:0, y:0, width:1000, height:800}}) },
  };
  const context = vm.createContext({
    require: (name) => {
      if (name === 'electron') return electron;
      if (name === 'node:child_process') {
        return { spawn: () => assert.fail('fixture must not launch a backend') };
      }
      if (typeof name === 'string' && name.endsWith('/browser_control.cjs')) {
        return { browserControl: control, previewFrame: async () => ({}), previewInput: async () => {}, releasePreviewInput: async () => {} };
      }
      return mainRequire(name);
    },
    __dirname: path.dirname(fileURLToPath(mainPath)),
    process: { platform: 'darwin', env: {} },
    fetch,
    URL: globalThis.URL,
    TextDecoder,
    AbortController: globalThis.AbortController,
    setTimeout: timers.setTimeout,
    clearTimeout: timers.clearTimeout,
    fixtureSender: sender,
    fixtureRenderer: renderer,
  });
  vm.runInContext(readFileSync(mainPath, 'utf8'), context, { filename: 'main.cjs' });
  vm.runInContext(`
    bootstrap = { url: 'http://fixture.invalid', token: 'fixture-only-token' };
    mainWindow = { isDestroyed: () => false, webContents: fixtureSender, getBounds: () => ({x:0, y:0, width:900, height:800}) };
    const mounted = rendererPath(fixtureRenderer);
    windowRendererPaths.set(mainWindow, mounted);
    fixtureSender.mainFrame = { url: pathToFileURL(mounted).href };
  `, context);
  let bridge;
  vm.runInNewContext(readFileSync(preloadPath, 'utf8'), {
    process: {argv:[]},
    crypto: globalThis.crypto,
    require: (name) => {
      assert.equal(name, 'electron', 'sandboxed preload must use only Electron');
      return {
        contextBridge: {
          exposeInMainWorld: (name, value) => {
            assert.equal(name, 'yhcDesktop');
            assert.equal(Object.isFrozen(value), true);
            bridge = Object.fromEntries(Object.entries(value).map(([key, invoke]) => [
              key, typeof invoke === 'function' && key !== 'onEventStream'
                ? (...args) => copyBoundary(() => invoke(...args)) : invoke,
            ]));
          },
        },
        ipcRenderer: {
          on: ipcMessages.on.bind(ipcMessages),
          removeListener: ipcMessages.removeListener.bind(ipcMessages),
          invoke: (channel, ...args) => copyBoundary(() => {
            assert.equal(typeof handlers.get(channel), 'function', channel);
            return handlers.get(channel)({ sender, senderFrame: sender.mainFrame }, ...args);
          }),
        },
      };
    },
  }, { filename: 'preload.cjs' });
  return { bridge, handlers, sender, ipcMessages, nativeTheme: electron.nativeTheme,
    createWindow: renderer => {
      context.rendererToOpen = renderer;
      return vm.runInContext('bootstrap = rendererToOpen ? { desktopRenderer: rendererToOpen } : null; createWindow().options', context);
    },
    watching: () => vm.runInContext('floatingPreview.watching()', context) };
}

function backendReply(value) {
  return { ok: true, status: 200, json: async () => value };
}

async function withTransport(bridge, invoke) {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'window');
  globalThis.window = { yhcDesktop: bridge };
  try {
    return await invoke(createTransport());
  } finally {
    if (descriptor) Object.defineProperty(globalThis, 'window', descriptor);
    else delete globalThis.window;
  }
}

async function withBrowserTransport(fetch, timers, invoke) {
  const originals = new Map(['window', 'fetch', 'setTimeout', 'clearTimeout'].map((key) => [
    key, Object.getOwnPropertyDescriptor(globalThis, key),
  ]));
  Object.defineProperties(globalThis, {
    window: { configurable: true, writable: true, value: { location: { origin: 'http://fixture.invalid' } } },
    fetch: { configurable: true, writable: true, value: fetch },
    setTimeout: { configurable: true, writable: true, value: timers.setTimeout },
    clearTimeout: { configurable: true, writable: true, value: timers.clearTimeout },
  });
  try {
    return await invoke(createTransport());
  } finally {
    for (const [key, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  }
}

test('late Desktop IPC stops and queued frames belong only to the old subscription', async () => {
  const pending = [];
  const { bridge, handlers, sender, ipcMessages } = hostFixture(async () => ({
    status: 200, ok: true,
    body: new ReadableStream({ start: controller => { pending.push(controller); } }),
  }));
  const frames = [];
  Object.assign(sender, {
    id: 19, once() {}, isDestroyed: () => false,
    send: (channel, payload) => frames.push(() => ipcMessages.emit(channel, {}, structuredClone(payload))),
  });
  const received = [];
  const unsubscribe = bridge.onEventStream(payload => received.push(payload.event?.id || payload.kind));
  const stop = handlers.get('app:events-stop');
  let releaseStop;
  handlers.set('app:events-stop', (...args) => new Promise(resolve => {
    releaseStop = () => resolve(stop(...args));
  }));
  const emit = async (index, id) => {
    const data = JSON.stringify({ session_id: 's', id, type: 'assistant' });
    pending[index].enqueue(new TextEncoder().encode('data: ' + data + '\n\n'));
    await new Promise(resolve => setImmediate(resolve));
  };
  await bridge.startEvents('s', 80);
  await emit(0, 81);
  assert.equal(frames.length, 1);
  const stopped = bridge.stopEvents('s');
  await bridge.startEvents('s', 2);
  releaseStop();
  await stopped;
  await emit(1, 3);
  pending.forEach(controller => controller.close());
  await new Promise(resolve => setImmediate(resolve));
  frames.forEach(send => send());
  unsubscribe();
  assert.deepEqual(received, [3, 'closed']);
});

for (const surface of ['Desktop', 'Web']) {
  test(surface + ' reports the event log bounds for a cursor ahead of a reopened session', async () => {
    const gap = { earliest: 1, latest: 4 };
    const fetchGap = async () => ({ status: 409, json: async () => gap });
    const check = async transport => {
      assert.deepEqual(await transport.startEvents('session-1', 81), { status: 'gap', gap });
    };
    if (surface === 'Desktop') {
      const { bridge, sender } = hostFixture(fetchGap);
      Object.assign(sender, { id: 17, once() {} });
      await withTransport(bridge, check);
    } else {
      await withBrowserTransport(fetchGap, globalThis, check);
    }
  });

  test(surface + ' drops buffered frames from a superseded stream on reconnect', async () => {
    // Resolve the old read after abort. An abort cannot retract a read which
    // already fulfilled, even if the next stream uses the very same session ID.
    const pending = [];
    const received = [];
    const fetchStream = async () => ({
      status: 200, ok: true,
      body: new ReadableStream({start: controller => { pending.push(controller); }}),
    });
    const run = async transport => {
      const sessionID = 'session-1';
      await transport.startEvents(sessionID, 3);
      await transport.startEvents(sessionID, 3);
      for (const [index, id] of [99, 4].entries()) {
        const data = JSON.stringify({session_id: sessionID, id, type: 'assistant'});
        pending[index].enqueue(new TextEncoder().encode('data: ' + data + '\n\n'));
        pending[index].close();
      }
      await new Promise(resolve => setImmediate(resolve));
      assert.deepEqual(received.map(payload => payload.event?.id || payload.kind), [4, 'closed']);
    };
    if (surface === 'Desktop') {
      const {bridge, sender} = hostFixture(fetchStream);
      Object.assign(sender, {
        id: 17, once() {}, isDestroyed: () => false,
        send: (_channel, payload) => received.push(payload),
      });
      await withTransport(bridge, run);
    } else {
      await withBrowserTransport(fetchStream, globalThis, async transport => {
        transport.onEventStream(payload => received.push(payload));
        await run(transport);
      });
    }
  });
}

function failureResponse(code = 'settings_conflict', status = 409) {
  return {
    ok: false, status,
    json: async () => ({ error: { message, code, private_detail: 'private-sentinel' } }),
  };
}

test('macOS reserves one inset title area before startup and when reopening either renderer', () => {
  for (const renderer of [null, 'sessions', 'workbench']) {
    const { createWindow } = hostFixture();
    const options = createWindow(renderer);
    assert.equal(options.titleBarStyle, 'hiddenInset');
    assert.deepEqual({ ...options.trafficLightPosition }, { x: 16, y: 22 });
  }
});

test('only the mounted workbench can set a light or dark native appearance', async () => {
  const { bridge, handlers, sender, nativeTheme } = hostFixture();
  for (const scheme of ['dark', 'light']) {
    await bridge.setColorScheme(scheme);
    assert.equal(nativeTheme.themeSource, scheme);
  }
  await assert.rejects(bridge.setColorScheme('system'), /Invalid color scheme/);
  assert.throws(() => handlers.get('app:color-scheme')({ sender, senderFrame: {} }, 'dark'), /Untrusted/);
  assert.equal(nativeTheme.themeSource, 'light');
});

test('only the mounted sessions frame may read the saved-session catalog', async () => {
  const requests = [];
  const { bridge, handlers, sender } = hostFixture(async (url, options) => {
    requests.push([new URL(url).pathname, options.method]);
    return { ok: true, status: 200, json: async () => ({ sessions: [] }) };
  }, globalThis, 'sessions');
  assert.deepEqual(await bridge.api('listDurableSessions', { limit: 50 }), { sessions: [] });
  assert.deepEqual(requests, [['/v1/durable-sessions', 'GET']]);
  await assert.rejects(bridge.setColorScheme('dark'), /unavailable in this Desktop renderer/);
  await assert.rejects(bridge.api('createSession'), /unavailable in this Desktop renderer/);
  await assert.rejects(bridge.api('listWorkbenchPanels'), /unavailable in this Desktop renderer/);
  await assert.rejects(bridge.apiResult('updateSettings'), /unavailable in this Desktop renderer/);
  await assert.rejects(bridge.selectWorkspace(), /unavailable in this Desktop renderer/);
  await assert.rejects(bridge.selectPreviewChat(''), /unavailable in this Desktop renderer/);
  const list = handlers.get('app:api');
  assert.throws(() => list({ sender, senderFrame: { ...sender.mainFrame } }, 'listDurableSessions'), /Untrusted Desktop frame/);
  sender.mainFrame.url = 'about:blank';
  assert.throws(() => list({ sender, senderFrame: sender.mainFrame }, 'listDurableSessions'), /Untrusted Desktop frame/);
  assert.equal(requests.length, 1);
});

test('renderer retains HTTP error code and status across IPC and contextBridge', async () => {
  const { bridge } = hostFixture(async () => failureResponse());
  await withTransport(bridge, async (transport) => {
    await assert.rejects(transport.api('updateSettings', {
      scope: 'user', revision: 'fixture-revision', changes: { model: 'fixture-model' },
    }), (error) => {
      assert.equal(error.message, message);
      assert.equal(error.code, 'settings_conflict');
      assert.equal(error.status, 409);
      assert.deepEqual(Object.keys(error).sort(), ['code', 'status']);
      return true;
    });
  });
});

test('structured API projects only public fields and leaves legacy API unchanged', async () => {
  const { bridge } = hostFixture(async () => failureResponse());
  assert.equal(typeof bridge.apiResult, 'function');
  assert.deepEqual(await bridge.apiResult('getSettings', { scope: 'user' }), {
    ok: false, error: { message, code: 'settings_conflict', status: 409 },
  });
  await assert.rejects(bridge.api('getSettings', { scope: 'user' }), (error) => {
    assert.equal(error.message, message);
    assert.equal(error.code, undefined);
    return true;
  });
});

test('success data and 204 null round trip without changing legacy API results', async () => {
  for (const [status, value] of [[200, { sessions: [] }], [204, null]]) {
    const { bridge } = hostFixture(async () => ({
      ok: true, status, json: async () => value,
    }));
    assert.deepEqual(await bridge.api('listSessions'), value);
    assert.deepEqual(await bridge.apiResult('listSessions'), { ok: true, value });
    await withTransport(bridge, async (transport) => {
      assert.deepEqual(await transport.api('listSessions'), value);
    });
  }
});

test('chat browser keeps preview and TextEdit control on the private socket, and PATCHes only a fresh Chrome lease', async () => {
  const preview = {id:'preview', kind:'preview', state:'active', floating:false, directory:'/fixture/preview', session:'driver', epoch:1};
  const textedit = {id:'textedit', kind:'textedit', state:'active', floating:true, directory:'/fixture/textedit', session:'native', epoch:2};
  const chrome = {id:'chrome-connection', kind:'chrome', state:'ready', floating:true, directory:'/fixture/chrome', session:'chrome-browser', epoch:3};
  const requests = [];
  const controls = [];
  let phase = 'preview';
  const { bridge } = hostFixture(async (_url, init) => {
    requests.push({method:init.method, body:init.body});
    if (phase === 'chrome' && init.method === 'PATCH') return backendReply({...chrome, state:'paused', epoch:4});
    return backendReply(phase === 'preview' ? preview : phase === 'textedit' ? textedit : chrome);
  }, globalThis, async (directory, action, binding, kind) => {
    controls.push({directory, action, binding, kind});
    if (kind === 'chrome') return {state:'active', session:'viewer', epoch:0, origin:'https://example.test', page:'/second'};
    return {state: action === 'pause' ? 'paused' : 'active', session:'fixture-driver', epoch:9};
  });
  await bridge.selectPreviewChat('A');

  await bridge.chatBrowser('pause', 'A', {session:'driver', epoch:1});
  assert.deepEqual(requests.map(request => request.method), ['GET']);
  assert.deepEqual(controls.at(-1), {directory:'/fixture/preview', action:'pause', binding:{session:'driver', epoch:1}, kind:'preview'});

  phase = 'textedit'; requests.length = 0;
  await bridge.chatBrowser('watch', 'A', 'textedit');
  assert.deepEqual(requests.map(request => request.method), ['GET']);
  assert.deepEqual(controls.at(-1), {directory:'/fixture/textedit', action:'status', binding:'textedit', kind:'textedit'});

  phase = 'chrome'; requests.length = 0;
  await assert.rejects(
    bridge.chatBrowser('pause', 'A', {session:'stale-browser', epoch:3}),
    /Refresh the selected Chrome tab/,
  );
  assert.deepEqual(requests.map(request => request.method), ['GET']);

  requests.length = 0;
  const paused = await bridge.chatBrowser('pause', 'A', {session:'chrome-browser', epoch:3});
  assert.deepEqual(requests.map(request => request.method), ['GET', 'PATCH']);
  assert.deepEqual(JSON.parse(requests[1].body), {id:'chrome-browser', epoch:3, action:'pause'});
  assert.deepEqual(controls.slice(2), [{directory:'/fixture/chrome', action:'status', binding:undefined, kind:'chrome'}]);
  assert.equal(paused.state, 'paused');
  assert.equal(paused.epoch, 4, 'only the backend owns Chrome control');
  assert.equal(paused.origin + paused.page, 'https://example.test/second');
});

test('both API channels retain sender, operation and native picker restrictions', async () => {
  let requests = 0;
  const { bridge, handlers, sender } = hostFixture(async () => {
    requests++;
    assert.fail('rejected requests must not reach the backend');
  });
  for (const channel of ['app:api', 'app:api-result']) {
    assert.equal(typeof handlers.get(channel), 'function');
    await assert.rejects(async () => handlers.get(channel)(
      { sender: {} }, 'listSessions', {},
    ), /untrusted desktop IPC sender/);
  }
  for (const operation of ['createWorkspace', '/v1/settings', 'unknownOperation']) {
    await assert.rejects(bridge.api(operation, { cwd: '/fixture/not-a-workspace' }));
    const result = await bridge.apiResult(operation, { cwd: '/fixture/not-a-workspace' });
    assert.equal(result.ok, false);
    assert.equal(typeof result.error.message, 'string');
    assert.equal(Object.keys(result.error).length, 1);
  }
  assert.equal(requests, 0);
  assert.ok(sender);
});

test('unknown backend failures do not project private network details', async () => {
  const { bridge } = hostFixture(async () => {
    throw new Error('private-network-sentinel', { cause: { token: 'private-token' } });
  });
  const result = await bridge.apiResult('listSessions');
  assert.deepEqual(result, {
    ok: false, error: { message: 'desktop backend request failed' },
  });
});

test('invalid backend error codes are not copied into the structured result', async () => {
  const { bridge } = hostFixture(async () => failureResponse('private-code/invalid'));
  assert.deepEqual(await bridge.apiResult('listSessions'), {
    ok: false, error: { message, status: 409 },
  });
});

test('settings IPC aborts after the fixed deadline and exposes only the public timeout result', async () => {
  const clock = controlledTimers();
  let signal;
  const { bridge } = hostFixture((_url, init) => new Promise((resolve, reject) => {
    signal = init.signal;
    signal.addEventListener('abort', () => reject(Object.assign(new Error('private abort detail'), { name: 'AbortError' })));
  }), clock);
  const pending = bridge.apiResult('updateSettings', {
    scope: 'user', revision: 'fixture-revision', changes: { model: 'fixture-model' },
  });
  assert.equal(clock.timers.length, 1);
  assert.equal(clock.timers[0].delay, 15_000);
  assert.ok(signal);
  clock.fire();
  assert.deepEqual(await pending, {
    ok: false,
    error: { message: 'Settings request timed out. Reload before saving.', code: 'settings_timeout' },
  });
  assert.equal(clock.timers[0].cleared, true);
});

test('network errors cannot impersonate a locally-owned settings deadline', async () => {
  const networkError = new Error('private-network-sentinel');
  networkError.code = 'settings_timeout';
  const { bridge } = hostFixture(async () => { throw networkError; });
  assert.deepEqual(await bridge.apiResult('listSessions'), {
    ok: false,
    error: { message: 'desktop backend request failed' },
  });

  const clock = controlledTimers();
  const { bridge: bounded } = hostFixture(async (_url, init) => {
    assert.equal(init.signal, undefined);
    return { ok: true, status: 200, json: async () => ({ sessions: [] }) };
  }, clock);
  assert.deepEqual(await bounded.apiResult('listSessions'), { ok: true, value: { sessions: [] } });
  assert.equal(clock.timers.length, 0);
});

test('settings IPC aborts a hanging response body after the fixed deadline', async () => {
  const clock = controlledTimers();
  let signal;
  let markBodyStarted;
  const bodyStarted = new Promise((resolve) => { markBodyStarted = resolve; });
  const { bridge } = hostFixture(async (_url, init) => {
    signal = init.signal;
    return {
      ok: true,
      status: 200,
      json: () => new Promise((resolve, reject) => {
        markBodyStarted();
        signal.addEventListener('abort', () => reject(Object.assign(
          new Error('private response body abort'), { name: 'AbortError' },
        )));
      }),
    };
  }, clock);
  const pending = bridge.apiResult('getSettings', { scope: 'user' });
  await bodyStarted;
  assert.ok(signal);
  assert.equal(clock.timers.length, 1);
  clock.fire();
  assert.deepEqual(await pending, {
    ok: false,
    error: { message: 'Settings request timed out. Reload before saving.', code: 'settings_timeout' },
  });
  assert.equal(clock.timers[0].cleared, true);
});

test('browser settings requests abort after the fixed deadline and retain it through response JSON', async () => {
  const clock = controlledTimers();
  let signal;
  await withBrowserTransport((_url, init) => new Promise((resolve, reject) => {
    signal = init.signal;
    signal.addEventListener('abort', () => reject(Object.assign(new Error('private abort detail'), { name: 'AbortError' })));
  }), clock, async (transport) => {
    const pending = transport.api('updateSettings', {
      scope: 'user', revision: 'fixture-revision', changes: { model: 'fixture-model' },
    });
    assert.equal(clock.timers.length, 1);
    assert.equal(clock.timers[0].delay, 15_000);
    assert.ok(signal);
    clock.fire();
    await assert.rejects(pending, (error) => {
      assert.equal(error.message, 'Settings request timed out. Reload before saving.');
      assert.equal(error.code, 'settings_timeout');
      assert.equal(error.status, undefined);
      return true;
    });
    assert.equal(clock.timers[0].cleared, true);
  });

  const bodyClock = controlledTimers();
  let bodySignal;
  let markBrowserBodyStarted;
  const browserBodyStarted = new Promise((resolve) => { markBrowserBodyStarted = resolve; });
  await withBrowserTransport(async (_url, init) => {
    bodySignal = init.signal;
    return {
      ok: true,
      status: 200,
      json: () => new Promise((resolve, reject) => {
        markBrowserBodyStarted();
        bodySignal.addEventListener('abort', () => reject(Object.assign(
          new Error('private response body abort'), { name: 'AbortError' },
        )));
      }),
    };
  }, bodyClock, async (transport) => {
    const pending = transport.api('getSettings', { scope: 'user' });
    await browserBodyStarted;
    assert.ok(bodySignal);
    assert.equal(bodyClock.timers.length, 1);
    bodyClock.fire();
    await assert.rejects(pending, (error) => {
      assert.equal(error.message, 'Settings request timed out. Reload before saving.');
      assert.equal(error.code, 'settings_timeout');
      assert.equal(error.status, undefined);
      return true;
    });
    assert.equal(bodyClock.timers[0].cleared, true);
  });

  const responseClock = controlledTimers();
  let finishJSON;
  await withBrowserTransport(async () => ({
    ok: true,
    status: 200,
    json: () => new Promise((resolve) => { finishJSON = resolve; }),
  }), responseClock, async (transport) => {
    const pending = transport.api('getSettings', { scope: 'user' });
    await Promise.resolve(); await Promise.resolve();
    assert.equal(responseClock.timers.length, 1);
    assert.equal(responseClock.timers[0].cleared, false);
    finishJSON({ scope: 'user' });
    assert.deepEqual(await pending, { scope: 'user' });
    assert.equal(responseClock.timers[0].cleared, true);
  });
});

test('permission settings GET and PATCH abort both fetch and response JSON on Desktop and Web', async () => {
  for (const surface of ['desktop', 'web']) {
    for (const [operation, payload, method] of permissionRequests) {
      for (const phase of ['fetch', 'body']) {
        const clock = controlledTimers();
        let signal;
        let markStarted;
        const started = new Promise((resolve) => { markStarted = resolve; });
        const blocked = (init) => new Promise((_resolve, reject) => {
          signal = init.signal;
          markStarted();
          signal?.addEventListener('abort', () => reject(Object.assign(
            new Error('private permission timeout detail'), { name: 'AbortError' },
          )));
        });
        const fetch = (url, init) => {
          assert.equal(new URL(url, 'http://fixture.invalid').pathname, '/v1/permission-settings');
          assert.equal(init.method, method);
          if (phase === 'fetch') return blocked(init);
          return Promise.resolve({ ok: true, status: 200, json: () => blocked(init) });
        };
        const exercise = async (request) => {
          const pending = request();
          await started;
          assert.ok(signal instanceof AbortSignal);
          assert.equal(signal.aborted, false);
          assert.equal(clock.timers.length, 1);
          assert.equal(clock.timers[0].delay, 15_000);
          clock.fire();
          if (surface === 'desktop') {
            assert.deepEqual(await pending, {
              ok: false,
              error: { message: 'Settings request timed out. Reload before saving.', code: 'settings_timeout' },
            });
          } else {
            await assert.rejects(pending, (error) => {
              assert.equal(error.message, 'Settings request timed out. Reload before saving.');
              assert.equal(error.code, 'settings_timeout');
              assert.equal(error.status, undefined);
              return true;
            });
          }
          assert.equal(signal.aborted, true);
          assert.equal(clock.timers[0].cleared, true);
        };
        if (surface === 'desktop') {
          const { bridge } = hostFixture(fetch, clock);
          await exercise(() => bridge.apiResult(operation, payload));
        } else {
          await withBrowserTransport(fetch, clock, async (transport) => {
            await exercise(() => transport.api(operation, payload));
          });
        }
      }
    }
  }
});

test('renderer rejects malformed result envelopes without using the legacy route', async () => {
  for (const result of [
    null, {}, { ok: true }, { ok: 'false', value: null },
    { ok: false, error: {} },
    { ok: false, error: { message: 'failure', code: 'invalid/code' } },
    { ok: false, error: { message: 'failure', status: 200 } },
  ]) {
    await withTransport({
      apiResult: async () => result,
      api: () => assert.fail('invalid result must not retry a mutation'),
    }, async (transport) => {
      await assert.rejects(transport.api('listSessions'), /invalid desktop API result/);
    });
  }
});

test('renderer supports an older bridge without apiResult', async () => {
  await withTransport({
    api: async (operation, payload) => ({ operation, payload }),
  }, async (transport) => {
    assert.deepEqual(await transport.api('listSessions', { limit: 10 }), {
      operation: 'listSessions', payload: { limit: 10 },
    });
  });
});

test('a stalled panel catalog aborts on Desktop and Web so the next refresh can run', async () => {
  const pendingFetch = (_url, { signal }) => new Promise((_resolve, reject) => {
    signal.addEventListener('abort', () => reject(new Error('aborted')));
  });
  const hostClock = controlledTimers();
  const { bridge } = hostFixture(pendingFetch, hostClock);
  const pending = bridge.apiResult('listWorkbenchPanels');
  assert.equal(hostClock.timers[0].delay, 15_000);
  hostClock.fire();
  assert.deepEqual(await pending, { ok: false, error: { message: 'desktop backend request failed' } });
  assert.equal(hostClock.timers[0].cleared, true);

  const webClock = controlledTimers();
  await withBrowserTransport(pendingFetch, webClock, async (transport) => {
    const request = transport.api('listWorkbenchPanels');
    assert.equal(webClock.timers[0].delay, 15_000);
    webClock.fire();
    await assert.rejects(request, /aborted/);
    assert.equal(webClock.timers[0].cleared, true);
  });
});

test('manual window preview switch changes only automatic viewing after handback', async () => {
  for (const manual of [false, true]) {
    const entry = {id:'window', session:'window-session', epoch:4, kind:'computer',
      state:'paused', floating:true, directory:'/fixture/native'};
    const requests = [];
    const {bridge, watching} = hostFixture(async (_url, init) => {
      requests.push(init.method);
      if (init.method === 'PATCH') {
        assert.deepEqual(JSON.parse(init.body), {id:entry.session, epoch:4, action:'resume'});
        entry.state = 'ready';
        entry.epoch = 5;
      }
      return backendReply(entry);
    }, globalThis, undefined, manual ? ['manual-window-preview'] : []);
    await bridge.selectPreviewChat('A');
    const result = await bridge.chatComputer('resume', 'A', {session:entry.session, epoch:4});
    assert.equal(result.state, 'ready');
    assert.deepEqual(requests, ['GET', 'PATCH']);
    assert.equal(watching(), !manual);
    await assert.rejects(bridge.chatComputer('watch', 'A', 'stale'));
    assert.equal(watching(), !manual);
    await bridge.chatComputer('watch', 'A', entry.id);
    assert.equal(watching(), true);
    await bridge.selectPreviewChat('B');
    assert.equal(watching(), false);
  }
});
