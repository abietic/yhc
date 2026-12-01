import assert from 'node:assert/strict';
import test from 'node:test';
import { chatBrowserStatus, createChatBrowserView, parsePreviewPort } from '../../internal/webui/assets/chat_browser.mjs';

class Element { constructor() { this.hidden = false; this.disabled = false; this.textContent = ''; this.value = '3000'; this.listeners = new Map(); } addEventListener(k, f) { this.listeners.set(k, f); } click() { this.listeners.get('click')?.(); } }
function fixture() { const ids = ['chat-browser', 'chat-browser-target', 'chat-browser-detail', 'chat-browser-status', 'chat-browser-port', 'chat-browser-preview', 'chat-browser-chrome', 'chat-browser-textedit', 'chat-browser-refresh', 'chat-browser-control', 'chat-browser-watch', 'chat-browser-disconnect']; const nodes = new Map(ids.map(id => [id, new Element()])); const listeners = new Map(); return { nodes, document: { hidden: false, getElementById: id => nodes.get(id), addEventListener: (n, f) => listeners.set(n, f), removeEventListener() {} }, window: { addEventListener() {}, removeEventListener() {}, setInterval: () => 1, clearInterval() {} } }; }
async function settled() { await new Promise(resolve => setImmediate(resolve)); }

test('chat browser validates response ownership and ports', () => {
  assert.deepEqual(chatBrowserStatus({ state: 'active', kind: 'preview', id: 'browser', session: 's', epoch: 2, origin: 'http://127.0.0.1:3000', page: '/?secret' }), { state: 'active', kind: 'preview', id: 'browser', session: 's', epoch: 2, origin: 'http://127.0.0.1:3000' });
  assert.deepEqual(chatBrowserStatus({ state: 'unavailable', id: 'stale' }), { state: 'unavailable', id: 'stale' });
  assert.deepEqual(chatBrowserStatus({ state: 'active', kind: 'textedit', id: 'document', session: 'native', epoch: 0, floating: true, origin: 'file:///private/document.txt' }), { state: 'active', kind: 'textedit', id: 'document', session: 'native', epoch: 0, floating: true });
  assert.deepEqual(chatBrowserStatus({ state: 'ready', kind: 'chrome', id: 'chrome', floating: true, origin: 'https://example.com' }), { state: 'ready', kind: 'chrome', id: 'chrome', floating: true, origin: 'https://example.com' });
  assert.equal(parsePreviewPort('080'), null); assert.equal(parsePreviewPort('3000x'), null); assert.equal(parsePreviewPort('65536'), null); assert.equal(parsePreviewPort('4173'), 4173);
});

test('chat browser binds an action and its late receipt to the selected chat', async () => {
  const calls = []; const { nodes, document, window } = fixture(); let selected = 'A'; let resolve;
  const bridge = { chatBrowser(action, sessionID, value) { calls.push({ action, sessionID, value }); return new Promise(r => { resolve = r; }); } };
  const view = createChatBrowserView({ bridge, document, window, sessionID: () => selected, isCurrent: () => true });
  nodes.get('chat-browser-preview').click(); await settled();
  assert.deepEqual(calls[0], { action: 'preview', sessionID: 'A', value: 3000 });
  selected = 'B'; view.show(); resolve({ state: 'active', kind: 'preview', id: 'a-browser', session: 'driver', epoch: 1 }); await settled();
  assert.deepEqual(view.status, { state: 'none' });
  nodes.get('chat-browser-refresh').click(); await settled();
  assert.equal(calls[1].action, 'status'); assert.equal(calls[1].sessionID, 'B');
});

test('ready and unavailable states remain safe, refreshable and disconnect by browser id', async () => {
  const calls = []; const { nodes, document, window } = fixture();
  const responses = [{ state: 'ready', kind: 'chrome', id: 'chrome-1' }, { state: 'unavailable', id: 'chrome-1' }, { state: 'none' }];
  const bridge = { chatBrowser(action, sessionID, value) { calls.push({ action, sessionID, value }); return Promise.resolve(responses.shift()); } };
  const view = createChatBrowserView({ bridge, document, window, sessionID: () => 'A', isCurrent: () => true });
  nodes.get('chat-browser-chrome').click(); await settled();
  assert.equal(view.status.state, 'ready'); assert.equal(nodes.get('chat-browser-preview').disabled, true);
  nodes.get('chat-browser-refresh').click(); await settled();
  assert.equal(view.status.state, 'unavailable'); assert.match(nodes.get('chat-browser-detail').textContent, /unavailable/);
  nodes.get('chat-browser-disconnect').click(); await settled();
  assert.deepEqual(calls.at(-1), { action: 'disconnect', sessionID: 'A', value: 'chrome-1' });
});

