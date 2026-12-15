import assert from 'node:assert/strict';
import test from 'node:test';
import { actionSummary } from '../../internal/webui/assets/target_actions.mjs';
import { chatBrowserStatus, createChatBrowserView, parsePreviewPort } from '../../internal/webui/assets/chat_browser.mjs';

class Element { constructor() { this.hidden = false; this.disabled = false; this.textContent = ''; this.value = '3000'; this.dataset = {}; this.listeners = new Map(); } addEventListener(k, f) { this.listeners.set(k, f); } click() { this.listeners.get('click')?.(); } }
function fixture() { const ids = ['chat-browser', 'chat-browser-target', 'chat-browser-detail', 'chat-browser-status', 'chat-browser-port', 'chat-browser-preview', 'chat-browser-chrome', 'chat-browser-textedit', 'chat-browser-refresh', 'chat-browser-control', 'chat-browser-watch', 'chat-browser-disconnect', 'chat-browser-state']; const nodes = new Map(ids.map(id => [id, new Element()])); const listeners = new Map(); const delays = []; return { nodes, delays, document: { hidden: false, getElementById: id => nodes.get(id), addEventListener: (n, f) => listeners.set(n, f), removeEventListener() {} }, window: { addEventListener() {}, removeEventListener() {}, setTimeout: (_fn, delay) => { delays.push(delay); return delays.length; }, clearTimeout() {} } }; }
async function settled() { await new Promise(resolve => setImmediate(resolve)); }

test('chat browser validates response ownership and ports', () => {
  assert.deepEqual(chatBrowserStatus({ state: 'active', kind: 'preview', id: 'browser', session: 's', epoch: 2, origin: 'http://127.0.0.1:3000', page: '/?secret' }), { state: 'active', kind: 'preview', id: 'browser', session: 's', epoch: 2, origin: 'http://127.0.0.1:3000' });
  assert.deepEqual(chatBrowserStatus({ state: 'unavailable', id: 'stale' }), { state: 'unavailable', id: 'stale' });
  assert.deepEqual(chatBrowserStatus({ state: 'active', kind: 'textedit', id: 'document', session: 'native', epoch: 0, floating: true, origin: 'file:///private/document.txt' }), { state: 'active', kind: 'textedit', id: 'document', session: 'native', epoch: 0, floating: true });
  assert.deepEqual(chatBrowserStatus({ state: 'ready', kind: 'chrome', id: 'chrome', floating: true, origin: 'https://example.com' }), { state: 'ready', kind: 'chrome', id: 'chrome', floating: true });
  assert.deepEqual(chatBrowserStatus({ state: 'ready', kind: 'chrome', id: 'chrome', floating: true, session: 'lease', epoch: 3 }), { state: 'ready', kind: 'chrome', id: 'chrome', floating: true, session: 'lease', epoch: 3 });
  assert.deepEqual(chatBrowserStatus({ state: 'ready', kind: 'chrome', id: 'chrome', floating: true, origin: 'https://first.example', page: '/settings' }), { state: 'ready', kind: 'chrome', id: 'chrome', floating: true, origin: 'https://first.example', page: '/settings' });
  assert.deepEqual(chatBrowserStatus({ state: 'ready', kind: 'chrome', id: 'chrome', floating: true, origin: 'https://first.example', page: '/settings?token=private' }), { state: 'ready', kind: 'chrome', id: 'chrome', floating: true });
  assert.deepEqual(chatBrowserStatus({ state: 'paused', kind: 'chrome', id: 'chrome', floating: true, session: 'lease', epoch: 3, issue: 'chrome-target-changed', resumeOrigin: 'https://first.example', resumePage: '/settings' }), { state: 'paused', kind: 'chrome', id: 'chrome', floating: true, session: 'lease', epoch: 3, issue: 'chrome-target-changed', resumeOrigin: 'https://first.example', resumePage: '/settings' });
  assert.equal(parsePreviewPort('080'), null); assert.equal(parsePreviewPort('3000x'), null); assert.equal(parsePreviewPort('65536'), null); assert.equal(parsePreviewPort('4173'), 4173);
});

test('browser action summaries are fixed, bound to a live target, and fail closed', () => {
  const active = chatBrowserStatus({state:'active', kind:'preview', id:'preview', session:'lease', epoch:2,
    supportedActions:['observe', 'click', 'type', 'drag', 'scroll', 'select_text', 'insert_text', 'disconnect', 'type', 4]});
  assert.deepEqual(active.supportedActions, ['observe', 'click', 'type', 'drag', 'scroll', 'select_text', 'insert_text']);
  assert.match(actionSummary(active.kind, active.supportedActions), /replace text.*drag inside a canvas.*scroll an observed element.*select text.*insert text/);
  for (const response of [
    {state:'ready', kind:'preview', id:'preview', supportedActions:['observe']},
    {state:'paused', kind:'preview', id:'preview', session:'lease', epoch:3, supportedActions:['observe']},
    {state:'active', kind:'chrome', id:'chrome', session:'lease', epoch:3, supportedActions:['observe']},
    {state:'active', kind:'preview', id:'preview', session:'lease', epoch:3, supportedActions:['unknown']},
  ]) assert.equal(chatBrowserStatus(response).supportedActions, undefined);
  assert.equal(actionSummary('chrome', ['observe']), '');
  assert.match(actionSummary('textedit', ['observe_document', 'append_text']), /observe the document.*append text/);
});

