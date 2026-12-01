const LIVE = new Set(['active', 'paused', 'pausing']);
const STATES = new Set(['none', 'connecting', 'active', 'paused', 'pausing', 'ready', 'unavailable', 'unsupported']);
const browserID = value => typeof value === 'string' && value.length > 0 && value.length <= 256 && value.trim() === value;

export function chatBrowserStatus(value) {
  if (!value || typeof value !== 'object' || !STATES.has(value.state)) return { state: 'unavailable' };
  const base = { state: value.state };
  if (value.kind === 'preview' && value.floating === true) base.floating = true;
  if (value.kind === 'preview' || value.kind === 'chrome') base.kind = value.kind;
  if (browserID(value.id)) base.id = value.id;
  if (value.kind === 'chrome' && typeof value.origin === 'string' && /^https?:\/\/[^\s/?#@]+$/.test(value.origin)) base.origin = value.origin;
  else if (typeof value.origin === 'string' && /^http:\/\/127\.0\.0\.1:[1-9][0-9]{0,4}$/.test(value.origin)) base.origin = value.origin;
  if (typeof value.page === 'string' && /^\/[^?#]*$/.test(value.page)) base.page = value.page;
  if (!LIVE.has(value.state)) return base;
  if (!base.kind || !base.id || typeof value.session !== 'string' || !Number.isSafeInteger(value.epoch) || value.epoch < 0) return { state: 'unavailable', ...(base.id ? { id: base.id } : {}) };
  return { ...base, session: value.session, epoch: value.epoch };
}

export function parsePreviewPort(value) {
  if (typeof value !== 'string' || !/^[1-9][0-9]{0,4}$/.test(value)) return null;
  const port = Number(value);
  return Number.isSafeInteger(port) && port >= 1 && port <= 65535 && port !== 80 ? port : null;
}

export function createChatBrowserView({ bridge, document, window, sessionID, isCurrent, onChange = () => {}, pollInterval = 5000 }) {
  const root = document.getElementById('chat-browser');
  const target = document.getElementById('chat-browser-target');
  const detail = document.getElementById('chat-browser-detail');
  const status = document.getElementById('chat-browser-status');
  const port = document.getElementById('chat-browser-port');
  const preview = document.getElementById('chat-browser-preview');
  const chrome = document.getElementById('chat-browser-chrome');
  const refreshButton = document.getElementById('chat-browser-refresh');
  const watch = document.getElementById('chat-browser-watch');
  const control = document.getElementById('chat-browser-control');
  const disconnect = document.getElementById('chat-browser-disconnect');
  let owner = '';
  let current = { state: 'none' };
  let busy = false;
  let generation = 0;
  let message = '';
  let timer = null;
  let destroyed = false;

  function supported() { return typeof bridge?.chatBrowser === 'function'; }
  function selected() { return isCurrent() ? sessionID() : ''; }
  function live() { return LIVE.has(current.state); }
  function connected() { return live() || current.state === 'ready' || current.state === 'connecting'; }
  function sync() {
    const next = selected();
    if (next === owner) return next;
    void bridge?.selectPreviewChat?.(next)?.catch(() => {});
    owner = next; generation++; busy = false; current = { state: 'none' }; message = '';
    return next;
  }
  function visible() { return supported() && Boolean(selected()); }
  function show() {
    sync(); root.hidden = !visible(); if (root.hidden) return;
    target.textContent = current.kind === 'preview' ? 'Project preview' : current.kind === 'chrome' ? 'Signed-in Chrome' : 'Browser';
    if (current.state === 'connecting') detail.textContent = current.kind === 'chrome'
      ? 'Connecting Chrome. If the Playwright Extension opens, select the intended tab and allow access.'
      : 'Opening the project preview…';
    else if (current.state === 'ready') detail.textContent = `Chrome connected${current.origin ? ' · Initially selected '+current.origin+(current.page || '/') : ''}. Manage the allowed tabs in the Playwright Extension.`;
    else if (current.state === 'none') detail.textContent = 'Open one isolated local preview, or use your signed-in Chrome tab.';
    else if (current.state === 'unsupported') detail.textContent = 'Browser control is unavailable on this platform.';
    else if (current.state === 'unavailable') detail.textContent = current.id ? 'The browser connection is unavailable. You can disconnect this stale browser entry.' : 'Browser status is unavailable. Refresh to check again.';
    else { const ownership = current.state === 'paused' ? 'You have control' : current.state === 'pausing' ? 'Waiting for agent actions to stop' : 'Agent has control'; detail.textContent = `${ownership}${current.origin ? ` · ${current.origin}` : ''}${current.page ? ` · ${current.page}` : ''}. Preview navigation stays within its approved local origin.`; }
    status.textContent = message; status.hidden = !message;
    const blocked = busy || Boolean(current.id) || connected();
    preview.disabled = blocked; chrome.disabled = blocked; port.disabled = blocked;
    refreshButton.disabled = busy;
    watch.hidden = !current.floating || !live(); watch.disabled = busy || current.state === 'pausing';
    control.hidden = !live(); control.textContent = current.state === 'paused' ? 'Return control' : 'Take over'; control.disabled = busy || current.state === 'pausing';
    disconnect.hidden = !current.id; disconnect.disabled = busy;
  }
  async function request(action, value) {
    const selectedOwner = sync();
    if (destroyed || !supported() || !selectedOwner || busy) return current;
    const requestGeneration = ++generation;
    busy = true;
    if (action !== 'status') message = '';
    show();
    try {
      const next = chatBrowserStatus(await bridge.chatBrowser(action, selectedOwner, value));
      if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner) return current;
      current = next;
    } catch {
      if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner) return current;
      current = { state: 'unavailable', ...(current.id ? { id: current.id } : {}) };
      message = action === 'preview' ? 'Preview could not start. Check its local port and try again.' : action === 'chrome' ? 'Chrome connection is unavailable. Check Desktop setup and retry.' : action === 'status' ? 'Browser status could not be read. Refresh to retry.' : 'Browser request was interrupted. Refresh before continuing.';
    } finally {
      if (requestGeneration === generation) { busy = false; show(); onChange(current); }
    }
    return current;
  }
  function refresh() { return request('status'); }
  preview.addEventListener('click', () => { const value = parsePreviewPort(port.value); if (value === null) { message = 'Enter a local preview non-default local port between 1 and 65535.'; show(); return; } void request('preview', value); });
  chrome.addEventListener('click', () => void request('chrome'));
  refreshButton.addEventListener('click', () => void refresh());
  watch.addEventListener('click', () => void request('watch', current.id));
  control.addEventListener('click', () => void request(current.state === 'paused' ? 'resume' : 'pause', { session: current.session, epoch: current.epoch }));
  disconnect.addEventListener('click', () => void request('disconnect', current.id));
  const onVisible = () => { if (!document.hidden) void refresh(); };
  document.addEventListener?.('visibilitychange', onVisible); window?.addEventListener?.('focus', onVisible);
  if (supported()) timer = window?.setInterval?.(() => { if (!document.hidden && selected()) void refresh(); }, pollInterval);
  show();
  return { refresh, show, sync, get status() { return current; }, destroy() { void bridge?.selectPreviewChat?.('')?.catch(() => {}); destroyed = true; generation++; if (timer !== null) window?.clearInterval?.(timer); document.removeEventListener?.('visibilitychange', onVisible); window?.removeEventListener?.('focus', onVisible); } };
}
