import { activeSession, backendAvailable } from './state.mjs';
import { canReadTaskExplorer } from './task_explorer.mjs';

export function canReadReview(session, backendReady) {
  return Boolean(backendReady && session?.live && !['offline', 'restoring', 'saved'].includes(session.status));
}

// Task reads coalesce while a review may be superseded by a newer option.
// The reducer matches each reply to the original session and request.
export function createInspectorRequests({ getState, dispatch, request, closeDetail, ignoreWhitespace }) {
  let nextID = 0;

  async function read(id, panel, operation, options = {}) {
    const requestID = ++nextID;
    dispatch({ type: `SESSION_${panel}_LOADING`, id, requestID, ...options });
    try {
      const response = await request(operation, { sessionID: id, ...options });
      dispatch({ type: `SESSION_${panel}_SUCCESS`, id, requestID, response });
    } catch (error) {
      dispatch({ type: `SESSION_${panel}_FAILED`, id, requestID, error: error.message });
    }
  }

  return function loadInspector(panel) {
    const state = getState();
    const current = activeSession(state);
    const ready = backendAvailable(state);
    if (panel === 'tasks') {
      if (!canReadTaskExplorer(current, ready) || current.tasks.status === 'loading') return;
      closeDetail();
      return read(current.id, 'TASKS', 'getTaskExplorer');
    }
    if (panel === 'changes' && canReadReview(current, ready)) {
      return read(current.id, 'REVIEW', 'reviewDiff', { ignoreWhitespace: ignoreWhitespace() });
    }
  };
}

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
  catalogStatus,
  onSelect = () => {},
} = {}) {
  if (!document || !tablist || !inspector || typeof onSelect !== 'function') {
    throw new TypeError('workbench panel registry dependencies required');
  }
  const panels = new Map();
  const contributed = new Set();
  const native = new Set();
  let nativeOrder = [];
  let selected = '';
  let disposed = false;

  const orderedPanels = () => nativeOrder.map(id => panels.get(nativePrefix + id)).filter(Boolean)
    .concat(Array.from(contributed, key => panels.get(key)).filter(Boolean));

  const visible = (panel) => Boolean(panel) &&
    (panel.kind !== 'native' || nativeOrder.includes(panel.id));

  const clearSelection = (removedFocus) => {
    const current = panels.get(selected);
    const focusRemoved = removedFocus ?? Boolean(current &&
      (current.button === document.activeElement || current.view.contains(document.activeElement)));
    const changed = selected !== '';
    selected = '';
    for (const candidate of panels.values()) {
      candidate.button.classList.remove('active');
      candidate.button.setAttribute('aria-selected', 'false');
      candidate.button.tabIndex = -1;
      candidate.view.hidden = true;
    }
    if (changed) onSelect(null, { focusRemoved });
    return changed;
  };

  const select = (key, focus = false) => {
    const panel = panels.get(key);
    const selectedPanel = visible(panel) ? panel : orderedPanels()[0];
    if (disposed || !selectedPanel) {
      if (!disposed) clearSelection();
      return;
    }
    selected = selectedPanel.key;
    for (const candidate of panels.values()) {
      const active = candidate.key === selected;
      candidate.button.classList.toggle('active', active);
      candidate.button.setAttribute('aria-selected', String(active));
      candidate.button.tabIndex = active ? 0 : -1;
      candidate.view.hidden = !active;
    }
    if (focus) selectedPanel.button.focus();
    onSelect(selectedPanel);
  };

  const bind = (panel) => {
    panel.button.onclick = () => select(panel.key);
    panel.button.onkeydown = (event) => {
      if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
      const ordered = orderedPanels();
      if (ordered.length === 0) return;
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
    native.add(id);
    nativeOrder.push(id);
    if (!selected) selected = key;
  };

  const replaceNative = (ids, deferSelection = false) => {
    if (disposed || !Array.isArray(ids) || new Set(ids).size !== ids.length ||
        !ids.every(id => native.has(id))) return false;
    if (ids.length === nativeOrder.length && ids.every((id, index) => id === nativeOrder[index])) return false;
    const previous = panels.get(selected);
    const focused = document.activeElement;
    const restoreFocus = previous && (previous.button === focused || previous.view.contains(focused));
    nativeOrder = [...ids];
    for (const id of native) {
      const panel = panels.get(nativePrefix + id);
      const enabled = nativeOrder.includes(id);
      panel.button.hidden = !enabled;
      if (!enabled) panel.view.hidden = true;
      if (!enabled) tablist.append(panel.button);
    }
    let anchor = Array.from(contributed, key => panels.get(key)?.button).find(Boolean) ||
      Array.from(native, id => panels.get(nativePrefix + id)).find(panel => !nativeOrder.includes(panel.id))?.button || null;
    for (const id of [...nativeOrder].reverse()) {
      const button = panels.get(nativePrefix + id).button;
      tablist.insertBefore(button, anchor);
      anchor = button;
    }
    if (!deferSelection && !visible(previous)) {
      const fallback = orderedPanels()[0];
      if (fallback) select(fallback.key, restoreFocus);
      else clearSelection(Boolean(restoreFocus));
    }
    return true;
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

  const replaceContributed = (descriptors, deferSelection = false) => {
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
    if (!deferSelection && previous?.kind === 'contributed' && !panels.has(previous.key)) {
      const fallback = orderedPanels()[0];
      if (fallback) select(fallback.key, restoreFocus);
      else clearSelection(Boolean(restoreFocus));
    } else if (!deferSelection && restoreFocus && previous.button !== document.activeElement &&
               !previous.view.contains(document.activeElement)) {
      previous.button.focus();
    }
    return true;
  };

  // An empty catalog is still a successful load. A failed request must not
  // replace any tabs or erase a stale indication supplied by the server.
  let hasCatalog = false;
  const setUnavailable = (unavailable) => {
    if (disposed || !catalogStatus) return;
    let notice = '';
    if (unavailable && hasCatalog) notice = '面板刷新失败，正在显示上次结果。';
    else if (unavailable) notice = '暂时无法加载面板，正在重试。';
    if (catalogStatus.textContent !== notice) catalogStatus.textContent = notice;
  };

  // replaceCatalog validates both halves first, then reconciles selection once.
  // This prevents a native reorder from selecting a panel a simultaneous plugin
  // update removes (or from stealing focus from a retained panel).
  const replaceCatalog = ({ nativePanels, panels: descriptors, stale } = {}) => {
    if (disposed || !validSnapshot(descriptors)) return false;
    const hasNativeUpdate = nativePanels !== undefined;
    if (hasNativeUpdate && (!Array.isArray(nativePanels) ||
        new Set(nativePanels).size !== nativePanels.length ||
        !nativePanels.every(id => native.has(id)))) return false;
    hasCatalog = true;
    setUnavailable(stale === true);
    const previous = panels.get(selected);
    const focused = document.activeElement;
    const restoreFocus = previous && (previous.button === focused ||
      previous.view.contains(document.activeElement));
    const nativeChanged = hasNativeUpdate && replaceNative(nativePanels, true);
    const contributedChanged = replaceContributed(descriptors, true);
    if (!nativeChanged && !contributedChanged) return false;
    const retained = panels.get(selected);
    if (!visible(retained)) {
      const fallback = orderedPanels()[0];
      if (fallback) select(fallback.key, restoreFocus);
      else clearSelection(Boolean(restoreFocus));
    } else if (restoreFocus && retained.button !== focused && !retained.view.contains(focused)) {
      retained.button.focus();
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

  return { registerNative, replaceNative, replaceContributed, replaceCatalog, setUnavailable, render, select, dispose,
    hasNative: id => nativeOrder.includes(id),
    focus() {
      const panel = visible(panels.get(selected)) ? panels.get(selected) : orderedPanels()[0];
      if (!panel) return false;
      panel.button.focus();
      return true;
    },
    selected: () => selected };
}

// createWorkbenchPanelRefresh keeps the optional catalog outside the turn and
// session event paths. It owns at most one request and one future timer.
export function createWorkbenchPanelRefresh({
  request,
  apply,
  unavailable = () => {},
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
        apply(response);
        if (response.live_updates !== true) stop();
      }
    } catch (error) {
      if (current !== generation || !eligible()) return;
      const unsupported = error?.status === 404;
      unavailable(!unsupported);
      if (unsupported) stop();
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
