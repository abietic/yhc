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
  page.evaluate = async expression => {
    assert.equal(expression, '1');
    return 1;
  };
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
  return {page, handle, stopped:() => stopped, sender:() => send, emit:text => send({data:Buffer.from(text), viewportWidth:1440, viewportHeight:900}),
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

test('a stale selected Page cannot authorize handback before its close event arrives', async () => {
  const preview = new adapter.ChromePreview();
  const {page} = tab(preview);
  const current = () => preview.request({action:'current-page'});
  const original = await current();
  assert.ok(original.page);
  const verify = page.evaluate;
  page.evaluate = async () => { throw new Error('session detached'); };
  assert.deepEqual(await current(), {page:''});
  assert.equal(preview.current().page, page);
  assert.equal(preview.watching, false);
  page.evaluate = verify;
  assert.deepEqual(await current(), original);
});

test('handoff attests a single live document even if selection changes during the check', async () => {
  for (const event of ['close','crash','switch','navigate']) {
    const preview = new adapter.ChromePreview();
    const {page, handle, navigate} = tab(preview);
    const pending = Promise.withResolvers();
    page.evaluate = () => pending.promise;
    const reply = preview.request({action:'current-page'});
    if (event === 'navigate') navigate(page.url());
    else {
      if (event === 'switch') handle.selected = false;
      else page.emit(event);
      tab(preview);
    }
    pending.resolve(1);
    assert.deepEqual(await reply, {page:''}, event);
  }
});

test('an unresponsive target fails closed without accumulating probes or accepting late success', async t => {
  t.mock.timers.enable({apis:['setTimeout']});
  const preview = new adapter.ChromePreview();
  const {page} = tab(preview);
  const pending = Promise.withResolvers();
  let calls = 0;
  page.evaluate = () => { calls++; return pending.promise; };
  const current = () => preview.request({action:'current-page'});
  const first = current();
  t.mock.timers.tick(999);
  assert.deepEqual(await first, {page:''});
  assert.deepEqual(await current(), {page:''});
  assert.equal(calls, 1);
  pending.resolve(1);
  await new Promise(resolve => setImmediate(resolve));
  assert.ok((await current()).page);
  assert.equal(calls, 2);
});

test('a busy viewer cannot keep a silent Chrome stream alive with cached replies', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  const preview = new adapter.ChromePreview();
  t.after(() => preview.expire());
  const target = tab(preview);
  const binding = preview.status();
  const frame = () => preview.request({action:'preview', binding});
  await assert.rejects(frame(), /Waiting/);
  const old = target.sender();
  target.emit('blue');
  const original = await frame();
  for (now = 250; now < 4000; now += 250) {
    assert.equal((await frame()).jpeg, original.jpeg);
  }
  assert.equal(target.stopped(), 0);
  // A late callback from the old stream cannot supply the replacement frame.
  const pending = frame();
  await new Promise(resolve => setImmediate(resolve));
  old({data:Buffer.from('late'), viewportWidth:1440, viewportHeight:900});
  target.emit('purple');
  const refreshed = await pending;
  assert.equal(target.stopped(), 1);
  assert.equal(refreshed.jpeg, Buffer.from('purple').toString('base64'));
  assert.equal(refreshed.document, original.document);
  assert.equal(refreshed.epoch, original.epoch);
  assert.equal(refreshed.session, original.session);
  now += 3950;
  target.emit('new activity');
  now += 250;
  assert.equal((await frame()).jpeg, Buffer.from('new activity').toString('base64'));
  assert.equal(target.stopped(), 1);
});

test('a silent replacement stays unavailable until it has a frame and does not restart on each poll', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  t.mock.timers.enable({apis:['setTimeout']});
  const preview = new adapter.ChromePreview();
  t.after(() => preview.expire());
  const target = tab(preview);
  const binding = preview.status();
  const frame = () => preview.request({action:'preview',binding});
  await assert.rejects(frame(), /Waiting/);
  target.emit('blue');
  now = 4000;
  const renewal = frame();
  await new Promise(resolve => setImmediate(resolve));
  t.mock.timers.tick(500);
  await assert.rejects(renewal, /Waiting/);
  assert.equal(target.stopped(),1);
  now += 500;
  await assert.rejects(frame(), /Waiting/);
  assert.equal(target.stopped(),1);
  now += 3500;
  const next = frame();
  await new Promise(resolve => setImmediate(resolve));
  target.emit('recovered');
  assert.equal((await next).jpeg, Buffer.from('recovered').toString('base64'));
  assert.equal(target.stopped(),2);
  now += 10_000;
  await preview.request({action:'status'});
  await preview.request({action:'current-page'});
  assert.equal(target.stopped(),2);
  await preview.expire();
  assert.equal(target.stopped(),3);
});

test('renewing a stale stream cannot cross a tab, a navigation or a closed viewer', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  for (const change of ['switch','navigate','hide']) {
    const preview = new adapter.ChromePreview();
    const target = tab(preview);
    const other = tab(preview,false);
    const binding = preview.status();
    const frame = () => preview.request({action:'preview', binding});
    await assert.rejects(frame(), /Waiting/);
    target.emit('old');
    now += 4000;
    const pending = frame();
    await new Promise(resolve => setImmediate(resolve));
    target.emit('new');
    if (change === 'switch') { target.handle.selected = false; other.handle.selected = true; }
    if (change === 'navigate') target.navigate(target.page.url());
    if (change === 'hide') await preview.expire();
    await assert.rejects(pending, /Waiting/);
    assert.equal(target.stopped(),2);
    assert.equal(other.stopped(),0);
    await preview.expire();
  }
});

test('expiry during asynchronous disposal prevents a new screencast from starting', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  const preview = new adapter.ChromePreview();
  const target = tab(preview);
  const cast = target.page.screencast;
  const starts = t.mock.method(cast, 'start');
  let release;
  const disposing = new Promise(resolve => { release = resolve; });
  let entered;
  const stopping = new Promise(resolve => { entered = resolve; });
  cast.showActions = async () => ({dispose:async () => { entered(); await disposing; }});
  const frame = () => preview.request({action:'preview',binding:preview.status()});
  await assert.rejects(frame(), /Waiting/);
  target.emit('blue');
  now += 4000;
  const pending = frame();
  await stopping;
  await preview.expire();
  release();
  await assert.rejects(pending, /No shared tab/);
  assert.equal(starts.mock.callCount(),1);
  assert.equal(target.stopped(),1);
});
