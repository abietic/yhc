import assert from 'node:assert/strict';
import test from 'node:test';

import { createWorkbenchPanelRegistry } from '../../internal/webui/assets/workbench_panels.mjs';

class ClassList {
  constructor(node) { this.node = node; }
  toggle(name, enabled) {
    const classes = new Set(this.node.className.split(' ').filter(Boolean));
    if (enabled) classes.add(name); else classes.delete(name);
    this.node.className = [...classes].join(' ');
  }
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

  append(...nodes) { nodes.forEach(node => this.appendChild(node)); }
  appendChild(node) { this.childNodes.push(node); node.parentNode = this; return node; }
  insertBefore(node, reference) {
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
    return { id, button, view, index };
  });
  const selected = [];
  const registry = createWorkbenchPanelRegistry({
    document, inspector, tablist, onSelect: panel => selected.push(panel),
  });
  native.forEach(panel => registry.registerNative(panel));
  return { document, inspector, tablist, native, selected, registry };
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
