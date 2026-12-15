import assert from 'node:assert/strict';
import test from 'node:test';

import { createFrameBatch, createTimelineRenderer, virtualTimelineWindow } from '../../internal/webui/assets/timeline_view.mjs';

class Node {
  constructor(tagName, ownerDocument = null) {
    this.tagName = tagName;
    this.ownerDocument = ownerDocument;
    this.childNodes = [];
    this.parentNode = null;
    this.className = '';
    this.textContent = '';
    this.open = false;
    this.style = {};
    this.attributes = new Map();
    this.offsetHeight = 100;
    this.classList = {
      add: name => { this.className = [this.className, name].filter(Boolean).join(' '); },
      remove: name => { this.className = this.className.split(' ').filter(item => item !== name).join(' '); },
    };
  }

  get firstChild() { return this.childNodes[0] || null; }
  get nextSibling() {
    if (!this.parentNode) return null;
    return this.parentNode.childNodes[this.parentNode.childNodes.indexOf(this) + 1] || null;
  }

  append(...nodes) { for (const node of nodes) this.insertBefore(node, null); }
  insertBefore(node, reference) {
    if (node === reference) return;
    if (reference !== null && reference.parentNode !== this) throw new Error('invalid reference');
    if (node.parentNode) node.parentNode.removeChild(node);
    const index = reference === null ? this.childNodes.length : this.childNodes.indexOf(reference);
    this.childNodes.splice(index, 0, node);
    node.parentNode = this;
  }
  removeChild(node) {
    const index = this.childNodes.indexOf(node);
    if (index < 0) throw new Error('missing child');
    this.childNodes.splice(index, 1);
    node.parentNode = null;
    return node;
  }
  replaceChildren(...nodes) {
    for (const child of [...this.childNodes]) this.removeChild(child);
    this.append(...nodes);
  }
  querySelectorAll(tagName) {
    return this.childNodes.flatMap((child) => [
      ...(child.tagName === tagName ? [child] : []),
      ...child.querySelectorAll(tagName),
    ]);
  }
  querySelector(tagName) { return this.querySelectorAll(tagName)[0] || null; }
  contains(node) { return node === this || this.childNodes.some(child => child.contains(node)); }
  setAttribute(name, value) { this.attributes.set(name, value); }
  getBoundingClientRect() { return { height: this.offsetHeight }; }
  addEventListener() {}
}

function message(id, content = id, extra = {}) {
  return { id, role: 'assistant', content, reasoningContent: 'thinking', toolCalls: [], ...extra };
}

function fixture() {
  const container = new Node('main');
  let renders = 0;
  const renderer = createTimelineRenderer(container, (input) => {
    renders += 1;
    const row = new Node('article');
    row.textContent = input.content;
    const details = new Node('details');
    details.className = 'reasoning';
    const summary = new Node('summary');
    summary.textContent = 'Reasoning';
    details.append(summary);
    row.append(details);
    return row;
  });
  return { container, renderer, renders: () => renders };
}

test('equivalent snapshots reuse nodes and preserve disclosure state', () => {
  const { container, renderer, renders } = fixture();
  const messages = [message('first'), message('last')];
  renderer.render('session', messages);
  const nodes = [...container.childNodes];
  nodes[0].querySelector('details').open = true;

  renderer.render('session', messages.map((entry) => ({ ...entry, sequence: 42 })));

  assert.equal(renders(), 2);
  assert.deepEqual(container.childNodes, nodes);
  assert.equal(nodes[0].querySelector('details').open, true);
});

test('stream changes replace only their row and retain disclosure state', () => {
  const { container, renderer, renders } = fixture();
  const stream = message('', 'partial', { turnID: 'turn', toolCallID: 'call' });
  renderer.render('session', [message('stable'), stream]);
  const [stable, oldStream] = container.childNodes;
  oldStream.querySelector('details').open = true;

  renderer.render('session', [message('stable'), { ...stream, content: 'complete' }]);

  assert.equal(renders(), 3);
  assert.equal(container.childNodes[0], stable);
  assert.notEqual(container.childNodes[1], oldStream);
  assert.equal(container.childNodes[1].querySelector('details').open, true);
});

