import assert from 'node:assert/strict';
import test from 'node:test';

import {
  createWorkbenchPanelRefresh,
  createWorkbenchPanelRegistry,
} from '../../internal/webui/assets/workbench_panels.mjs';

class ClassList {
  constructor(node) { this.node = node; }
  toggle(name, enabled) {
    const classes = new Set(this.node.className.split(' ').filter(Boolean));
    if (enabled) classes.add(name); else classes.delete(name);
    this.node.className = [...classes].join(' ');
  }
  remove(name) { this.toggle(name, false); }
  contains(name) { return this.node.className.split(' ').includes(name); }
}

class Node {
  constructor(tagName = 'div') {
    this.tagName = tagName;
    this.childNodes = [];
    this.parentNode = null;
    this.dataset = {};
    this.className = '';
    this.classList = new ClassList(this);
    this.attributes = new Map();
    this.hidden = false;
    this.tabIndex = 0;
    this.textContent = '';
    this.type = '';
  }

  get nextElementSibling() {
    if (!this.parentNode) return null;
    const siblings = this.parentNode.childNodes;
    return siblings[siblings.indexOf(this) + 1] || null;
  }
  append(...nodes) { nodes.forEach(node => this.appendChild(node)); }
  appendChild(node) {
    node.remove();
    this.childNodes.push(node);
    node.parentNode = this;
    return node;
  }
  insertBefore(node, reference) {
    node.remove();
    const index = this.childNodes.indexOf(reference);
    if (index < 0) return this.appendChild(node);
    this.childNodes.splice(index, 0, node);
    node.parentNode = this;
    return node;
  }
  replaceChildren(...nodes) {
    this.childNodes.forEach(node => { node.parentNode = null; });
    this.childNodes = [];
    this.append(...nodes);
  }
  remove() {
    if (!this.parentNode) return;
    const index = this.parentNode.childNodes.indexOf(this);
    if (index >= 0) this.parentNode.childNodes.splice(index, 1);
    this.parentNode = null;
  }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  getAttribute(name) { return this.attributes.get(name) || null; }
  contains(node) { return node === this || this.childNodes.some(child => child.contains(node)); }
  focus() { this.ownerDocument.activeElement = this; }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
  querySelectorAll(selector) {
    const result = [];
    for (const node of this.childNodes) {
      if (selector.startsWith('#') && node.id === selector.slice(1)) result.push(node);
      result.push(...node.querySelectorAll(selector));
    }
    return result;
  }
}

function fixture() {
  const document = {
    activeElement: null,
    createElement(tagName) {
      const node = new Node(tagName);
      node.ownerDocument = document;
      return node;
    },
  };
  const inspector = document.createElement('aside');
  const header = document.createElement('header');
  const tablist = document.createElement('div');
  header.append(tablist);
  inspector.append(header);
  const native = ['activity', 'tasks', 'review'].map((id, index) => {
    const button = document.createElement('button');
    const view = document.createElement('section');
    button.id = id + '-tab';
    view.id = id + '-view';
    tablist.append(button);
    inspector.append(view);
    return { id: id === 'review' ? 'changes' : id, button, view, index };
  });
  const selected = [];
  const catalogStatus = document.createElement('div');
  const registry = createWorkbenchPanelRegistry({
    document, inspector, tablist, catalogStatus, onSelect: panel => selected.push(panel),
  });
  native.forEach(panel => registry.registerNative(panel));
  return { document, inspector, tablist, native, selected, registry, catalogStatus };
}

function contributed(title = 'Plugin panel') {
  return [{
    owner: 'example.plugin', id: 'session-summary', title,
    fields: ['session_id', 'workspace', 'status', 'model'],
  }];
}

function pluginView(inspector) {
  return inspector.childNodes.find(node => node.className === 'contributed-panel');
}

