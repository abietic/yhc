import assert from 'node:assert/strict';
import test from 'node:test';
import { browserTakeoverStatus, createBrowserTakeoverView } from '../../internal/webui/assets/browser_takeover.mjs';

const origin = 'http://127.0.0.1:4173';

class Element {
  constructor() { this.hidden = false; this.disabled = false; this.textContent = ''; this.listeners = new Map(); }
  addEventListener(name, listener) { this.listeners.set(name, listener); }
  click() { this.listeners.get('click')?.(); }
}

function fixture() {
  const ids = ['browser-takeover', 'browser-takeover-target', 'browser-takeover-detail',
    'browser-takeover-action', 'browser-takeover-select', 'browser-takeover-status'];
  const nodes = new Map(ids.map(id => [id, new Element()]));
  const listeners = new Map();
  const document = {
    hidden: false,
    getElementById: id => nodes.get(id),
    addEventListener: (name, listener) => listeners.set(name, listener),
    removeEventListener() {},
  };
  const window = { addEventListener: () => {}, removeEventListener: () => {}, setInterval: () => 1, clearInterval: () => {} };
  return { nodes, document, window };
}

async function settled() { await new Promise(resolve => setImmediate(resolve)); }

test('browser takeover status accepts only the projected local session contract', () => {
  assert.deepEqual(browserTakeoverStatus({ state: 'unconfigured' }), { state: 'unconfigured' });
  assert.deepEqual(browserTakeoverStatus({
    state: 'paused', origin, page: '/settings', session: 's', epoch: 4,
  }), {
    state: 'paused', origin, page: '/settings', session: 's', epoch: 4,
  });
  assert.deepEqual(browserTakeoverStatus({
    state: 'active', origin, page: '/settings?token=secret', session: 's', epoch: 4,
  }).page, null);
  assert.deepEqual(browserTakeoverStatus({ state: 'active', origin: 'x', session: 's', epoch: -1 }), { state: 'unavailable' });
  assert.deepEqual(browserTakeoverStatus({ state: 'active', origin: 'x', page: '/', session: 's' }), { state: 'unavailable' });
});

test('browser takeover keeps reconnect available after a failed read and ignores a late read', async () => {
  let resolveFirst;
  const first = new Promise(resolve => { resolveFirst = resolve; });
  const calls = [];
  const bridge = { browserControl(action) {
    calls.push(action);
    if (calls.length === 1) return first;
    if (action === 'select') return Promise.resolve({ state: 'unconfigured' });
    return Promise.reject(new Error('not connected'));
  } };
  const { nodes, document, window } = fixture();
  const view = createBrowserTakeoverView({ bridge, document, window, pollInterval: 1 });
  nodes.get('browser-takeover-action').click();
  await settled();
  assert.equal(calls.at(-1), 'select');
  assert.equal(nodes.get('browser-takeover').hidden, false);
  assert.equal(nodes.get('browser-takeover-action').disabled, false);
  resolveFirst({ state: 'active', origin, page: '/', session: 'stale', epoch: 1 });
  await settled();
  assert.equal(view.status.state, 'unconfigured');
  assert.equal(nodes.get('browser-takeover-action').textContent, 'Connect');
  view.destroy();
});

test('browser takeover requires a fresh read after a failed write before it can resume', async () => {
  const responses = [
    { state: 'paused', origin, page: '/settings', session: 's', epoch: 2 },
    new Error('write disconnected'),
    { state: 'unavailable' },
  ];
  const calls = [];
  const bridge = { browserControl(action, binding) {
    calls.push({ action, binding });
    const result = responses.shift();
    return result instanceof Error ? Promise.reject(result) : Promise.resolve(result);
  } };
  const { nodes, document, window } = fixture();
  const view = createBrowserTakeoverView({ bridge, document, window });
  await settled();
  nodes.get('browser-takeover-action').click();
  await settled();
  await settled();
  assert.deepEqual(calls[1], { action: 'resume', binding: { session: 's', epoch: 2 } });
  assert.equal(calls[2].action, 'status');
  assert.equal(view.status.state, 'unavailable');
  assert.equal(nodes.get('browser-takeover-action').disabled, false);
  assert.equal(nodes.get('browser-takeover-select').hidden, true);
  view.destroy();
});