test('streaming deltas coalesce to one frame and patch the same assistant node', () => {
  const container = new Node('main');
  const frames = [];
  let updates = 0;
  const renderer = createTimelineRenderer(
    container,
    (input) => {
      const row = new Node('article');
      row.textContent = input.content;
      const details = new Node('details');
      details.className = 'reasoning';
      details.append(Object.assign(new Node('summary'), { textContent: 'Reasoning' }));
      row.append(details);
      return row;
    },
    (row, input) => {
      updates += 1;
      row.textContent = input.content;
      return row;
    },
  );
  const first = message('', 'first', { turnID: 'turn', toolCallID: 'call' });
  renderer.render('session', [first]);
  const node = container.firstChild;
  node.querySelector('details').open = true;

  const batch = createFrameBatch(cb => frames.push(cb), () => {});
  batch.queue(() => renderer.render('session', [{ ...first, content: 'second' }]));
  batch.queue(() => renderer.render('session', [{ ...first, content: 'third' }]));
  assert.equal(frames.length, 1);
  assert.equal(updates, 0);

  frames.shift()();
  assert.equal(updates, 1);
  assert.equal(container.firstChild, node);
  assert.equal(container.firstChild.textContent, 'third');
  assert.equal(container.firstChild.querySelector('details').open, true);

  renderer.render('session', [{ ...first, id: 'durable', content: 'complete' }]);
  assert.equal(container.firstChild, node);
  assert.equal(updates, 2);
  assert.equal(container.firstChild.querySelector('details').open, true);

  renderer.render('other-session', [message('', 'other', { turnID: 'other', toolCallID: 'call' })]);
  assert.notEqual(container.firstChild, node);
  assert.equal(updates, 2);
});

test('durable IDs promote the matching stream alias without replacing its node', () => {
  const { container, renderer, renders } = fixture();
  const stream = message('', 'partial', { turnID: 'turn', toolCallID: 'call' });
  renderer.render('session', [stream]);
  const node = container.firstChild;
  node.querySelector('details').open = true;

  renderer.render('session', [{ ...stream, id: 'durable' }]);

  assert.equal(renders(), 1);
  assert.equal(container.firstChild, node);
  assert.equal(container.firstChild.querySelector('details').open, true);
});

test('pagination keeps existing nodes while inserting earlier history', () => {
  const { container, renderer } = fixture();
  const recent = [message('recent'), message('latest')];
  renderer.render('session', recent);
  const nodes = [...container.childNodes];
  nodes[0].querySelector('details').open = true;

  renderer.render('session', [message('earlier'), ...recent]);

  assert.deepEqual(container.childNodes.slice(1), nodes);
  assert.equal(nodes[0].querySelector('details').open, true);
});

test('a session boundary clears reusable nodes and disclosure state', () => {
  const { container, renderer } = fixture();
  renderer.render('first', [message('same')]);
  const first = container.firstChild;
  first.querySelector('details').open = true;

  renderer.render('second', [message('same')]);

  assert.notEqual(container.firstChild, first);
  assert.equal(container.firstChild.querySelector('details').open, false);
  assert.equal(first.parentNode, null);
});

test('virtual timeline windows retain the selected range and bound offscreen rows', () => {
  const heights = Array.from({ length: 205 }, (_, index) => 80 + (index % 4) * 30);
  const window = virtualTimelineWindow(heights, 12_000, 600, [105, 107]);

  assert.ok(window.start <= 105);
  assert.ok(window.end >= 108);
  assert.ok(window.end < heights.length);
  assert.ok(window.end - window.start < 40);
  assert.equal(window.before, heights.slice(0, window.start).reduce((sum, value) => sum + value, 0));
  assert.equal(window.before + heights.slice(window.start, window.end).reduce((sum, value) => sum + value, 0) + window.after,
    heights.reduce((sum, value) => sum + value, 0));
});

