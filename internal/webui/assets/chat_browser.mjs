import { actionSummary, capabilityLabel, supportedActions } from './target_actions.mjs';

const LIVE = new Set(['active', 'paused', 'pausing']);
const STATES = new Set(['none', 'connecting', 'active', 'paused', 'pausing', 'ready', 'unavailable', 'unsupported']);
const browserID = value => typeof value === 'string' && value.length > 0 && value.length <= 256 && value.trim() === value;
const handoffBinding = value => value && typeof value.session === 'string' && value.session.length > 0 && value.session.length <= 256 &&
  Number.isSafeInteger(value.epoch) && value.epoch >= 0;

function chromeTarget(value, originName = 'origin', pageName = 'page') {
  const origin = value?.[originName];
  const page = value?.[pageName];
  if (origin === undefined && page === undefined) return undefined;
  if (typeof origin !== 'string' || typeof page !== 'string' || !/^\/[^?#]*$/.test(page)) return undefined;
  try {
    const parsed = new URL(origin);
    if (!['http:', 'https:'].includes(parsed.protocol) || !parsed.hostname || parsed.username || parsed.password ||
        parsed.pathname !== '/' || parsed.search || parsed.hash || page.startsWith('//')) return undefined;
    return { origin: parsed.origin, page };
  } catch (_) { return undefined; }
}

function targetLabel(target) {
  return target ? target.origin + (target.page || '/') : '';
}

export function chatBrowserStatus(value) {
  if (!value || typeof value !== 'object' || !STATES.has(value.state)) return { state: 'unavailable' };
  const base = { state: value.state };
  if ((value.kind === 'preview' || value.kind === 'chrome' || value.kind === 'textedit' || value.kind === 'computer') && value.floating === true) base.floating = true;
  if (value.kind === 'preview' || value.kind === 'chrome' || value.kind === 'textedit' || value.kind === 'computer') base.kind = value.kind;
  if ((value.kind === 'textedit' || value.kind === 'computer') && ['accessibility-required', 'screen-recording-required'].includes(value.issue)) base.issue = value.issue;
  if (value.kind === 'chrome' && value.state === 'paused' && value.issue === 'chrome-target-changed') base.issue = value.issue;
  if (browserID(value.id)) base.id = value.id;
  if (value.kind === 'chrome') Object.assign(base, chromeTarget(value));
  else if (value.kind !== 'chrome' && value.kind !== 'textedit' && value.kind !== 'computer' && typeof value.origin === 'string' && /^http:\/\/127\.0\.0\.1:[1-9][0-9]{0,4}$/.test(value.origin)) base.origin = value.origin;
  if (value.kind !== 'chrome' && value.kind !== 'textedit' && value.kind !== 'computer' && typeof value.page === 'string' && /^\/[^?#]*$/.test(value.page)) base.page = value.page;
  if (value.kind === 'chrome' && value.state === 'paused') {
    const resumeTarget = chromeTarget(value, 'resumeOrigin', 'resumePage');
    if (resumeTarget) {
      base.resumeOrigin = resumeTarget.origin;
      base.resumePage = resumeTarget.page;
    }
  }
  if (value.kind === 'chrome' && value.state === 'ready') {
    // Older backends can report a connected tab without a handoff lease.
    // It stays observable, but cannot offer control without that binding.
    return handoffBinding(value) ? { ...base, session:value.session, epoch:value.epoch } : base;
  }
  if (!LIVE.has(value.state)) return base;
  if (!base.kind || !base.id || typeof value.session !== 'string' || !Number.isSafeInteger(value.epoch) || value.epoch < 0) return { state: 'unavailable', ...(base.id ? { id: base.id } : {}) };
  const actions = supportedActions(value, { ...base, session:value.session });
  return { ...base, session: value.session, epoch: value.epoch, ...(actions.length ? {supportedActions:actions} : {}) };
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
  const textedit = document.getElementById('chat-browser-textedit');
  const refreshButton = document.getElementById('chat-browser-refresh');
  const watch = document.getElementById('chat-browser-watch');
  const control = document.getElementById('chat-browser-control');
  const disconnect = document.getElementById('chat-browser-disconnect');
  const capabilityState = document.getElementById('chat-browser-state');
  let owner = '';
  let current = { state: 'none' };
  let busy = false;
  let generation = 0;
  let message = '';
  let ownershipPending = false;
  let timer = null;
  let destroyed = false;

  // browserUse is the session-scoped bridge. Keep chatBrowser only as the
  // compatibility path for older desktop hosts.
  function browserUse() { return typeof bridge?.browserUse === 'function' ? bridge.browserUse.bind(bridge) : bridge?.chatBrowser?.bind(bridge); }
  function supported() { return typeof browserUse() === 'function'; }
  function legacyTextEdit() { return typeof bridge?.browserUse !== 'function' && bridge?.textEditSupported === true; }
  function selected() { return isCurrent() ? sessionID() : ''; }
  function live() { return LIVE.has(current.state); }
  function connected() { return live() || current.state === 'ready' || current.state === 'connecting'; }
  function sync() {
    const next = selected();
    if (next === owner) return next;
    void bridge?.selectPreviewChat?.(next)?.catch(() => {});
    owner = next; generation++; busy = false; current = { state: 'none' }; message = ''; ownershipPending = false;
    return next;
  }
  function visible() { return supported() && Boolean(selected()); }
  function currentChromeTarget() { return targetLabel(chromeTarget(current)); }
  function resumeChromeTarget() { return targetLabel(chromeTarget(current, 'resumeOrigin', 'resumePage')); }
  function nextPollInterval() {
    return current.kind === 'chrome' && current.floating && connected() ? Math.min(1000, pollInterval) : pollInterval;
  }
  function schedulePoll() {
    if (timer !== null) window?.clearTimeout?.(timer);
    timer = null;
    if (!supported() || destroyed) return;
    timer = window?.setTimeout?.(() => {
      timer = null;
      if (!document.hidden && selected()) void request('status');
      schedulePoll();
    }, nextPollInterval()) ?? null;
  }
  function show() {
    sync(); root.hidden = !visible();
    if (capabilityState) {
      capabilityState.textContent = capabilityLabel(current.state, root.hidden);
      capabilityState.dataset.active = String(!root.hidden && connected());
    }
    if (root.hidden) return;
    target.textContent = current.kind === 'preview' ? 'Project preview' : current.kind === 'chrome' ? 'Signed-in Chrome' : current.kind === 'textedit' ? 'TextEdit document' : 'Browser';
    if (ownershipPending) detail.textContent = 'Confirming Chrome control ownership. Pause, return control, and preview actions are unavailable until the status refresh completes.';
    else if (current.state === 'connecting') detail.textContent = current.kind === 'chrome'
      ? 'Connecting Chrome. If the Playwright Extension opens, select the intended tab and allow access.'
      : current.kind === 'textedit' ? 'Binding the selected TextEdit document…' : 'Opening the project preview…';
    else if (current.state === 'ready') {
      const label = current.kind === 'chrome' && current.floating ? currentChromeTarget() : current.origin ? current.origin + (current.page || '/') : '';
      const location = current.kind === 'chrome' && current.floating
        ? label ? ` · Current tab ${label}` : ' · Current shared tab is unavailable'
        : label ? ` · Initially selected ${label}` : '';
      detail.textContent = `Chrome connected${location}.${handoffBinding(current) ? ' Agent has control. Take over to use the approved tab directly.' : ' Manage the allowed tabs in the Playwright Extension.'}`;
    }
    else if (current.state === 'none') detail.textContent = legacyTextEdit()
      ? 'Open one isolated local preview, use your signed-in Chrome tab, or select an open plain TextEdit document.'
      : 'Open one isolated local preview, or use your signed-in Chrome tab.';
    else if (current.state === 'unsupported') detail.textContent = 'Browser control is unavailable on this platform.';
    else if (current.state === 'unavailable' && current.kind === 'textedit') {
      if (current.issue === 'accessibility-required') detail.textContent = 'Allow YHC in System Settings → Privacy & Security → Accessibility, then choose the document again.';
      else if (current.issue === 'screen-recording-required') detail.textContent = 'Allow YHC in System Settings → Privacy & Security → Screen Recording, restart YHC, then choose the document again.';
      else detail.textContent = 'Open the selected .txt file in its own visible TextEdit window. Disconnect and choose it again.';
    }
    else if (current.state === 'unavailable') detail.textContent = current.id ? 'The browser connection is unavailable. You can disconnect this stale browser entry.' : 'Browser status is unavailable. Refresh to check again.';
    else if (current.kind === 'textedit') {
      detail.textContent = current.state === 'paused' ? 'You have control in TextEdit. Resume the agent when you finish editing.'
        : current.state === 'pausing' ? 'Waiting for the current TextEdit action to finish.' : 'Agent has control. Pause the agent to edit the document in TextEdit.';
    }
    else {
      const ownership = current.state === 'paused' ? 'You have control' : current.state === 'pausing' ? 'Waiting for agent actions to stop' : 'Agent has control';
      if (current.kind === 'chrome' && current.floating) {
        const label = currentChromeTarget();
        const resume = resumeChromeTarget();
        detail.textContent = current.issue === 'chrome-target-changed'
          ? `${ownership}. ${label ? 'Current tab ' + label : 'Current shared tab is unavailable'}. Restore ${resume || 'the original shared tab'}, then Return control. Reconnect if the tab was closed.`
          : label ? `${ownership} · Current tab ${label}. You can work directly in the approved tab.`
          : resume ? `${ownership} · Current shared tab is unavailable. Restore ${resume}, then Return control. Reconnect if the tab was closed.`
          : `${ownership} · Current shared tab is unavailable. Reconnect Chrome if it was closed.`;
      } else if (current.kind === 'chrome') {
        const label = currentChromeTarget();
        detail.textContent = ownership + (label ? ' · Initially selected ' + label : '') + '. You can work directly in the approved tab.';
      } else {
        detail.textContent = `${ownership}${current.origin ? ` · ${current.origin}` : ''}${current.page ? ` · ${current.page}` : ''}. Preview navigation stays within its approved local origin.`;
      }
    }
    const actions = actionSummary(current.kind, current.supportedActions);
    if (actions) detail.textContent += ` ${actions}`;
    status.textContent = message; status.hidden = !message;
    const blocked = busy || Boolean(current.id) || connected();
    preview.disabled = blocked; chrome.disabled = blocked; textedit.hidden = !legacyTextEdit(); textedit.disabled = blocked || !legacyTextEdit(); port.disabled = blocked;
    refreshButton.disabled = busy;
    const chromeHandoff = current.kind === 'chrome' && ['ready', 'pausing', 'paused'].includes(current.state) && handoffBinding(current);
    const canWatch = current.kind === 'chrome' ? current.state === 'ready' : live() || current.state === 'ready';
    watch.hidden = ownershipPending || !current.floating || !canWatch; watch.disabled = busy || current.state === 'pausing';
    control.hidden = ownershipPending || !(live() || chromeHandoff); control.textContent = current.kind === 'textedit' ? (current.state === 'paused' ? 'Resume agent' : 'Pause agent') : current.state === 'paused' ? 'Return control' : 'Take over'; control.disabled = busy || current.state === 'pausing';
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
      const next = chatBrowserStatus(await browserUse()(action, selectedOwner, value));
      if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner) return current;
      if (action === 'status' && current.issue === 'chrome-target-changed' &&
          next.id === current.id && next.epoch === current.epoch && next.state === 'paused') {
        next.issue = current.issue;
      }
      if (action !== 'status' || next.state !== 'none' || current.kind !== 'textedit' || !current.issue) current = next;
    } catch {
      if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner) return current;
      if ((action === 'pause' || action === 'resume') && current.kind === 'chrome') {
        ownershipPending = true;
        message = 'Chrome control response was interrupted. Confirming ownership…';
        show();
        try {
          const confirmed = chatBrowserStatus(await browserUse()('status', selectedOwner));
          if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner) return current;
          current = confirmed;
          ownershipPending = false;
          message = 'Chrome control ownership was refreshed.';
        } catch {
          if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner) return current;
          ownershipPending = false;
          current = { state: 'unavailable', ...(current.id ? { id: current.id } : {}) };
          message = 'Chrome control ownership could not be confirmed. Refresh or disconnect before continuing.';
        }
        return current;
      }
      if (action === 'watch' && current.kind === 'chrome' && current.state === 'ready') {
        message = 'Chrome is connected. The preview could not open. Use Show preview to retry.';
        return current;
      }
      current = { state: 'unavailable', ...(current.id ? { id: current.id } : {}) };
      message = action === 'textedit' ? 'Could not share this document. Open the .txt file in TextEdit and check Accessibility and Screen Recording access.' : action === 'preview' ? 'Preview could not start. Check its local port and try again.' : action === 'chrome' ? 'Chrome connection is unavailable. Check Desktop setup and retry.' : action === 'status' ? 'Browser status could not be read. Refresh to retry.' : 'Browser request was interrupted. Refresh before continuing.';
    } finally {
      if (requestGeneration === generation) { busy = false; show(); schedulePoll(); onChange(current); }
    }
    return current;
  }
  function refresh() { return request('status'); }
  preview.addEventListener('click', () => { const value = parsePreviewPort(port.value); if (value === null) { message = 'Enter a local preview non-default local port between 1 and 65535.'; show(); return; } void request('preview', value); });
  chrome.addEventListener('click', () => void request('chrome'));
  textedit.addEventListener('click', () => void request('textedit'));
  refreshButton.addEventListener('click', () => void refresh());
  watch.addEventListener('click', () => void request('watch', current.id));
  control.addEventListener('click', () => {
    if (!handoffBinding(current)) return;
    void request(current.state === 'paused' ? 'resume' : 'pause', { session: current.session, epoch: current.epoch });
  });
  disconnect.addEventListener('click', () => void request('disconnect', current.id));
  const onVisible = () => { if (!document.hidden) void refresh(); };
  document.addEventListener?.('visibilitychange', onVisible); window?.addEventListener?.('focus', onVisible);
  schedulePoll();
  show();
  return { refresh, show, sync, get status() { return current; }, destroy() { void bridge?.selectPreviewChat?.('')?.catch(() => {}); destroyed = true; generation++; if (timer !== null) window?.clearTimeout?.(timer); document.removeEventListener?.('visibilitychange', onVisible); window?.removeEventListener?.('focus', onVisible); } };
}
