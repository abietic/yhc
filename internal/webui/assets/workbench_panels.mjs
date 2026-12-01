const nativePrefix = 'native:';
const contributedPrefix = 'contributed:';
const allowedFields = new Map([
  ['session_id', 'Session'],
  ['workspace', 'Workspace'],
  ['status', 'Status'],
  ['model', 'Model'],
]);

function panelKey(owner, id) {
  return contributedPrefix + JSON.stringify([owner, id]);
}

function panelDOMIdentity(owner, id) {
  return encodeURIComponent(JSON.stringify([owner, id]));
}

function valueFor(field, session) {
  const values = {
    session_id: session.id,
    workspace: session.workspace_label,
    status: session.status,
    model: session.execution?.model,
  };
  const value = values[field];
  return typeof value === 'string' && value.trim() ? value : 'Unavailable';
}

function validPanel(panel) {
  return panel && typeof panel === 'object' &&
    typeof panel.owner === 'string' && panel.owner.length > 0 &&
    typeof panel.id === 'string' && panel.id.length > 0 &&
    typeof panel.title === 'string' && panel.title.length > 0 &&
    Array.isArray(panel.fields) && panel.fields.length > 0 &&
    panel.fields.every(field => allowedFields.has(field)) &&
    new Set(panel.fields).size === panel.fields.length;
}

function samePanel(left, right) {
  return left.owner === right.owner && left.id === right.id &&
    left.title === right.title && left.fields.length === right.fields.length &&
    left.fields.every((field, index) => field === right.fields[index]);
}

function validSnapshot(descriptors) {
  if (!Array.isArray(descriptors) || !descriptors.every(validPanel)) return false;
  const identities = new Set();
  return descriptors.every((panel) => {
    const identity = panelKey(panel.owner, panel.id);
    if (identities.has(identity)) return false;
    identities.add(identity);
    return true;
  });
}

export function createWorkbenchPanelRegistry({
  document,
  tablist,
  inspector,
  onSelect = () => {},
} = {}) {
  if (!document || !tablist || !inspector || typeof onSelect !== 'function') {
    throw new TypeError('workbench panel registry dependencies required');
  }
  const panels = new Map();
  const contributed = new Set();
  let selected = '';
  let disposed = false;

  const select = (key, focus = false) => {
    const panel = panels.get(key) || panels.get(nativePrefix + 'activity');
    if (!panel || disposed) return;
    selected = panel.key;
    for (const candidate of panels.values()) {
      const active = candidate.key === selected;
      candidate.button.classList.toggle('active', active);
      candidate.button.setAttribute('aria-selected', String(active));
      candidate.button.tabIndex = active ? 0 : -1;
      candidate.view.hidden = !active;
    }
    if (focus) panel.button.focus();
    onSelect(panel);
  };

  const bind = (panel) => {
    panel.button.onclick = () => select(panel.key);
    panel.button.onkeydown = (event) => {
      if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
      const ordered = [...panels.values()].filter(item => item.kind === 'native')
        .concat(Array.from(contributed, key => panels.get(key)));
      const index = ordered.findIndex(candidate => candidate.key === panel.key);
      let next = index;
      if (event.key === 'ArrowLeft') next = (index + ordered.length - 1) % ordered.length;
      if (event.key === 'ArrowRight') next = (index + 1) % ordered.length;
      if (event.key === 'Home') next = 0;
      if (event.key === 'End') next = ordered.length - 1;
      event.preventDefault();
      select(ordered[next].key, true);
    };
    panels.set(panel.key, panel);
  };

  const registerNative = ({ id, button, view }) => {
    const key = nativePrefix + id;
    if (disposed || !id || !button || !view || panels.has(key)) {
      throw new Error('invalid native workbench panel');
    }
    bind({ key, id, kind: 'native', button, view });
    if (!selected) selected = key;
  };

  const removePanel = (key) => {
    const panel = panels.get(key);
    panel.button.onclick = null;
    panel.button.onkeydown = null;
    panel.button.remove();
    panel.view.remove();
    panels.delete(key);
    contributed.delete(key);
  };

  const replaceContributed = (descriptors) => {
    if (disposed || !validSnapshot(descriptors)) return false;
    const existing = Array.from(contributed, key => panels.get(key));
    if (descriptors.length === existing.length &&
        descriptors.every((descriptor, index) => samePanel(descriptor, existing[index]))) return false;
    const previous = panels.get(selected);
    const restoreFocus = previous?.kind === 'contributed' &&
      (previous.button === document.activeElement || previous.view.contains(document.activeElement));
    const nextKeys = new Set(descriptors.map(panel => panelKey(panel.owner, panel.id)));
    for (const key of contributed) {
      if (!nextKeys.has(key)) removePanel(key);
    }
    for (const descriptor of descriptors) {
      const key = panelKey(descriptor.owner, descriptor.id);
      let panel = panels.get(key);
      if (!panel) {
        const button = document.createElement('button');
        const view = document.createElement('section');
        const identity = panelDOMIdentity(descriptor.owner, descriptor.id);
        button.type = 'button';
        button.className = 'inspector-tab';
        button.id = 'contributed-panel-tab-' + identity;
        button.setAttribute('role', 'tab');
        button.setAttribute('aria-controls', 'contributed-panel-view-' + identity);
        button.setAttribute('aria-selected', 'false');
        button.tabIndex = -1;
        button.dataset.owner = descriptor.owner;
        button.dataset.panelId = descriptor.id;
        view.id = 'contributed-panel-view-' + identity;
        view.className = 'contributed-panel';
        view.setAttribute('role', 'tabpanel');
        view.setAttribute('aria-labelledby', button.id);
        view.hidden = true;
        panel = { key, id: descriptor.id, owner: descriptor.owner, kind: 'contributed', button, view };
        bind(panel);
        inspector.insertBefore(view, inspector.querySelector('#activity-view'));
      }
      if (panel.title !== descriptor.title) {
        panel.title = descriptor.title;
        panel.button.textContent = descriptor.title;
      }
      if (!panel.fields || panel.fields.length !== descriptor.fields.length ||
          descriptor.fields.some((field, i) => field !== panel.fields[i])) {
        panel.fields = [...descriptor.fields];
        panel.values = undefined;
      }
    }
    contributed.clear();
    let nextButton = null;
    for (const key of Array.from(nextKeys).reverse()) {
      const { button } = panels.get(key);
      if (button.parentNode !== tablist || button.nextElementSibling !== nextButton) {
        tablist.insertBefore(button, nextButton);
      }
      nextButton = button;
    }
    for (const key of nextKeys) contributed.add(key);
    if (previous?.kind === 'contributed' && !panels.has(previous.key)) {
      select(nativePrefix + 'activity', restoreFocus);
    } else if (restoreFocus && previous.button !== document.activeElement &&
               !previous.view.contains(document.activeElement)) {
      previous.button.focus();
    }
    return true;
  };

  const render = (session) => {
    const panel = panels.get(selected);
    if (panel?.kind !== 'contributed') return;
    const values = session ? panel.fields.map(field => valueFor(field, session)) : [];
    if (panel.values?.length === values.length &&
        values.every((value, index) => value === panel.values[index])) return;
    panel.values = values;
    if (!session) {
      const empty = document.createElement('p');
      empty.className = 'contributed-panel-empty';
      empty.textContent = 'Select a session to view this panel.';
      panel.view.replaceChildren(empty);
      return;
    }
    const facts = document.createElement('dl');
    facts.className = 'contributed-panel-facts';
    panel.fields.forEach((field, index) => {
      const term = document.createElement('dt');
      const definition = document.createElement('dd');
      term.textContent = allowedFields.get(field);
      definition.textContent = values[index];
      facts.append(term, definition);
    });
    panel.view.replaceChildren(facts);
  };

  const dispose = () => {
    if (disposed) return;
    for (const key of contributed) removePanel(key);
    for (const panel of panels.values()) {
      panel.button.onclick = null;
      panel.button.onkeydown = null;
    }
    disposed = true;
  };

  return { registerNative, replaceContributed, render, select, dispose, selected: () => selected };
}

