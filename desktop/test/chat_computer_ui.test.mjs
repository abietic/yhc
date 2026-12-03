import assert from 'node:assert/strict';
import test from 'node:test';
import { createChatComputerView } from '../../internal/webui/assets/chat_computer.mjs';

class Element {
  constructor() { this.hidden = false; this.disabled = false; this.textContent = ''; this.listeners = new Map(); }
  addEventListener(k, f) { this.listeners.set(k, f); }
  click() { this.listeners.get('click')?.(); }
}

function fixture() {
  const ids = ['chat-computer', 'chat-computer-target', 'chat-computer-detail', 'chat-computer-status', 'chat-computer-computer', 'chat-computer-textedit', 'chat-computer-refresh', 'chat-computer-watch', 'chat-computer-control', 'chat-computer-disconnect'];
  const nodes = new Map(ids.map(id => [id, new Element()]));
  const listeners = new Map();
  return { nodes, document: { hidden: false, getElementById: id => nodes.get(id), addEventListener: (n, f) => listeners.set(n, f), removeEventListener() { } }, window: { addEventListener() { }, removeEventListener() { }, setTimeout: () => 1, clearTimeout() { } } };
}

async function settled() { await new Promise(resolve => setImmediate(resolve)); }
test('computer use mounts independently, uses only opaque window selection, and pauses with its binding', async () => {
  const { nodes, document, window } = fixture();
  const calls = [];
  let state = 'ready';
  let epoch = 4;
  const bridge = { computerSupported: true, chatComputer: async (action, sessionID, value) => {
      calls.push({ action, sessionID, value });
      if (action === 'pause') {
        state = 'paused';
        epoch++;
      }
      return { state, kind: 'computer', id: 'window-token', session: 'driver', epoch, floating: true };
    } };
  const view = createChatComputerView({ bridge, document, window, sessionID: () => 'A', isCurrent: () => true });
  nodes.get('chat-computer-computer').click();
  await settled();
  assert.deepEqual(calls[0], { action: 'computer', sessionID: 'A', value: undefined });
  assert.equal(nodes.get('chat-computer-watch').hidden, false);
  nodes.get('chat-computer-control').click();
  await settled();
  assert.deepEqual(calls[1], { action: 'pause', sessionID: 'A', value: { session: 'driver', epoch: 4 } });
  assert.equal(nodes.get('chat-computer-control').textContent, 'Resume agent');
  assert.equal(nodes.get('chat-computer-watch').hidden, true);
});
test('computer use drops a stale receipt after a chat switch and stopping it does not call browser controls', async () => {
  const { nodes, document, window } = fixture();
  let selected = 'A';
  let resolve;
  const calls = [];
  const bridge = { computerSupported: true, chatComputer(action, sessionID, value) { calls.push({ action, sessionID, value }); return new Promise(r => { resolve = r; }); } };
  const view = createChatComputerView({ bridge, document, window, sessionID: () => selected, isCurrent: () => true });
  nodes.get('chat-computer-textedit').click();
  await settled();
  selected = 'B';
  view.show();
  resolve({ state: 'active', kind: 'textedit', id: 'doc', session: 'driver', epoch: 0 });
  await settled();
  assert.deepEqual(view.status, { state: 'none' });
  nodes.get('chat-computer-refresh').click();
  await settled();
  assert.deepEqual(calls[1], { action: 'status', sessionID: 'B', value: undefined });
});
test('computer panel remains hidden without the explicitly supported bridge', () => {
  const { nodes, document, window } = fixture();
  createChatComputerView({ bridge: { chatComputer: async () => ({ state: 'none' }) }, document, window, sessionID: () => 'A', isCurrent: () => true });
  assert.equal(nodes.get('chat-computer').hidden, true);
});