test('mounts native and contributed panels, projects active session with text only', () => {
  const state = fixture();
  state.registry.replaceContributed(contributed('<img src=x onerror=alert(1)>'));
  const pluginTab = state.tablist.childNodes.at(-1);
  const view = pluginView(state.inspector);
  assert.equal(pluginTab.textContent, '<img src=x onerror=alert(1)>');
  assert.equal(pluginTab.innerHTML, undefined);
  assert.equal(pluginTab.dataset.owner, 'example.plugin');
  assert.equal(pluginTab.dataset.panelId, 'session-summary');

  pluginTab.onclick();
  state.registry.render({
    id: 'session-7', workspace_label: '/repo', status: 'running', execution: { model: 'gpt-test' },
  });
  const facts = view.childNodes[0];
  assert.deepEqual(facts.childNodes.map(node => node.textContent), [
    'Session', 'session-7', 'Workspace', '/repo', 'Status', 'running', 'Model', 'gpt-test',
  ]);

  state.registry.render(null);
  assert.equal(view.childNodes[0].textContent, 'Select a session to view this panel.');
});

test('keyboard navigation follows the ordered native then contributed registry', () => {
  const state = fixture();
  state.registry.replaceContributed(contributed());
  const pluginTab = state.tablist.childNodes.at(-1);
  const event = key => ({ key, preventDefault() { this.prevented = true; } });

  state.native[0].button.onkeydown(event('End'));
  assert.equal(state.registry.selected(), 'contributed:["example.plugin","session-summary"]');
  assert.equal(state.document.activeElement, pluginTab);
  pluginTab.onkeydown(event('Home'));
  assert.equal(state.registry.selected(), 'native:activity');
  state.native[0].button.onkeydown(event('ArrowLeft'));
  assert.equal(state.registry.selected(), 'contributed:["example.plugin","session-summary"]');
  pluginTab.onkeydown(event('ArrowRight'));
  assert.equal(state.registry.selected(), 'native:activity');
});

test('replacing panels keeps non-selected selection and falls back to Activity for a removed selection', () => {
  const state = fixture();
  assert.equal(state.registry.selected(), 'native:activity');
  state.native[1].button.onclick();
  state.registry.replaceContributed(contributed('Updated title'));
  assert.equal(state.registry.selected(), 'native:tasks');
  assert.equal(state.native[1].view.hidden, false);
  assert.equal(state.selected.length, 1, 'late catalog should not reload Tasks');

  const removedTab = state.tablist.childNodes.at(-1);
  removedTab.onclick();
  removedTab.focus();
  state.registry.replaceContributed([]);
  assert.equal(state.document.activeElement, state.native[0].button);
  assert.equal(state.registry.selected(), 'native:activity');
  assert.equal(state.native[0].view.hidden, false);
  assert.equal(removedTab.parentNode, null);
  assert.equal(removedTab.onclick, null);
  assert.equal(removedTab.onkeydown, null);
});

test('native panel configuration orders visible tabs and falls back without refreshing hidden Tasks', () => {
  const state = fixture();
  state.native[1].button.onclick();
  state.native[1].button.focus();
  assert.equal(state.registry.replaceNative(['changes', 'activity']), true);
  assert.deepEqual(state.tablist.childNodes.map(node => node.id), [
    'review-tab', 'activity-tab', 'tasks-tab',
  ]);
  assert.equal(state.native[1].button.hidden, true);
  assert.equal(state.native[1].view.hidden, true);
  assert.equal(state.registry.selected(), 'native:changes');
  assert.equal(state.document.activeElement, state.native[2].button);
  const event = { key: 'ArrowRight', preventDefault() {} };
  state.native[2].button.onkeydown(event);
  assert.equal(state.registry.selected(), 'native:activity');
  state.native[0].button.onkeydown({ key: 'ArrowRight', preventDefault() {} });
  assert.equal(state.registry.selected(), 'native:changes', 'hidden Tasks is not keyboard reachable');

  assert.equal(state.registry.replaceNative([]), true);
  assert.equal(state.registry.selected(), '');
  assert.equal(state.registry.focus(), false);
  assert.equal(state.selected.at(-1), null, 'empty catalog clears the host inspector selection');
  const callbackCount = state.selected.length;
  assert.equal(state.registry.replaceNative([]), false, 'unchanged empty catalog is a no-op');
  assert.equal(state.selected.length, callbackCount, 'no-op does not clear the inspector twice');
});

