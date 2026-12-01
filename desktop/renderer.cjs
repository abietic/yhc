const path = require('node:path');

const rendererNames = Object.freeze(['workbench', 'sessions']);

function desktopRenderer(value) {
  if (value === undefined) return 'workbench';
  if (typeof value !== 'string' || !rendererNames.includes(value)) {
    throw new Error('invalid desktop renderer');
  }
  return value;
}

function rendererPath({ name, packaged, resourcesPath, desktopPath }) {
  const renderer = desktopRenderer(name);
  if (renderer === 'workbench') {
    return packaged
      ? path.join(resourcesPath, 'webui', 'index.html')
      : path.join(desktopPath, '..', 'internal', 'webui', 'assets', 'index.html');
  }
  return packaged
    ? path.join(resourcesPath, 'desktop-renderers', 'sessions', 'index.html')
    : path.join(desktopPath, 'renderers', 'sessions', 'index.html');
}

function createRendererWindowLoader({ currentWindow, pathFor, record, ready }) {
  if (typeof currentWindow !== 'function' || typeof pathFor !== 'function' ||
      typeof record !== 'function' || typeof ready !== 'function') {
    throw new TypeError('desktop renderer loader dependencies required');
  }
  return async (targetWindow, name) => {
    if (!targetWindow || currentWindow() !== targetWindow || targetWindow.isDestroyed()) {
      throw new Error('Desktop window is unavailable');
    }
    const target = pathFor(name);
    record(targetWindow, target);
    targetWindow.once('ready-to-show', () => {
      if (currentWindow() === targetWindow && !targetWindow.isDestroyed()) ready(targetWindow);
    });
    return targetWindow.loadFile(target);
  };
}

module.exports = {
  createRendererWindowLoader,
  desktopRenderer,
  rendererPath,
};
