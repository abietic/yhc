import assert from 'node:assert/strict';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';
import { readFile } from 'node:fs/promises';

const require = createRequire(import.meta.url);
const { createRendererWindowLoader, desktopRenderer, rendererPath } = require('../renderer.cjs');

test('desktop renderer selection is closed over trusted built-ins', () => {
  assert.equal(desktopRenderer(), 'workbench');
  assert.equal(desktopRenderer('sessions'), 'sessions');
  for (const value of ['', 'remote', 1, null]) assert.throws(() => desktopRenderer(value), /invalid desktop renderer/);
});

test('renderer paths remain within packaged or development resources', () => {
  assert.equal(rendererPath({ name: 'workbench', packaged: true, resourcesPath: '/resources', desktopPath: '/desktop' }), path.join('/resources', 'webui', 'index.html'));
  assert.equal(rendererPath({ name: 'sessions', packaged: true, resourcesPath: '/resources', desktopPath: '/desktop' }), path.join('/resources', 'desktop-renderers', 'sessions', 'index.html'));
  assert.equal(rendererPath({ name: 'sessions', packaged: false, resourcesPath: '/resources', desktopPath: '/desktop' }), path.join('/desktop', 'renderers', 'sessions', 'index.html'));
});

test('renderer loader snapshots the selected trusted path for each window', async () => {
  let main;
  const recorded = new WeakMap();
  const paths = [];
  const window = {
    isDestroyed: () => false,
    once: () => {},
    loadFile: async pathname => paths.push(pathname),
    show: () => {},
  };
  main = window;
  const load = createRendererWindowLoader({
    currentWindow: () => main,
    pathFor: name => `/trusted/${desktopRenderer(name)}.html`,
    record: (target, pathname) => recorded.set(target, pathname),
    ready: target => target.show(),
  });
  await load(window, 'sessions');
  assert.deepEqual(paths, ['/trusted/sessions.html']);
  assert.equal(recorded.get(window), '/trusted/sessions.html');
  main = null;
  await assert.rejects(() => load(window, 'workbench'), /Desktop window is unavailable/);
});

test('sessions renderer reads bounded saved-session pages through the existing bridge', async () => {
  const source = await readFile(new URL('../renderers/sessions/sessions.mjs', import.meta.url), 'utf8');
  assert.match(source, /yhcDesktop\.api\('listDurableSessions'/);
  assert.match(source, /next_cursor/);
  assert.match(source, /has_more/);
  assert.doesNotMatch(source, /createSession|closeSession|submitTurn|cancelTurn/);
});