test('atomic catalog reconciliation keeps focus on a retained plugin and falls back only after both updates', () => {
  const state = fixture();
  state.registry.replaceContributed(contributed());
  const pluginTab = state.tablist.childNodes.at(-1);
  pluginTab.onclick();
  pluginTab.focus();
  assert.equal(state.registry.replaceCatalog({
    nativePanels: ['changes'],
    panels: contributed('Renamed'),
  }), true);
  assert.equal(state.registry.selected(), 'contributed:["example.plugin","session-summary"]');
  assert.equal(state.document.activeElement, pluginTab);
  assert.equal(pluginTab.textContent, 'Renamed');

  const field = state.document.createElement('input');
  pluginTab.parentNode.parentNode.append(field);
  const pluginView = state.inspector.childNodes.find(node => node.className === 'contributed-panel');
  pluginView.append(field);
  field.focus();
  assert.equal(state.registry.replaceCatalog({
    nativePanels: ['activity', 'changes'],
    panels: contributed('Renamed again'),
  }), true);
  assert.equal(state.document.activeElement, field, 'a retained panel keeps focused descendants');

  assert.equal(state.registry.replaceCatalog({ nativePanels: ['changes'], panels: [] }), true);
  assert.equal(state.registry.selected(), 'native:changes');
  assert.equal(state.document.activeElement, state.native[2].button);
});

test('missing values are unavailable and dispose detaches contributed handlers', () => {
  const state = fixture();
  state.registry.replaceContributed(contributed());
  const tab = state.tablist.childNodes.at(-1);
  tab.onclick();
  state.registry.render({ id: 'one', workspace_label: '', status: '', execution: {} });
  const values = pluginView(state.inspector).childNodes[0].childNodes
    .filter((_, index) => index % 2 === 1).map(node => node.textContent);
  assert.deepEqual(values, ['one', 'Unavailable', 'Unavailable', 'Unavailable']);
  state.registry.dispose();
  assert.equal(tab.parentNode, null);
  assert.equal(tab.onclick, null);
  assert.equal(tab.onkeydown, null);
});

test('catalog keeps equal panels mounted, updates retained identities, and ignores malformed snapshots', () => {
  const state = fixture();
  const first = [...contributed(), {
    owner: 'example.plugin', id: 'secondary', title: 'Secondary', fields: ['status'],
  }];
  assert.equal(state.registry.replaceContributed(first), true);
  const firstTab = state.tablist.childNodes.at(-2);
  firstTab.onclick();
  firstTab.focus();
  state.registry.render({ id: 'one', workspace_label: '/repo', status: 'running', execution: {} });
  const before = state.inspector.childNodes.find(node => node.className === 'contributed-panel');
  assert.equal(state.registry.replaceContributed(first), false);
  assert.equal(state.tablist.childNodes.at(-2), firstTab);

  const updated = [
    { ...first[1], title: 'Moved' },
    { ...first[0], title: 'Renamed', fields: ['workspace'] },
  ];
  assert.equal(state.registry.replaceContributed(updated), true);
  assert.equal(state.tablist.childNodes.at(-1), firstTab);
  assert.equal(firstTab.textContent, 'Renamed');
  assert.equal(state.document.activeElement, firstTab);
  state.registry.render({ id: 'one', workspace_label: '/repo', status: 'running', execution: {} });
  assert.equal(before.childNodes[0].childNodes.map(node => node.textContent).join(','), 'Workspace,/repo');
  assert.equal(state.registry.replaceContributed(updated), false, 'reordered catalog reaches a stable identity');
  firstTab.onkeydown({ key: 'ArrowRight', preventDefault() {} });
  assert.equal(state.document.activeElement, state.native[0].button, 'keyboard follows the new visual order');

  assert.equal(state.registry.replaceContributed([{ ...updated[0] }, { ...updated[0] }]), false);
  assert.equal(state.tablist.childNodes.at(-1), firstTab);
});

