import { actionSummary, capabilityLabel, supportedActions } from './target_actions.mjs';

const LIVE = new Set(['active', 'paused', 'pausing']);
const STATES = new Set(['none', 'connecting', 'active', 'paused', 'pausing', 'ready', 'unavailable']);
const computerID = value => typeof value === 'string' && value.length > 0 && value.length <= 256 && value.trim() === value;
function computerStatus(value) {
  if (!value || typeof value !== 'object' || !STATES.has(value.state))
    return { state: 'unavailable' };
  if (!['computer', 'textedit'].includes(value.kind))
    return value.state === 'none' ? { state: 'none' } : { state: 'unavailable', ...(computerID(value.id) ? { id: value.id } : {}) };
  const base = { state: value.state, kind: value.kind };
  if (computerID(value.id))
    base.id = value.id;
  if (value.floating === true)
    base.floating = true;
  if (['accessibility-required', 'screen-recording-required'].includes(value.issue))
    base.issue = value.issue;
  if (typeof value.session === 'string' && value.session.length > 0 && value.session.length <= 256 && Number.isSafeInteger(value.epoch) && value.epoch >= 0 && (LIVE.has(base.state) || base.state === 'ready')) {
    base.session = value.session;
    base.epoch = value.epoch;
  }
  const actions = supportedActions(value, base);
  return actions.length ? {...base, supportedActions:actions} : base;
}

export function createChatComputerView({ bridge, document, window, sessionID, isCurrent, onChange = () => { }, pollInterval = 5000 }) {
  const root = document.getElementById('chat-computer');
  const target = document.getElementById('chat-computer-target');
  const detail = document.getElementById('chat-computer-detail');
  const status = document.getElementById('chat-computer-status');
  const computer = document.getElementById('chat-computer-computer');
  const textedit = document.getElementById('chat-computer-textedit');
  const refreshButton = document.getElementById('chat-computer-refresh');
  const watch = document.getElementById('chat-computer-watch');
  const control = document.getElementById('chat-computer-control');
  const disconnect = document.getElementById('chat-computer-disconnect');
  const capabilityState = document.getElementById('chat-computer-state');
  let owner = '';
  let current = { state: 'none' };
  let busy = false;
  let generation = 0;
  let message = '';
  let timer = null;
  let destroyed = false;
  const supported = () => bridge?.computerSupported === true && typeof bridge?.chatComputer === 'function';
  const selected = () => isCurrent() ? sessionID() : '';
  const live = () => LIVE.has(current.state);
  const connected = () => live() || current.state === 'ready' || current.state === 'connecting';
  function sync() {
    const next = selected();
    if (next !== owner) {
      owner = next;
      generation++;
      busy = false;
      current = { state: 'none' };
      message = '';
    }
    return next;
  }

  function show() {
    sync();
    root.hidden = !supported() || !owner;
    if (capabilityState) {
      capabilityState.textContent = capabilityLabel(current.state, root.hidden);
      capabilityState.dataset.active = String(!root.hidden && connected());
    }
    if (root.hidden)
      return;
    target.textContent = current.kind === 'textedit' ? 'TextEdit document' : 'Computer use';
    if (current.state === 'none')
      detail.textContent = 'Choose an application window to share with this conversation.';
    else if (current.state === 'connecting')
      detail.textContent = current.kind === 'textedit' ? 'Binding the selected TextEdit document…' : 'Waiting for the selected desktop window…';
    else if (current.state === 'unavailable')
      detail.textContent = current.issue === 'accessibility-required' ? 'Allow YHC in System Settings → Privacy & Security → Accessibility, then try again.' : current.issue === 'screen-recording-required' ? 'Allow YHC in System Settings → Privacy & Security → Screen Recording, restart YHC, then try again.' : current.id ? 'The desktop connection is unavailable. You can disconnect this stale entry.' : 'Desktop status is unavailable. Refresh to check again.';
    else if (current.state === 'paused')
      detail.textContent = 'You have control. Resume the agent when you finish editing.';
    else if (current.state === 'pausing')
      detail.textContent = 'Waiting for the current desktop action to finish.';
    else if (current.state === 'ready')
      detail.textContent = 'Desktop connection is ready. The agent has control.';
    else
      detail.textContent = 'Agent has control. Pause the agent to work directly in the selected window.';
    const actions = actionSummary(current.kind, current.supportedActions);
    if (actions) detail.textContent += ` ${actions}`;
    status.textContent = message;
    status.hidden = !message;
    const blocked = busy || Boolean(current.id) || connected();
    computer.disabled = blocked;
    textedit.disabled = blocked;
    refreshButton.disabled = busy;
    const handoff = typeof current.session === 'string' && Number.isSafeInteger(current.epoch);
    watch.hidden = !current.floating || (current.kind === 'computer' ? current.state !== 'ready' : !live());
    watch.disabled = busy || current.state === 'pausing';
    control.hidden = !(handoff && (live() || current.state === 'ready'));
    control.textContent = current.state === 'paused' ? 'Resume agent' : 'Pause agent';
    control.disabled = busy || current.state === 'pausing';
    disconnect.hidden = !current.id;
    disconnect.disabled = busy;
  }
  function schedulePoll() {
    if (timer !== null) window?.clearTimeout?.(timer);
    timer = null;
    if (!supported() || destroyed) return;
    timer = window?.setTimeout?.(() => {
      timer = null;
      if (!document.hidden && selected()) void request('status');
      schedulePoll();
    }, pollInterval) ?? null;
  }

  async function request(action, value) {
    const selectedOwner = sync();
    if (destroyed || !supported() || !selectedOwner || busy)
      return current;
    const requestGeneration = ++generation;
    busy = true;
    if (action !== 'status')
      message = '';
    show();
    try {
      const next = computerStatus(await bridge.chatComputer(action, selectedOwner, value));
      if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner)
        return current;
      if (action !== 'status' || next.state !== 'none' || !current.issue)
        current = next;
    } catch {
      if (requestGeneration !== generation || selectedOwner !== selected() || selectedOwner !== owner)
        return current;
      current = { state: 'unavailable', ...(current.id ? { id: current.id } : {}) };
      message = action === 'status' ? 'Desktop status could not be read. Refresh to retry.' : 'Desktop request was interrupted. Refresh before continuing.';
    } finally {
      if (requestGeneration === generation) {
        busy = false;
        show();
        schedulePoll();
        onChange(current);
      }
    }
    return current;
  }
  const refresh = () => request('status');
  computer.addEventListener('click', () => void request('computer'));
  textedit.addEventListener('click', () => void request('textedit'));
  refreshButton.addEventListener('click', () => void refresh());
  watch.addEventListener('click', () => void request('watch', current.id));
  control.addEventListener('click', () => {
    if (typeof current.session !== 'string' || !Number.isSafeInteger(current.epoch)) return;
    void request(current.state === 'paused' ? 'resume' : 'pause', { session: current.session, epoch: current.epoch });
  });
  disconnect.addEventListener('click', () => void request('disconnect', current.id));
  const onVisible = () => { if (!document.hidden) void refresh(); };
  document.addEventListener?.('visibilitychange', onVisible);
  window?.addEventListener?.('focus', onVisible);
  schedulePoll();
  show();
  return {
    refresh, show, sync,
    get status() { return current; },
    destroy() {
      destroyed = true;
      generation++;
      if (timer !== null) window?.clearTimeout?.(timer);
      document.removeEventListener?.('visibilitychange', onVisible);
      window?.removeEventListener?.('focus', onVisible);
    },
  };
}
