'use strict';

(() => {
  const MAX_QUEUE = 16;
  const POLL_MS = 250;
  const keys = new Set([
    'Enter', 'Tab', 'Shift+Tab', 'Backspace', 'Delete',
    'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight',
    'Home', 'End', 'Escape',
  ]);
  const api = window.yhcPreview;
  const monitor = document.getElementById('monitor');
  const frame = document.getElementById('frame');
  const screen = document.getElementById('screen');
  const marker = document.getElementById('marker');
  const empty = document.getElementById('empty');
  const target = document.getElementById('target');
  const status = document.getElementById('status');
  const action = document.getElementById('action');
  const control = document.getElementById('control');
  const hide = document.getElementById('hide');
  const composition = document.getElementById('composition');
  let current = null;
  let frameGeneration = 0;
  let inFlight = false;
  let controlBusy = false;
  let inputTail = Promise.resolve();
  let queued = 0;
  let inputGeneration = 0;
  let acceptingInput = true;
  let composing = false;
  let suppressText = '';
  let stopped = false;
  let inputNotice = '';

  function revokeInput() {
    inputGeneration++;
    inputTail = Promise.resolve();
    queued = 0;
    acceptingInput = false;
    composing = false;
    inputNotice = '';
    suppressText = '';
    composition.value = '';
    composition.blur();
  }
  function clear() {
    frameGeneration++;
    revokeInput();
    current = null;
    frame.removeAttribute('src'); frame.classList.remove('ready');
    marker.classList.remove('visible'); empty.hidden = false;
    target.textContent = 'Waiting for preview';
    action.textContent = '';
    control.disabled = true;
  }
  function label(value) {
    if (value.kind === 'computer') return 'Shared window';
    if (value.kind === 'textedit') return 'TextEdit';
    if (value.kind === 'chrome') {
      const target = chromeTarget(value);
      return target ? 'Signed-in Chrome · ' + target : 'Signed-in Chrome';
    }
    try {
      const url = new URL(value.origin);
      return url.host + (value.page && value.page !== '/' ? value.page : '');
    } catch (_) { return 'Local preview'; }
  }
  function chromeTarget(value) {
    if (value.origin === undefined && value.page === undefined) return '';
    if (typeof value.origin !== 'string' || typeof value.page !== 'string' || !/^\/[^?#]*$/.test(value.page) || value.page.startsWith('//')) return '';
    try {
      const origin = new URL(value.origin);
      if (!['http:', 'https:'].includes(origin.protocol) || !origin.hostname || origin.username || origin.password ||
          origin.pathname !== '/' || origin.search || origin.hash) return '';
      return origin.origin + value.page;
    } catch (_) { return ''; }
  }
  function valid(value) {
    return value && (value.state === 'active' || value.state === 'paused') &&
      typeof value.session === 'string' && Number.isSafeInteger(value.epoch) &&
      Number.isSafeInteger(value.document) && value.document >= 0 &&
      Number.isInteger(value.width) && value.width > 0 && value.width <= 4096 &&
      Number.isInteger(value.height) && value.height > 0 && value.height <= 4096 &&
      typeof value.jpeg === 'string' && value.jpeg.length > 0 && value.jpeg.length <= 1400000 &&
      (value.kind === 'textedit' || value.kind === 'computer' || (value.kind === 'chrome' && (value.origin === undefined && value.page === undefined || Boolean(chromeTarget(value)))) ||
        (typeof value.origin === 'string' && (typeof value.page === 'string' || value.page === null)));
  }
  function showMarker(value) {
    marker.classList.remove('visible');
    if (!value.marker || !Number.isFinite(value.marker.x) || !Number.isFinite(value.marker.y)) return;
    const box = screen.getBoundingClientRect();
    const scale = Math.min(box.width / value.width, box.height / value.height);
    marker.style.left = (box.width - value.width * scale) / 2 + value.marker.x * scale + 'px';
    marker.style.top = (box.height - value.height * scale) / 2 + value.marker.y * scale + 'px';
    void marker.offsetWidth;
    marker.classList.add('visible');
  }
  async function render(value, generation) {
    const source = 'data:image/jpeg;base64,' + value.jpeg;
    const decoded = new Image();
    decoded.src = source;
    try { await decoded.decode(); } catch (_) { return false; }
    if (stopped || generation !== frameGeneration) return false;
    if (current && (current.session !== value.session || current.epoch !== value.epoch || current.document !== value.document)) revokeInput();
    current = value;
    const native = value.kind === 'textedit';
    const watching = value.kind === 'chrome' || value.kind === 'computer';
    acceptingInput = value.state === 'paused' && !native && !watching;
    monitor.className = value.state;
    target.textContent = label(value);
    if (watching) {
      status.textContent = value.kind === 'computer' ? 'Watching shared window' : 'Watching selected Chrome tab';
      control.hidden = true;
      composition.hidden = true;
    } else if (native) {
      status.textContent = value.state === 'paused' ? 'Paused · edit in TextEdit' : 'Agent has control';
      control.textContent = value.state === 'paused' ? 'Resume agent' : 'Pause agent';
      control.hidden = false;
      composition.hidden = false;
    } else {
      status.textContent = value.state === 'paused' ? (inputNotice || 'You have control') : 'Agent has control';
      control.textContent = value.state === 'paused' ? 'Return control' : 'Take over';
      control.hidden = false;
      composition.hidden = false;
    }
    control.disabled = controlBusy || watching;
    empty.hidden = true;
    frame.src = source;
    frame.classList.add('ready');
    const note = native ? value.lastAction : watching ? null : value.marker?.kind;
    action.textContent = note ? 'Last action · ' + note : '';
    showMarker(value);
    return true;
  }
  async function poll() {
    if (stopped || document.hidden || inFlight || controlBusy) return;
    inFlight = true;
    const generation = frameGeneration;
    try {
      const next = await api.frame();
      if (!stopped && generation === frameGeneration && valid(next)) {
        if (!await render(next, generation) && generation === frameGeneration) {
          monitor.className = 'unavailable'; status.textContent = 'Preview unavailable'; clear();
        }
      } else if (!stopped && generation === frameGeneration) {
        monitor.className = 'unavailable'; status.textContent = 'Preview unavailable'; clear();
      }
    } catch (_) {
      if (!stopped && generation === frameGeneration) {
        monitor.className = 'unavailable'; status.textContent = 'Preview unavailable'; clear();
      }
    } finally { inFlight = false; }
  }
  function screenMapping() {
    const rect = screen.getBoundingClientRect();
    if (!rect.width || !rect.height) return null;
    const scale = Math.min(rect.width / current.width, rect.height / current.height);
    const width = current.width * scale;
    const height = current.height * scale;
    const left = rect.left + (rect.width - width) / 2;
    const top = rect.top + (rect.height - height) / 2;
    return {left, top, scale};
  }
  function point(event) {
    const mapping = current && screenMapping();
    if (!mapping) return;
    const {left, top, scale} = mapping;
    const x = (event.clientX - left) / scale;
    const y = (event.clientY - top) / scale;
    return x >= 0 && x < current.width && y >= 0 && y < current.height ? { x, y } : null;
  }
  function enqueue(event) {
    if (!current || current.state !== 'paused' || !acceptingInput || controlBusy) return;
    if (queued >= MAX_QUEUE) {
      inputNotice = 'Input queue full · check draft';
      status.textContent = inputNotice;
      return;
    }
    const owner = { session: current.session, epoch: current.epoch };
    const documentID = current.document;
    const generation = inputGeneration;
    queued++;
    inputTail = inputTail.then(async () => {
      if (!current || current.state !== 'paused' || current.session !== owner.session ||
          current.epoch !== owner.epoch || current.document !== documentID || stopped ||
          generation !== inputGeneration) return;
      try {
        const caret = await api.input(owner, { ...event, document: documentID });
        if (generation !== inputGeneration || queued !== 1 || !acceptingInput || composing ||
            !Number.isFinite(caret?.x) || !Number.isFinite(caret.y) ||
            caret.x < 0 || caret.x >= current.width || caret.y < 0 || caret.y >= current.height) return;
        const mapping = screenMapping();
        if (mapping) {
          composition.style.left = mapping.left + caret.x * mapping.scale + 'px';
          composition.style.top = mapping.top + caret.y * mapping.scale + 'px';
        }
      } catch (_) {
        if (generation === inputGeneration) {
          monitor.className = 'unavailable';
          status.textContent = 'Input interrupted';
          clear();
        }
      }
    }).finally(() => {
      if (generation === inputGeneration) queued = Math.max(0, queued - 1);
    });
  }
  async function toggle() {
    if (!current || current.kind === 'chrome' || current.kind === 'computer' || controlBusy) return;
    const previous = current;
    controlBusy = true; control.disabled = true;
    frameGeneration++;
    try {
      if (previous.state === 'paused') {
        acceptingInput = false;
        const returnGeneration = inputGeneration;
        await inputTail;
        if (!current || current.session !== previous.session || current.epoch !== previous.epoch ||
            current.document !== previous.document || inputGeneration !== returnGeneration) {
          monitor.className = 'unavailable';
          status.textContent = 'Preview changed';
          clear();
          return;
        }
      } else {
        revokeInput();
      }
      await api.control(previous.state === 'paused' ? 'resume' : 'pause',
        { session: previous.session, epoch: previous.epoch });
      clear();
    } catch (_) {
      monitor.className = 'unavailable';
      status.textContent = previous.state === 'paused' ? 'Return control interrupted' : 'Takeover interrupted';
      clear();
    } finally { controlBusy = false; void poll(); }
  }
  screen.addEventListener('click', event => {
    if (!acceptingInput || current?.state !== 'paused') return;
    const at = point(event);
    if (at) {
      // A click anchors the IME immediately, even without a measurable caret.
      composition.style.left = event.clientX + 'px';
      composition.style.top = event.clientY + 'px';
      composition.focus({ preventScroll: true });
      enqueue({ kind: 'click', ...at });
    }
  });
  screen.addEventListener('wheel', event => {
    if (!acceptingInput || current?.state !== 'paused') return;
    const at = point(event); if (!at) return;
    event.preventDefault();
    enqueue({ kind: 'wheel', ...at, deltaY: Math.max(-4096, Math.min(4096, event.deltaY)) });
  }, { passive: false });
  composition.addEventListener('keydown', event => {
    if (current?.state !== 'paused' || !acceptingInput || composing || event.isComposing || event.keyCode === 229 || event.metaKey || event.ctrlKey || event.altKey) return;
    const key = event.key === 'Tab' && event.shiftKey ? 'Shift+Tab' : event.key;
    if (!keys.has(key)) return;
    event.preventDefault();
    enqueue({ kind: 'key', key });
  });
  composition.addEventListener('compositionstart', () => {
    composing = acceptingInput && current?.state === 'paused';
    suppressText = '';
  });
  composition.addEventListener('compositionend', event => {
    // revokeInput cancels the old composition. Its end (and matching
    // beforeinput) can arrive after a different target has taken focus.
    const startedHere = composing;
    composing = false;
    composition.value = '';
    if (current?.state !== 'paused' || !acceptingInput || !event.data) return;
    suppressText = event.data;
    setTimeout(() => { suppressText = ''; }, 0);
    if (startedHere) enqueue({ kind: 'text', text: event.data });
  });
  composition.addEventListener('beforeinput', event => {
    if (composing || event.isComposing) return;
    event.preventDefault();
    if (current?.state !== 'paused' || !acceptingInput || event.inputType !== 'insertText' || !event.data) return;
    composition.value = '';
    if (suppressText === event.data) { suppressText = ''; return; }
    suppressText = '';
    enqueue({ kind: 'text', text: event.data });
  });
  control.addEventListener('click', () => void toggle());
  hide.addEventListener('click', async () => {
    if (controlBusy || stopped) return;
    controlBusy = true;
    acceptingInput = false;
    frameGeneration++;
    control.disabled = hide.disabled = true;
    await inputTail;
    stopped = true;
    clear();
    await api.hide();
  });
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) clear();
    else void poll();
  });
  setInterval(() => void poll(), POLL_MS);
  void poll();
})();
