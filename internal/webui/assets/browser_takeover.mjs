const LIVE_STATES = new Set(['active', 'pausing', 'paused']);

export function browserTakeoverStatus(value) {
  if (!value || typeof value !== 'object') return { state: 'unavailable' };
  if (['unconfigured', 'unavailable', 'unsupported'].includes(value.state)) {
    return { state: value.state };
  }
  if (!LIVE_STATES.has(value.state) || typeof value.origin !== 'string' ||
      typeof value.session !== 'string' || !Number.isSafeInteger(value.epoch) || value.epoch < 0) {
    return { state: 'unavailable' };
  }
  return {
    state: value.state,
    origin: value.origin,
    page: typeof value.page === 'string' && /^\/[^?#]*$/.test(value.page) ? value.page : null,
    session: value.session,
    epoch: value.epoch,
  };
}

export function createBrowserTakeoverView({ bridge, document, window, pollInterval = 5000 }) {
  const root = document.getElementById('browser-takeover');
  const target = document.getElementById('browser-takeover-target');
  const detail = document.getElementById('browser-takeover-detail');
  const primary = document.getElementById('browser-takeover-action');
  const choose = document.getElementById('browser-takeover-select');
  const status = document.getElementById('browser-takeover-status');
  const capabilityState = document.getElementById('browser-takeover-state');
  let current = { state: 'unconfigured' };
  let busy = false;
  let pendingAction = '';
  let request = 0;
  let timer = null;
  let statusPending = null;

  function supported() {
    return typeof bridge?.browserControl === 'function';
  }

  function show(message = '') {
    const live = LIVE_STATES.has(current.state);
    root.hidden = !supported() || current.state === 'unsupported';
    if (capabilityState) {
      capabilityState.textContent = root.hidden ? 'Unavailable' : live ? (current.state === 'paused' ? 'You control' : 'Active') : 'Ready';
      capabilityState.dataset.active = String(live);
    }
    if (root.hidden) return;
    target.textContent = live ? `Isolated browser · ${current.origin}` : 'Isolated browser control';
    const ownership = { active: 'Agent has control', pausing: 'Waiting for agent actions to stop', paused: 'You have control' };
    if (pendingAction === 'pause') ownership.active = 'Waiting for agent actions to stop';
    if (pendingAction === 'resume') ownership.paused = 'Returning control to the agent';
    detail.textContent = live
      ? `${ownership[current.state]}${current.page ? ` · ${current.page}` : ''}`
      : current.state === 'unavailable'
        ? 'Browser control is disconnected. Choose its private control directory to reconnect.'
        : 'Choose the private control directory created for this browser session.';
    primary.textContent = live ? (current.state === 'paused' ? 'Return control' : 'Take over') : 'Connect';
    primary.disabled = busy || (live && current.state === 'pausing');
    choose.hidden = !live;
    choose.disabled = busy;
    status.textContent = message;
    status.hidden = !message;
  }

  function shouldPoll() {
    return !document.hidden && supported() && (LIVE_STATES.has(current.state) || current.state === 'unavailable');
  }

  async function refresh(message = '', force = false) {
    if (!supported() || busy || (!force && !shouldPoll())) return current;
    if (statusPending) return statusPending;
    const sequence = ++request;
    statusPending = (async () => {
      try {
        const next = browserTakeoverStatus(await bridge.browserControl('status'));
        if (sequence !== request) return current;
        current = next;
        show(message);
      } catch {
        if (sequence !== request) return current;
        current = { state: 'unavailable' };
        show('Browser control is unavailable. Choose a control directory to reconnect.');
      }
      return current;
    })().finally(() => {
      if (sequence === request) statusPending = null;
    });
    return statusPending;
  }

  async function perform(action) {
    if (busy) return;
    busy = true;
    pendingAction = action;
    // A status read started before this click may arrive after its acknowledgement.
    ++request;
    statusPending = null;
    show();
    let feedback = '';
    let reconcile = false;
    try {
      const binding = action === 'select' ? undefined : { session: current.session, epoch: current.epoch };
      current = browserTakeoverStatus(await bridge.browserControl(action, binding));
    } catch {
      reconcile = true;
      current = { state: 'unavailable' };
      feedback = action === 'select' ? 'Choose the private directory of a running browser.'
        : 'The request was interrupted. Checking who has control.';
    } finally {
      pendingAction = '';
      busy = false;
      show(feedback);
    }
    if (reconcile) await refresh(action === 'select' ? feedback : '', true);
  }

  primary.addEventListener('click', () => {
    const action = LIVE_STATES.has(current.state)
      ? (current.state === 'paused' ? 'resume' : 'pause') : 'select';
    void perform(action);
  });
  choose.addEventListener('click', () => void perform('select'));
  const onVisible = () => {
    if (!document.hidden) void refresh('', true);
  };
  document.addEventListener('visibilitychange', onVisible);
  window.addEventListener('focus', onVisible);
  if (supported()) {
    timer = window.setInterval(() => void refresh(), pollInterval);
    void refresh('', true);
  }
  show();
  return {
    refresh,
    get status() { return current; },
    destroy() {
      if (timer !== null) window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
      window.removeEventListener('focus', onVisible);
    },
  };
}