test('a floating Chrome status replaces its displayed current tab and keeps a failed return target explicit', async () => {
  const { nodes, delays, document, window } = fixture();
  const responses = [
    {state:'ready', kind:'chrome', id:'chrome', floating:true, session:'lease', epoch:0, origin:'https://first.example', page:'/one'},
    {state:'ready', kind:'chrome', id:'chrome', floating:true, session:'lease', epoch:0, origin:'https://second.example', page:'/two'},
    {state:'paused', kind:'chrome', id:'chrome', floating:true, session:'lease', epoch:1, issue:'chrome-target-changed', resumeOrigin:'https://first.example', resumePage:'/one'},
    {state:'paused', kind:'chrome', id:'chrome', floating:true, session:'lease', epoch:1},
  ];
  const view = createChatBrowserView({bridge:{chatBrowser:async()=>responses.shift()}, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  assert.equal(delays.at(-1), 5000);
  await view.refresh();
  assert.equal(delays.at(-1), 1000);
  assert.match(nodes.get('chat-browser-detail').textContent, /Current tab https:\/\/first\.example\/one/);
  await view.refresh();
  assert.match(nodes.get('chat-browser-detail').textContent, /Current tab https:\/\/second\.example\/two/);
  assert.doesNotMatch(nodes.get('chat-browser-detail').textContent, /first\.example/);
  await view.refresh();
  assert.match(nodes.get('chat-browser-detail').textContent, /Restore https:\/\/first\.example\/one, then Return control/);
  await view.refresh();
  assert.match(nodes.get('chat-browser-detail').textContent, /Current shared tab is unavailable/);
  assert.doesNotMatch(nodes.get('chat-browser-detail').textContent, /first\.example|second\.example/);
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
  assert.equal(nodes.get('chat-browser-control').hidden, true);
  assert.doesNotMatch(nodes.get('chat-browser-detail').textContent, /Take over/);
  nodes.get('chat-browser-refresh').click(); await settled();
  assert.equal(view.status.state, 'unavailable'); assert.match(nodes.get('chat-browser-detail').textContent, /unavailable/);
  nodes.get('chat-browser-disconnect').click(); await settled();
  assert.deepEqual(calls.at(-1), { action: 'disconnect', sessionID: 'A', value: 'chrome-1' });
});

test('browser state labels distinguish ready, active, paused, and unavailable action descriptions', async () => {
  const { nodes, document, window } = fixture();
  const responses = [
    {state:'ready', kind:'chrome', id:'chrome', session:'lease', epoch:1},
    {state:'active', kind:'preview', id:'preview', session:'lease', epoch:2, supportedActions:['observe', 'type', 'drag']},
    {state:'paused', kind:'preview', id:'preview', session:'lease', epoch:3, supportedActions:['observe']},
    {state:'unavailable', kind:'preview', id:'preview'},
  ];
  const view = createChatBrowserView({bridge:{chatBrowser:async()=>responses.shift()}, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  for (const expected of ['Ready', 'Active', 'You control', 'Unavailable']) {
    await view.refresh();
    assert.equal(nodes.get('chat-browser-state').textContent, expected);
  }
  assert.doesNotMatch(nodes.get('chat-browser-detail').textContent, /Available when observed/);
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

test('a paused project preview can be shown again while the operator has control', async () => {
  const { nodes, document, window } = fixture();
  const calls = [];
  const bridge = { chatBrowser: async (action, chat, value) => {
    calls.push([action, chat, value]);
    return {id:'bound', kind:'preview', state:'paused', session:'driver', epoch:2, floating:true};
  } };
  const view = createChatBrowserView({bridge, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  await view.refresh();
  assert.equal(nodes.get('chat-browser-watch').hidden, false);
  assert.equal(nodes.get('chat-browser-watch').disabled, false);
  nodes.get('chat-browser-watch').click(); await settled();
  assert.deepEqual(calls.at(-1), ['watch', 'A', 'bound']);
});

test('a ready Chrome connection exposes passive viewing and a generation-bound takeover control', async () => {
  const { nodes, document, window } = fixture();
  const calls = [];
  let state = 'ready';
  let epoch = 2;
  const bridge = {
    selectPreviewChat: async id => calls.push(['select', id]),
    chatBrowser: async (action, chat, id) => {
      calls.push([action, chat, id]);
      if (action === 'pause') { state = 'paused'; epoch = 3; }
      if (action === 'resume') { state = 'ready'; epoch = 4; }
      return {id:'chrome', kind:'chrome', state, floating:true, session:'lease', epoch};
    },
  };
  const view = createChatBrowserView({bridge, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  await view.refresh();
  assert.equal(nodes.get('chat-browser-watch').hidden, false);
  assert.equal(nodes.get('chat-browser-control').hidden, false);
  assert.equal(nodes.get('chat-browser-control').textContent, 'Take over');
  nodes.get('chat-browser-control').click(); await settled();
  assert.deepEqual(calls.at(-1), ['pause', 'A', {session:'lease', epoch:2}]);
  assert.equal(view.status.state, 'paused');
  assert.equal(nodes.get('chat-browser-watch').hidden, true);
  assert.equal(nodes.get('chat-browser-control').textContent, 'Return control');
  nodes.get('chat-browser-control').click(); await settled();
  assert.deepEqual(calls.at(-1), ['resume', 'A', {session:'lease', epoch:3}]);
  assert.equal(view.status.state, 'ready');
  nodes.get('chat-browser-watch').click(); await settled();
  assert.deepEqual(calls.at(-1), ['watch', 'A', 'chrome']);
  bridge.chatBrowser = async () => { throw new Error('preview unavailable'); };
  nodes.get('chat-browser-watch').click(); await settled();
  assert.equal(view.status.state, 'ready');
  assert.equal(nodes.get('chat-browser-watch').hidden, false);
  assert.match(nodes.get('chat-browser-status').textContent, /Show preview to retry/);
});

test('a dropped Chrome handoff response confirms ownership with a status refresh', async () => {
  const { nodes, document, window } = fixture();
  let resolveStatus;
  let statusCalls = 0;
  const bridge = { chatBrowser: action => {
    if (action === 'pause') throw new Error('offline');
    if (action === 'status' && statusCalls++ > 0) return new Promise(resolve => { resolveStatus = resolve; });
    return Promise.resolve({id:'chrome', kind:'chrome', state:'ready', floating:true, session:'lease', epoch:2});
  } };
  const view = createChatBrowserView({bridge, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  await view.refresh();
  nodes.get('chat-browser-control').click(); await settled();
  assert.equal(nodes.get('chat-browser-control').hidden, true);
  assert.equal(nodes.get('chat-browser-watch').hidden, true);
  assert.match(nodes.get('chat-browser-detail').textContent, /Confirming Chrome control ownership/);
  resolveStatus({id:'chrome', kind:'chrome', state:'paused', floating:true, session:'lease', epoch:3}); await settled();
  assert.equal(view.status.state, 'paused');
  assert.equal(nodes.get('chat-browser-control').textContent, 'Return control');
  assert.match(nodes.get('chat-browser-status').textContent, /ownership was refreshed/);
});

test('an unconfirmed Chrome handoff keeps only refresh and disconnect available', async () => {
  const { nodes, document, window } = fixture();
  let statusCalls = 0;
  const bridge = { chatBrowser: async action => {
    if (action === 'pause' || (action === 'status' && statusCalls++ > 0)) throw new Error('offline');
    return {id:'chrome', kind:'chrome', state:'ready', floating:true, session:'lease', epoch:2};
  } };
  const view = createChatBrowserView({bridge, document, window, sessionID:()=> 'A', isCurrent:()=>true});
  await view.refresh();
  nodes.get('chat-browser-control').click(); await settled();
  assert.equal(view.status.state, 'unavailable');
  assert.equal(nodes.get('chat-browser-control').hidden, true);
  assert.equal(nodes.get('chat-browser-watch').hidden, true);
  assert.equal(nodes.get('chat-browser-refresh').disabled, false);
  assert.equal(nodes.get('chat-browser-disconnect').hidden, false);
  assert.match(nodes.get('chat-browser-status').textContent, /could not be confirmed/);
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

test('browser use prefers the session-scoped bridge and leaves TextEdit to the computer panel', async () => {
  const { nodes, document, window } = fixture(); const calls = [];
  const bridge = {
    textEditSupported: true,
    chatBrowser: async () => { throw new Error('legacy bridge must not be used'); },
    browserUse: async (action, sessionID, value) => { calls.push({ action, sessionID, value }); return { state: 'ready', kind: 'chrome', id: 'chrome' }; },
  };
  const view = createChatBrowserView({ bridge, document, window, sessionID: () => 'A', isCurrent: () => true });
  assert.equal(nodes.get('chat-browser-textedit').hidden, true);
  nodes.get('chat-browser-chrome').click(); await settled();
  assert.deepEqual(calls, [{ action: 'chrome', sessionID: 'A', value: undefined }]);
  view.destroy();
});