test('virtual timeline keeps a selected row connected and rematerializes an updated offscreen row', () => {
  const selection = { anchorNode: null, focusNode: null };
  const document = {
    activeElement: null,
    getSelection: () => selection,
    createElement: tagName => new Node(tagName, document),
    defaultView: { requestAnimationFrame: callback => callback() },
  };
  const container = new Node('main', document);
  container.clientHeight = 400;
  container.scrollHeight = 30_000;
  container.scrollTop = 0;
  let scroll;
  container.addEventListener = (type, listener) => { if (type === 'scroll') scroll = listener; };
  const rendered = new Map();
  const renderer = createTimelineRenderer(container, input => {
    const row = new Node('article', document);
    row.textContent = input.content;
    row.offsetHeight = 100;
    rendered.set(input.id, row);
    return row;
  });
  const messages = Array.from({ length: 205 }, (_, index) => message(String(index), 'old-' + index));
  renderer.render('session', messages);
  const tail = messages.length - 1;
  const updated = messages.map((row, index) => index === tail ? {...row, content: 'next chunk'} : row);
  assert.ok(renderer.updateOffscreenTail('session', updated));
  assert.equal(renderer.updateOffscreenTail('other', updated), false);
  assert.equal(renderer.updateOffscreenTail('session', [...updated, message('new')]), false);
  container.scrollTop = 23_500;
  scroll();
  assert.equal(rendered.get(String(tail)).textContent, 'next chunk');
  assert.equal(renderer.updateOffscreenTail('session', updated), false, 'mounted tail takes normal update path');
  container.scrollTop = 0;
  renderer.render('session', messages);
  const selected = rendered.get('2');
  selection.anchorNode = selected;
  selection.focusNode = selected;
  container.scrollTop = 20_000;
  renderer.render('session', messages.map(entry => entry.id === '190' ? { ...entry, content: 'fresh-190' } : entry));

  assert.equal(selected.parentNode, container);
  assert.equal(rendered.get('190'), undefined);

  selection.anchorNode = null;
  selection.focusNode = null;
  container.scrollTop = 23_000;
  renderer.render('session', messages.map(entry => entry.id === '190' ? { ...entry, content: 'fresh-190' } : entry));

  assert.equal(rendered.get('190').textContent, 'fresh-190');
  assert.equal(rendered.get('190').parentNode, container);
});

test('virtual scroll consumes observed border-box changes without forcing row layout', () => {
  const frames = [];
  const observed = new Set();
  let resized;
  class ResizeObserver {
    constructor(callback) { resized = callback; }
    observe(node) { observed.add(node); }
    unobserve(node) { observed.delete(node); }
    disconnect() { observed.clear(); }
  }
  const document = {
    createElement: tag => new Node(tag, document),
    defaultView: {ResizeObserver, requestAnimationFrame: callback => frames.push(callback)},
    getSelection: () => ({}),
  };
  const container = new Node('main', document);
  Object.assign(container, {clientHeight: 400, scrollHeight: 30_000, scrollTop: 0});
  let reads = 0;
  const renderer = createTimelineRenderer(container, input => {
    const row = new Node('article', document);
    row.textContent = input.content;
    row.getBoundingClientRect = () => { reads++; return {height: 100}; };
    return row;
  });
  const messages = Array.from({length: 206}, (_, index) => message(String(index)));
  renderer.render('s', messages);
  assert.ok(observed.size > 0);
  assert.equal(reads, 0);
  const first = [...observed][0];
  const change = {target: first, borderBoxSize: [{blockSize: 320}]};
  resized([change]);
  resized([change]);
  assert.equal(frames.length, 1);
  container.scrollTop = 20_000;
  frames.shift()();
  const leadingGap = parseFloat(container.firstChild.style.height);
  assert.ok(leadingGap >= 19_000);
  assert.equal((leadingGap - 340) % 116, 0, 'prefix includes measured row and its margin');
  assert.equal(observed.has(first), false);
  resized([{target: first, borderBoxSize: [{blockSize: 1000}]}]);
  assert.equal(frames.length, 0, 'late notification for evicted row is ignored');
  assert.equal(reads, 0);
  renderer.reset();
  assert.equal(observed.size, 0);
});
