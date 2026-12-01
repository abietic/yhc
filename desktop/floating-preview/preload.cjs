'use strict';

const { contextBridge, ipcRenderer } = require('electron');

const MAX_TEXT = 4096;
const KEYS = new Set([
  'Enter', 'Tab', 'Shift+Tab', 'Backspace', 'Delete',
  'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight',
  'Home', 'End', 'Escape',
]);

function binding(value) {
  if (!value || typeof value !== 'object' ||
      typeof value.session !== 'string' || !/^[a-zA-Z0-9-]{1,64}$/.test(value.session) ||
      !Number.isSafeInteger(value.epoch) || value.epoch < 0) {
    throw new Error('Preview ownership changed.');
  }
  return { session: value.session, epoch: value.epoch };
}

function finite(value) {
  return typeof value === 'number' && Number.isFinite(value);
}

function input(value) {
  if (!value || typeof value !== 'object' || !Number.isSafeInteger(value.document) || value.document < 0) {
    throw new Error('Preview frame is stale.');
  }
  const document = value.document;
  if (value.kind === 'click' && finite(value.x) && finite(value.y)) {
    return { kind: 'click', x: value.x, y: value.y, document };
  }
  if (value.kind === 'wheel' && finite(value.x) && finite(value.y) && finite(value.deltaY) &&
      Math.abs(value.deltaY) <= 4096) {
    return { kind: 'wheel', x: value.x, y: value.y, deltaY: value.deltaY, document };
  }
  if (value.kind === 'text' && typeof value.text === 'string' &&
      value.text.length > 0 && value.text.length <= MAX_TEXT) {
    return { kind: 'text', text: value.text, document };
  }
  if (value.kind === 'key' && typeof value.key === 'string' && KEYS.has(value.key)) {
    return { kind: 'key', key: value.key, document };
  }
  throw new Error('Invalid preview input.');
}

contextBridge.exposeInMainWorld('yhcPreview', Object.freeze({
  frame: () => ipcRenderer.invoke('preview:frame'),
  control: (action, current) => {
    if (action !== 'pause' && action !== 'resume') throw new Error('Invalid preview control.');
    return ipcRenderer.invoke('preview:control', action, binding(current));
  },
  input: (current, event) => ipcRenderer.invoke('preview:input', binding(current), input(event)),
  hide: () => ipcRenderer.invoke('preview:hide'),
}));
