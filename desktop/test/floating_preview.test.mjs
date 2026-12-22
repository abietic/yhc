import { test } from 'node:test';
import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import { pathToFileURL } from 'node:url';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { createFloatingPreview } = require('../floating_preview.cjs');

function fixture(manualWindowPreview = false, watchOnly = false) {
  const windows = [];
  const handlers = new Map();
  const releases = [];
  const file = '/fixture/floating-preview/index.html';
  class Window extends EventEmitter {
    constructor(options) {
      super(); this.options = options;
      const {x, y, width, height} = options;
      this.bounds = {x, y, width, height};
      this.webContents = new EventEmitter();
      this.webContents.mainFrame = { url: pathToFileURL(file).href };
      this.webContents.setWindowOpenHandler = () => {};
      windows.push(this);
    }
    async loadFile() {}
    setMenuBarVisibility() {}
    showInactive() { this.visible = true; }
    show() { this.visible = true; }
    focus() { this.focused = true; }
    blur() { this.focused = false; }
    isFocused() { return !!this.focused; }
    setFocusable(next) { this.focusable = next; }
    isFocusable() { return !!this.focusable; }
    getBounds() { return this.bounds; }
    setBounds(next) { this.bounds = next; }
    destroy() { this.destroyed = true; this.emit('closed'); }
    isDestroyed() { return !!this.destroyed; }
  }
  const binding = {session:'driver',epoch:0,state:'active',origin:'http://127.0.0.1:3456',page:'/'};
  const controls = [];
  let capture = async () => ({...binding, jpeg:'fixture'});
  const main = { getBounds: () => ({x:0,y:0,width:900,height:800}) };
  const host = createFloatingPreview({ manualWindowPreview, watchOnly, BrowserWindow: Window, getMainWindow: () => main,
    screen: () => ({getDisplayMatching: () => ({workArea:{x:0,y:0,width:1000,height:800}})}),
    assets:'/fixture/floating-preview', ipcMain:{handle:(name,fn)=>handlers.set(name,fn)},
    browserControl: async (_dir, action) => { controls.push(action); return action === 'status' ? binding : ({...binding,epoch:1,state:'paused'}); },
    previewFrame: (...args)=>capture(...args), previewInput: async()=>{}, releasePreviewInput: async (dir, owner)=>{ releases.push({dir,owner}); } });
  const call = (name,win,...args) => handlers.get('preview:'+name)({sender:win.webContents,senderFrame:win.webContents.mainFrame},...args);
  return {windows,host,call,binding,releases,controls,setCapture(fn){ capture=fn; }};
}

test('watch is nonactivating, late frames and other senders cannot follow the next chat', async () => {
  const f=fixture();
  const owner=f.host.select('A');
  await f.host.open(owner, {id:'b',directory:'/private/session'}, f.binding);
  const win=f.windows[0];
  assert.equal(win.options.show,false);
  assert.equal(win.options.focusable,false);
  assert.equal(win.visible,true);
  assert.equal(win.focused,undefined);
  let release;
  const pendingFrame=new Promise(resolve=>{release=resolve;});
  f.setCapture(()=>pendingFrame);
  const frame=f.call('frame',win);
  await new Promise(resolve=>setImmediate(resolve));
  f.host.select('B');
  release({...f.binding,jpeg:'private frame'});
  await assert.rejects(frame);
  assert.ok(win.isDestroyed());
  await assert.rejects(f.call('input',win,f.binding,{kind:'text',text:'draft'}));
  await f.host.open(owner,{id:'b',directory:'/private/session'},f.binding);
  assert.equal(f.windows.length,1);
});

test('only an acknowledged takeover focuses or enlarges the window', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  await f.host.open(owner, {id:'browser',directory:'/fixture/socket'}, f.binding);
  const win = f.windows[0];
  const small = win.bounds;
  await assert.rejects(f.call('input',win,f.binding,{kind:'text',text:'early'}));
  await assert.rejects(f.call('control', win, 'pause', {...f.binding,epoch:4}));
  await f.call('control', win, 'pause', f.binding);
  assert.equal(win.focusable, true);
  assert.equal(win.focused, true);
  assert.ok(win.bounds.width > small.width);
  await assert.rejects(f.call('input',win,f.binding,{kind:'text',text:'old epoch'}));
  await f.call('hide',win);
  assert.equal(win.isDestroyed(),true);
  assert.deepEqual(f.releases, [{dir:'/fixture/socket', owner:{session:'driver',epoch:1}}]);
});

test('returning control releases the keyboard and keeps the preview visible', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  const reply = {id:'browser', directory:'/fixture/socket'};
  await f.host.open(owner, reply, f.binding);
  const win = f.windows[0];
  const small = win.bounds;
  await f.call('control', win, 'pause', f.binding);
  await f.host.open(owner, reply, {...f.binding, epoch:2, state:'active'});
  assert.equal(win.isFocused(), false);
  assert.equal(win.isFocusable(), false);
  assert.equal(win.visible, true);
  assert.deepEqual(win.bounds, small);
});

test('pausing a TextEdit document leaves the panel passive and rejects keyboard input', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  const reply = {id:'native', kind:'textedit', directory:'/fixture/socket'};
  await f.host.open(owner, reply, f.binding);
  const win = f.windows[0];
  await f.call('control', win, 'pause', f.binding);
  assert.equal(win.isFocusable(), false);
  assert.equal(win.isFocused(), false);
  await assert.rejects(f.call('input', win, {session:'driver', epoch:1}, {kind:'text', text:'test'}));
  await f.call('hide', win);
  assert.deepEqual(f.releases, []);
});