// createWorkbenchPanelRefresh keeps the optional catalog outside the turn and
// session event paths. It owns at most one request and one future timer.
export function createWorkbenchPanelRefresh({
  request,
  apply,
  document,
  window,
  active = () => true,
  setTimer = setTimeout,
  clearTimer = clearTimeout,
  intervalMS = 5_000,
} = {}) {
  if (typeof request !== 'function' || typeof apply !== 'function' || !document || !window) {
    throw new TypeError('workbench panel refresh dependencies required');
  }
  let running = false;
  let disposed = false;
  let suspended = false;
  let timer = null;
  let generation = 0;

  const clear = () => {
    if (timer !== null) clearTimer(timer);
    timer = null;
  };
  const eligible = () => !disposed && !suspended && !document.hidden && active();
  const invalidate = () => { generation++; clear(); };
  const stop = () => {
    disposed = true;
    invalidate();
    document.removeEventListener('visibilitychange', onVisibility);
    window.removeEventListener('pageshow', onPageShow);
  };
  const refresh = async () => {
    if (running || !eligible()) return;
    clear();
    running = true;
    const current = generation;
    try {
      const response = await request();
      if (current === generation && eligible() && Array.isArray(response?.panels)) {
        apply(response.panels);
        if (response.live_updates !== true) stop();
      }
    } catch (error) {
      if (current === generation && error?.status === 404) stop();
    } finally {
      running = false;
      if (eligible()) {
        if (current !== generation) void refresh();
        else timer = setTimer(() => { timer = null; void refresh(); }, intervalMS);
      }
    }
  };
  const onVisibility = () => { if (document.hidden) invalidate(); else void refresh(); };
  const onPageShow = () => { suspended = false; void refresh(); };
  document.addEventListener('visibilitychange', onVisibility);
  window.addEventListener('pageshow', onPageShow);
  return {
    start: refresh,
    stop,
    suspend() { suspended = true; invalidate(); },
  };
}