test('failure and destroy discard old browser receipts', async () => {
  const { nodes, document, window } = fixture(); let resolve;
  const bridge = { chatBrowser() { return new Promise(r => { resolve = r; }); } };
  const view = createChatBrowserView({ bridge, document, window, sessionID: () => 'A', isCurrent: () => true });
  nodes.get('chat-browser-preview').click(); await settled(); view.destroy(); resolve({ state: 'active', kind: 'preview', id: 'gone', session: 's', epoch: 1 }); await settled();
  assert.deepEqual(view.status, { state: 'none' });
  const failed = createChatBrowserView({ bridge: { chatBrowser: () => Promise.reject(new Error('cancelled')) }, document, window, sessionID: () => 'A', isCurrent: () => true });
  nodes.get('chat-browser-chrome').click(); await settled();
  assert.equal(failed.status.state, 'unavailable'); assert.equal(nodes.get('chat-browser-chrome').disabled, false);
});


test('show preview uses only the current floating browser binding', async () => {
  const { nodes, document, window } = fixture();
  const calls = [];
  const bridge = {
    selectPreviewChat: async id => calls.push(['select', id]),
    chatBrowser: async (action, chat, id) => {
      calls.push([action, chat, id]);
      return { id:'bound', kind:'preview', state:'active', session:'driver', epoch:0, floating:true };
    },
  };
  let id = 'A';
  const view = createChatBrowserView({bridge, document, window, sessionID:()=>id, isCurrent:()=>true});
  await view.refresh();
  const button = nodes.get('chat-browser-watch');
  assert.equal(button.hidden, false);
  button.click(); await settled();
  assert.deepEqual(calls.at(-1), ['watch','A','bound']);
  id = 'B'; view.show();
  assert.equal(button.hidden, true);
  assert.deepEqual(calls.at(-1), ['select','B']);
  view.destroy();
  assert.deepEqual(calls.at(-1), ['select','']);
});

test('a ready Chrome connection exposes its passive floating preview without a takeover control', async () => {
  const { nodes, document, window } = fixture();
  const calls = [];
  const bridge = {
    selectPreviewChat: async id => calls.push(['select', id]),
    chatBrowser: async (action, chat, id) => {
      calls.push([action, chat, id]);
      return {id:'chrome', kind:'chrome', state:'ready', floating:true};
    },
  };
  const view = createChatBrowserView({bridge, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  await view.refresh();
  assert.equal(nodes.get('chat-browser-watch').hidden, false);
  assert.equal(nodes.get('chat-browser-control').hidden, true);
  nodes.get('chat-browser-watch').click(); await settled();
  assert.deepEqual(calls.at(-1), ['watch', 'A', 'chrome']);
  bridge.chatBrowser = async () => { throw new Error('preview unavailable'); };
  nodes.get('chat-browser-watch').click(); await settled();
  assert.equal(view.status.state, 'ready');
  assert.equal(nodes.get('chat-browser-watch').hidden, false);
  assert.match(nodes.get('chat-browser-status').textContent, /Show preview to retry/);
});

test('TextEdit stays opt-in, never sends a path, and pauses the agent from its own document', async () => {
  const { nodes, document, window } = fixture();
  const calls = [];
  const bridge = { textEditSupported:true, chatBrowser: async (action, chat, value) => {
    calls.push({action, chat, value});
    return action === 'textedit' ? {state:'active', kind:'textedit', id:'document', session:'native', epoch:0, floating:true} :
      {state:'paused', kind:'textedit', id:'document', session:'native', epoch:1, floating:true};
  } };
  const view = createChatBrowserView({bridge, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  assert.equal(nodes.get('chat-browser-textedit').hidden, false);
  nodes.get('chat-browser-textedit').click(); await settled();
  assert.deepEqual(calls[0], {action:'textedit', chat:'A', value:undefined});
  assert.match(nodes.get('chat-browser-detail').textContent, /TextEdit/);
  nodes.get('chat-browser-control').click(); await settled();
  assert.deepEqual(calls[1], {action:'pause', chat:'A', value:{session:'native', epoch:0}});
  assert.equal(nodes.get('chat-browser-control').textContent, 'Resume agent');
  const unsupported = fixture();
  createChatBrowserView({bridge:{chatBrowser:async()=>({state:'none'})}, document:unsupported.document, window:unsupported.window, sessionID:()=> 'A', isCurrent:()=>true});
  assert.equal(unsupported.nodes.get('chat-browser-textedit').hidden, true);
});