class EventTarget {
  constructor() { this.listeners = new Map(); this.hidden = false; }
  addEventListener(name, listener) { this.listeners.set(name, listener); }
  removeEventListener(name, listener) {
    if (this.listeners.get(name) === listener) this.listeners.delete(name);
  }
  emit(name) { this.listeners.get(name)?.(); }
}

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((next, fail) => { resolve = next; reject = fail; });
  return { promise, resolve, reject };
}

test('live catalog refresh waits for completion, respects visibility and stops cleanly', async () => {
  const document = new EventTarget();
  const window = new EventTarget();
  const timers = [];
  const pending = [];
  const applied = [];
  const refresh = createWorkbenchPanelRefresh({
    document, window,
    request: () => { const next = deferred(); pending.push(next); return next.promise; },
    apply: catalog => applied.push(catalog),
    setTimer: callback => { timers.push(callback); return callback; },
    clearTimer: callback => { const index = timers.indexOf(callback); if (index >= 0) timers.splice(index, 1); },
  });
  refresh.start();
  window.emit('pageshow');
  assert.equal(pending.length, 1, 'does not overlap initial request');
  pending.shift().resolve({ panels: [{ id: 'one' }], live_updates: true });
  await Promise.resolve(); await Promise.resolve();
  assert.deepEqual(applied, [{ panels: [{ id: 'one' }], live_updates: true }]);
  assert.equal(timers.length, 1);

  document.hidden = true;
  document.emit('visibilitychange');
  assert.equal(timers.length, 0);
  document.hidden = false;
  document.emit('visibilitychange');
  assert.equal(pending.length, 1);
  pending.shift().resolve({ panels: [], live_updates: true });
  await Promise.resolve(); await Promise.resolve();
  refresh.suspend();
  assert.equal(timers.length, 0, 'BFCache suspension clears the recurring timer');
  window.emit('pageshow');
  assert.equal(pending.length, 1);
  refresh.stop();
  pending.shift().resolve({ panels: [{ id: 'late' }], live_updates: true });
  await Promise.resolve(); await Promise.resolve();
  assert.deepEqual(applied, [
    { panels: [{ id: 'one' }], live_updates: true },
    { panels: [], live_updates: true },
  ], 'late response cannot mutate stopped workbench');
});

test('static catalog or 404 stops updates, transient failures retry', async () => {
  for (const terminal of [{ panels: [] }, Object.assign(new Error('gone'), { status: 404 })]) {
    const document = new EventTarget();
    const window = new EventTarget();
    const timers = [];
    let calls = 0;
    const refresh = createWorkbenchPanelRefresh({
      document, window,
      request: async () => {
        if (++calls === 1) throw new Error('temporary');
        if (terminal instanceof Error) throw terminal;
        return terminal;
      },
      apply: () => {},
      setTimer: callback => { timers.push(callback); return callback; },
      clearTimer: () => {},
    });
    await refresh.start();
    assert.equal(timers.length, 1);
    timers.shift()();
    await Promise.resolve(); await Promise.resolve();
    document.emit('visibilitychange');
    window.emit('pageshow');
    assert.equal(calls, 2);
    assert.equal(timers.length, 0);
    refresh.stop();
  }
});

test('discard a response from before suspension and read again on return', async () => {
  const document = new EventTarget();
  const window = new EventTarget();
  const before = deferred();
  let calls = 0;
  const applied = [];
  const refresh = createWorkbenchPanelRefresh({
    document, window,
    request: () => ++calls === 1 ? before.promise : Promise.resolve({ panels: ['fresh'] }),
    apply: catalog => applied.push(catalog),
  });
  const first = refresh.start();
  refresh.suspend();
  window.emit('pageshow');
  assert.equal(calls, 1);
  before.resolve({ panels: ['obsolete'] });
  await first;
  assert.deepEqual(applied, [{ panels: ['fresh'] }]);
  assert.equal(calls, 2);
  refresh.stop();
});

