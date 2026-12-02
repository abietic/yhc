import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import adapter from '../browser-use/chrome-preview.cjs';

function tab(preview, selected = true) {
  const page = new EventEmitter();
  const handle = {selected, isCurrentTab() { return this.selected; }};
  let send;
  let stopped = 0;
  let url = 'https://example.com/';
  page.isClosed = () => false;
  page.url = () => url;
  page.mainFrame = () => page;
  page.screencast = {
    async start(options) {
      assert.equal(options.path, undefined);
      send = options.onFrame;
      return {dispose:async () => { stopped++; }};
    },
    async showActions(options) {
      assert.equal(options.style.title, 'display:none');
      return {dispose:async () => {}};
    },
  };
  preview.add(page, handle);
  return {page, handle, stopped:() => stopped, emit:text => send({data:Buffer.from(text), viewportWidth:1440, viewportHeight:900}),
    navigate(next) { url = next; page.emit('framenavigated', page); }};
}

test('watching follows only the current extension tab and discards late frames after navigation and removal', async () => {
  const preview = new adapter.ChromePreview();
  const first = tab(preview);
  const other = tab(preview, false);
  const binding = await preview.request({action:'status'});
  const frame = () => preview.request({action:'preview', binding});
  await assert.rejects(frame(), /Waiting/);
  first.emit('first');
  const initial = await frame();
  assert.equal(initial.origin, 'https://example.com');
  assert.equal(initial.page, '/');
  assert.equal(initial.jpeg, Buffer.from('first').toString('base64'));
  assert.equal(initial.width, 960);
  first.handle.selected = false; other.handle.selected = true;
  await assert.rejects(frame(), /Waiting/);
  first.emit('late');
  other.emit('second');
  const second = await frame();
  assert.equal(second.jpeg, Buffer.from('second').toString('base64'));
  assert.notEqual(second.document, initial.document);
  other.navigate('https://example.org/next?private=value#fragment');
  other.emit('old document');
  await assert.rejects(frame(), /Waiting/);
  other.emit('new document');
  const next = await frame();
  assert.notEqual(next.document, second.document);
  assert.equal(next.origin + next.page, 'https://example.org/next');
  assert.equal(preview.status().origin + preview.status().page, 'https://example.org/next');
  const identity = await preview.request({action:'current-page'});
  assert.equal(identity.origin + identity.path, 'https://example.org/next');
  assert.ok(!JSON.stringify([next, identity]).includes('private=value'));
  other.navigate('chrome://settings');
  assert.equal(preview.status().origin, undefined);
  await assert.rejects(frame(), /No shared tab/);
  other.page.emit('close');
  first.page.emit('crash');
  await assert.rejects(frame(), /No shared tab/);
  await preview.expire();
});

test('Chrome preview permits only watching and releases capture when demand stops', async () => {
  const preview = new adapter.ChromePreview();
  const target = tab(preview);
  const binding = preview.status();
  for (const action of ['input','pause','resume','select','release']) {
    await assert.rejects(preview.request({action,binding}), /Invalid/);
  }
  await assert.rejects(preview.request({action:'preview',binding:{...binding,session:'other'}}), /Invalid/);
  await assert.rejects(preview.request({action:'preview',binding}), /Waiting/);
  target.emit('before hide');
  await preview.expire();
  assert.equal(target.stopped(), 1);
  target.emit('late');
  await assert.rejects(preview.request({action:'preview',binding}), /Waiting/);
  await preview.expire();
});

test('handoff follows the same page across navigation and rejects a replacement at the same URL', async () => {
  const preview = new adapter.ChromePreview();
  const selected = tab(preview);
  const current = async () => (await preview.request({action:'current-page'})).page;
  const original = await current();
  assert.ok(original);
  selected.navigate(selected.page.url() + 'changed');
  assert.equal(await current(), original);
  selected.page.emit('close');
  assert.equal(await current(), '');
  tab(preview);
  assert.notEqual(await current(), original);
});
