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
      const ordered = [...panels.values()];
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

  const clearContributed = () => {
    for (const key of contributed) {
      const panel = panels.get(key);
      if (panel) {
        panel.button.onclick = null;
        panel.button.onkeydown = null;
      }
      panel?.button.remove();
      panel?.view.remove();
      panels.delete(key);
    }
    contributed.clear();
  };

  const replaceContributed = (descriptors) => {
    if (disposed) return;
    const safe = Array.isArray(descriptors) ? descriptors.filter(validPanel) : [];
    const previous = panels.get(selected);
    const restoreFocus = previous?.kind === 'contributed' &&
      (previous.button === document.activeElement || previous.view.contains(document.activeElement));
    clearContributed();
    for (const descriptor of safe) {
      const key = panelKey(descriptor.owner, descriptor.id);
      if (panels.has(key)) continue;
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
      button.textContent = descriptor.title;
      button.dataset.owner = descriptor.owner;
      button.dataset.panelId = descriptor.id;
      view.id = 'contributed-panel-view-' + identity;
      view.className = 'contributed-panel';
      view.setAttribute('role', 'tabpanel');
      view.setAttribute('aria-labelledby', button.id);
      view.hidden = true;
      tablist.append(button);
      inspector.insertBefore(view, inspector.querySelector('#activity-view'));
      const panel = { key, id: descriptor.id, owner: descriptor.owner, fields: [...descriptor.fields],
        kind: 'contributed', button, view };
      bind(panel);
      contributed.add(key);
    }
    if (previous?.kind === 'contributed') select(selected, restoreFocus);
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
    clearContributed();
    for (const panel of panels.values()) {
      panel.button.onclick = null;
      panel.button.onkeydown = null;
    }
    disposed = true;
  };

  return { registerNative, replaceContributed, render, select, dispose, selected: () => selected };
}