test('signed-in Chrome stays a passive viewer and refreshes its frame identity after a stale frame', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  const reply = {id:'chrome', kind:'chrome', directory:'/fixture/socket'};
  const status = {...f.binding};
  await f.host.open(owner, reply, status);
  const win = f.windows[0];
  assert.equal(win.options.focusable, false);
  assert.equal(win.visible, true);
  await assert.rejects(f.call('control', win, 'pause', status), /view-only/);
  await assert.rejects(f.call('input', win, status, {kind:'text', text:'draft'}));
  f.setCapture(async () => { throw new Error('tab changed'); });
  await assert.rejects(f.call('frame', win), /fresh preview/);
  assert.deepEqual(f.controls, ['status']);
  await f.call('hide', win);
  assert.deepEqual(f.releases, []);
});

test('Chrome handoff closes the passive viewer and does not reopen it while paused', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  const reply = {id:'chrome', kind:'chrome', directory:'/fixture/socket'};
  await f.host.open(owner, reply, f.binding);
  const win = f.windows[0];
  await f.host.open(owner, reply, {...f.binding, state:'pausing', epoch:1});
  assert.equal(win.isDestroyed(), true);
  await f.host.open(owner, reply, {...f.binding, state:'paused', epoch:2});
  assert.equal(f.windows.length, 1);
});

test('hiding an in-flight computer preview stops reads and preserves the active target for rewatch', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  const target = {kind:'computer', id:'window', directory:'/private/window'};
  await f.host.open(owner, target, f.binding);
  const win = f.windows[0];
  let resolveFrame, calls = 0;
  f.setCapture(() => { calls++; return new Promise(resolve => { resolveFrame = resolve; }); });
  const pending = f.call('frame', win);
  await f.call('hide', win);
  assert.equal(f.host.watching(), false);
  assert.ok(win.isDestroyed());
  await assert.rejects(f.call('frame', win));
  await f.host.open(owner, target, f.binding);
  resolveFrame({...f.binding, jpeg:'late'});
  await assert.rejects(pending);
  assert.equal(calls, 1);
  assert.equal(f.host.bound(target.id), true);
  assert.deepEqual(f.controls, []);
  assert.deepEqual(f.releases, []);
  f.setCapture(async () => ({...f.binding, jpeg:'fresh'}));
  assert.equal((await f.call('frame', f.windows[1])).jpeg, 'fresh');
  await assert.rejects(f.call('input', f.windows[1], f.binding, {kind:'text', text:'blocked'}));
  f.host.close();
});

test('manual window preview waits for Watch and never auto-opens on resume', async () => {
  const f = fixture(true);
  const owner = f.host.select('A');
  const target = {kind:'computer', id:'window', directory:'/private/window'};
  owner.awaiting = target.id;
  for (const action of ['computer', 'status', 'resume']) {
    await f.host.openPassive(owner, target, f.binding, action);
  }
  assert.equal(f.windows.length, 0);
  assert.equal(owner.awaiting, undefined);
  await f.host.openPassive(owner, target, f.binding, 'watch');
  assert.equal(f.windows.length, 1);
  assert.equal((await f.call('frame', f.windows[0])).jpeg, 'fixture');
  await f.call('hide', f.windows[0]);
  await f.host.openPassive(owner, target, f.binding, 'resume');
  assert.equal(f.host.watching(), false);
  owner.awaiting = 'tab';
  await f.host.openPassive(owner, {...target, kind:'chrome', id:'tab'}, f.binding, 'status');
  assert.ok(f.host.bound('tab'));
  f.host.select('B');
  await f.host.openPassive(owner, target, f.binding, 'watch');
  assert.equal(f.host.watching(), false);
});

test('normal window preview still auto-opens on attach and resume only', async () => {
  const f = fixture();
  const owner = f.host.select('A');
  const target = {kind:'computer', id:'window', directory:'/private/window'};
  owner.awaiting = target.id;
  await f.host.openPassive(owner, target, f.binding, 'status');
  assert.ok(f.host.bound('window'));
  await f.call('hide', f.windows[0]);
  await f.host.openPassive(owner, target, f.binding, 'status');
  assert.equal(f.host.watching(), false);
  await f.host.openPassive(owner, target, f.binding, 'resume');
  assert.ok(f.host.bound('window'));
  f.host.close();
});

test('watch-only policy never creates a viewer implicitly, including a new binding in another chat', async () => {
  const f = fixture(false, true);
  let reads = 0;
  f.setCapture(async () => { reads++; return {...f.binding, jpeg:'test'}; });
  for (const [i, kind] of ['preview','computer','textedit','chrome'].entries()) {
    const owner = f.host.select(i ? 'B' : 'A');
    const target = {kind, id:'binding-' + i, directory:'/fixture/' + kind};
    const invoke = action => kind === 'computer' || kind === 'chrome'
      ? f.host.openPassive(owner, target, f.binding, action)
      : f.host.open(owner, target, f.binding, action === 'pause', action);
    owner.awaiting = target.id;
    for (const action of ['status','pause','resume']) await invoke(action);
    assert.equal(f.windows.length, i);
    assert.equal(owner.awaiting, undefined);
    await invoke('watch');
    assert.equal(f.windows.length, i + 1);
    assert.equal((await f.call('frame', f.windows[i])).jpeg, 'test');
    await invoke('status');
    await f.call('hide', f.windows[i]);
    await invoke('resume');
    await assert.rejects(f.call('frame', f.windows[i]), /Untrusted/);
    assert.equal(f.windows.length, i + 1);
    assert.equal(reads, i + 1);
  }
});
