'use strict';

const path = require('node:path');
const { pathToFileURL } = require('node:url');

// The window belongs to a particular selection of a chat. Switching away and
// back issues a new owner, so a late handshake or frame cannot reopen it.
const passive = kind => kind === 'chrome' || kind === 'computer';

function createFloatingPreview({ manualWindowPreview = false, watchOnly = false, BrowserWindow, getMainWindow, screen, assets, ipcMain, browserControl, previewFrame, previewInput, releasePreviewInput }) {
  const file = path.join(assets, 'index.html');
  const fileURL = pathToFileURL(file).href;
  let owner = { chat: '' };
  let current;

  function close() {
    const old = current;
    current = undefined;
    if (!old) return;
    const released = old.paused && old.kind !== 'textedit' && !passive(old.kind) ? releasePreviewInput(old.directory, old.binding).catch(() => {}) : undefined;
    if (!old.window.isDestroyed()) old.window.destroy();
    return released;
  }

  function select(chat) {
    if (owner.chat !== chat) {
      close();
      owner = { chat };
    }
    return owner;
  }

  function check(record) {
    if (current !== record || record.window.isDestroyed()) throw new Error('Preview is no longer open.');
  }

  function sender(event) {
    const r = current;
    if (!r || r.window.webContents !== event.sender || !event.senderFrame ||
        event.senderFrame !== event.sender.mainFrame || event.senderFrame.url !== fileURL) {
      throw new Error('Untrusted preview window.');
    }
    return r;
  }

  function bounds(near, paused) {
    const area = screen().getDisplayMatching(near).workArea;
    const width = Math.min(area.width, paused ? 880 : 388);
    const height = Math.min(area.height, Math.round(width * 9 / 16) + 80);
    const clamp = (point, start, length) => Math.min(Math.max(start, point), start + length);
    return { width, height,
      x: clamp(near.x + near.width - width, area.x, area.width - width),
      y: clamp(near.y + near.height - height, area.y, area.height - height) };
  }

  function present(record, status, focus) {
    check(record);
    if (status.session !== record.binding.session || status.epoch < record.binding.epoch) {
      throw new Error('Preview session changed.');
    }
    record.binding = { session: status.session, epoch: status.epoch };
    const paused = status.state === 'paused';
    if (record.kind === 'textedit' || passive(record.kind)) {
      record.paused = paused;
      return;
    }
    if (record.paused !== paused) {
      if (!paused && record.window.isFocused()) record.window.blur();
      record.window.setFocusable(paused);
      record.window.setBounds(bounds(record.window.getBounds(), paused));
      record.paused = paused;
    }
    if (focus && paused) {
      record.window.show();
      record.window.focus();
    }
  }

  async function openPassive(expected, reply, status, action) {
    if (expected !== owner || !passive(reply.kind)) return;
    const pending = owner.awaiting === reply.id;
    if (action !== 'watch') {
      if (reply.kind === 'computer' && manualWindowPreview) {
        if (pending) owner.awaiting = undefined;
        return;
      }
      if (!pending && (action !== 'resume' || current)) return;
    }
    await open(expected, reply, status, false, action);
  }

  async function open(expected, reply, status, focus = false, action) {
    if (owner !== expected || !owner.chat) return;
    if (passive(reply.kind) && status.state !== 'active') {
      // Chrome takeover happens in its real tab. Do not keep a stale image
      // open while the operator owns the tab or the gate is draining.
      if (current && current.id === reply.id) close();
      return;
    }
    const bound = current && current.id === reply.id && current.binding.session === status.session;
    // Batch mode may refresh an explicitly watched binding. Attach, polling,
    // pause and resume cannot create a viewer, even in another conversation.
    if (watchOnly && action !== 'watch' && !bound) {
      if (owner.awaiting === reply.id) owner.awaiting = undefined;
      if (current?.id === reply.id) close();
      return;
    }
    owner.awaiting = undefined;
    if (bound) {
      present(current, status, focus);
      return;
    }
    close();
    const area = screen().getDisplayMatching(getMainWindow().getBounds()).workArea;
    const initial = bounds({ x:area.x, y:area.y, width:area.width - 16, height:area.height - 16 }, false);
    const window = new BrowserWindow({
      ...initial, title:reply.kind === 'computer' ? 'YHC · Shared window' : reply.kind === 'textedit' ? 'YHC · TextEdit' : reply.kind === 'chrome' ? 'YHC · Signed-in Chrome' : 'YHC · Project preview', type:'panel', frame:false, show:false,
      alwaysOnTop:true, focusable:false, acceptFirstMouse:true, resizable:false, fullscreenable:false, skipTaskbar:true,
      backgroundColor:'#1a1d21', webPreferences: {
        preload:path.join(assets, 'preload.cjs'), sandbox:true, contextIsolation:true, nodeIntegration:false,
        webSecurity:true, devTools:false,
      },
    });
    const r = { window, id:reply.id, kind:reply.kind, directory:reply.directory, binding:{session:status.session, epoch:status.epoch}, paused:false };
    current = r;
    window.once('closed', () => { if (current === r) close(); });
    window.webContents.setWindowOpenHandler(() => ({action:'deny'}));
    window.webContents.on('will-navigate', event => event.preventDefault());
    window.webContents.on('render-process-gone', () => { if (current === r) close(); });
    try {
      await window.loadFile(file);
      check(r);
      // A pause/return may have completed while the renderer loaded.
      if (r.binding.epoch === status.epoch) present(r, status, focus);
      if (r.kind === 'textedit' || passive(r.kind) || !(focus && r.paused)) window.showInactive();
    } catch (error) {
      if (current === r) close();
      throw error;
    }
  }

  ipcMain.handle('preview:frame', async event => {
    const r = sender(event);
    let frame;
    try {
      frame = await previewFrame(r.directory, r.binding, r.kind);
    } catch {
      check(r);
      // The public operator socket can also pause/resume. Refresh only the
      // identity, and never retry an input after an ambiguous acknowledgement.
      let status;
      try { status = await browserControl(r.directory, 'status', undefined, r.kind); }
      catch { if (current === r) close(); throw new Error('Preview disconnected.'); }
      check(r);
      if (status.session !== r.binding.session) { close(); throw new Error('Preview replaced.'); }
      present(r, status, false);
      throw new Error('Waiting for a fresh preview frame.');
    }
    present(r, frame, false);
    return frame;
  });
  ipcMain.handle('preview:control', async (event, action, binding) => {
    const r = sender(event);
    if (passive(r.kind)) throw new Error('Signed-in Chrome preview is view-only.');
    if (!['pause', 'resume'].includes(action) || binding?.session !== r.binding.session || binding?.epoch !== r.binding.epoch) {
      throw new Error('Refresh the preview before changing control.');
    }
    const status = await browserControl(r.directory, action, binding, r.kind);
    present(r, status, action === 'pause');
    return status;
  });
  ipcMain.handle('preview:input', async (event, binding, input) => {
    const r = sender(event);
    if (r.kind === 'textedit' || passive(r.kind) || !r.paused || binding?.session !== r.binding.session || binding?.epoch !== r.binding.epoch) {
      throw new Error('Take over the current preview first.');
    }
    const reply = await previewInput(r.directory, binding, input);
    check(r);
    const caret = reply?.caret;
    if (r.paused && r.binding.epoch === binding.epoch && Number.isFinite(caret?.x) && Number.isFinite(caret.y)) {
      return {x:caret.x, y:caret.y};
    }
  });
  ipcMain.handle('preview:hide', async event => { sender(event); await close(); });

  return { select, open, openPassive,
    ownerFor: chat => owner.chat === chat ? owner : null,
    watching: () => Boolean(current),
    bound: id => Boolean(current && id === current.id),
    close };
}
module.exports = { createFloatingPreview };