test('an unchanged catalog signals stale data once and clears it on recovery without replacing tabs', () => {
  const {registry, catalogStatus, document, tablist} = fixture();
  const catalog = {panels:contributed()};
  assert.equal(registry.replaceCatalog(catalog),true);
  const tab = tablist.childNodes.at(-1);
  tab.focus();
  const changes = [];
  Object.defineProperty(catalogStatus,'textContent',{
    get:() => changes.at(-1) ?? '', set:value => changes.push(value),
  });
  const stale = {...catalog, stale:true};
  for (const input of [stale, stale, {...catalog, panels:null}]) {
    assert.equal(registry.replaceCatalog(input),false);
  }
  assert.deepEqual(changes,['面板刷新失败，正在显示上次结果。']);
  assert.equal(document.activeElement,tab);
  assert.equal(tablist.childNodes.at(-1),tab);
  assert.equal(registry.replaceCatalog(catalog),false);
  assert.equal(catalogStatus.textContent,'');
  registry.replaceCatalog({...catalog, stale:'true'});
  assert.equal(changes.length,2);
  registry.replaceCatalog(stale);
  registry.replaceCatalog({panels:[], stale:false});
  assert.equal(catalogStatus.textContent,'');
});

test('transport failures distinguish first load from a saved catalog, including an empty one', async () => {
  for (const panels of [[], contributed()]) {
    const {registry, catalogStatus, tablist, document:dom} = fixture();
    const changes = [];
    Object.defineProperty(catalogStatus, 'textContent', {
      get:() => changes.at(-1) ?? '', set:value => changes.push(value),
    });
    const responses = [];
    const refresh = createWorkbenchPanelRefresh({
      document:new EventTarget(), window:new EventTarget(),
      request:async () => {
        const response = responses.shift();
        if (response instanceof Error) throw response;
        return response;
      },
      apply:registry.replaceCatalog, unavailable:registry.setUnavailable,
      setTimer:() => 1, clearTimer:() => {},
    });
    const send = response => { responses.push(response); return refresh.start(); };
    const offline = new Error('private details');
    const catalog = {panels, live_updates:true};
    await send(offline);
    await send(offline);
    assert.deepEqual(changes, ['暂时无法加载面板，正在重试。']);
    await send(catalog);
    const tab = tablist.childNodes.at(-1);
    tab.focus();
    await send(offline);
    await send(offline);
    await send({...catalog, stale:true});
    await send({...catalog, panels:[{}]});
    assert.deepEqual(changes, ['暂时无法加载面板，正在重试。', '', '面板刷新失败，正在显示上次结果。']);
    await send(catalog);
    assert.equal(catalogStatus.textContent, '');
    assert.equal(dom.activeElement, tab);
    assert.equal(tablist.childNodes.at(-1), tab);
    await send({...catalog, stale:true});
    registry.setUnavailable(false); // Global backend exit replaces local diagnostics.
    assert.equal(catalogStatus.textContent, '');
    await send({...catalog, stale:true});
    await send(Object.assign(new Error('unsupported'), {status:404}));
    assert.equal(catalogStatus.textContent, '');
    refresh.stop();
  }
});

test('late failures cannot announce or stop a newer, hidden or unavailable workbench', async () => {
  for (const action of ['suspend','hide','offline','stop']) {
    const document = new EventTarget();
    const window = new EventTarget();
    let active = true;
    const before = deferred();
    const updates = [];
    const refresh = createWorkbenchPanelRefresh({
      document, window, request:() => before.promise, active:() => active,
      apply:() => assert.fail(), unavailable:value => updates.push(value),
    });
    const pending = refresh.start();
    if (action === 'hide') { document.hidden = true; document.emit('visibilitychange'); }
    if (action === 'suspend') refresh.suspend();
    if (action === 'offline') active = false;
    if (action === 'stop') refresh.stop();
    before.reject(new Error('interrupted'));
    await pending;
    assert.deepEqual(updates, []);
    refresh.stop();
  }
});
