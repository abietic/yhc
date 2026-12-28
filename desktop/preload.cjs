const { contextBridge, ipcRenderer } = require('electron');

// A session ID may be reused before its previous IPC traffic has drained.
// Keep subscription identity internal to the host/preload boundary.
const subscriptions = new Map();

async function startEvents(sessionID, after) {
  const subscription = crypto.randomUUID();
  subscriptions.set(sessionID, subscription);
  try {
    return await ipcRenderer.invoke('app:events-start', { sessionID, after, subscription });
  } catch (error) {
    if (subscriptions.get(sessionID) === subscription) subscriptions.delete(sessionID);
    throw error;
  }
}

function stopEvents(sessionID) {
  const subscription = subscriptions.get(sessionID);
  subscriptions.delete(sessionID);
  return ipcRenderer.invoke('app:events-stop', sessionID, subscription);
}

function subscribe(channel, listener) {
  if (typeof listener !== 'function') {
    throw new TypeError(`${channel} listener must be a function`);
  }
  const handler = (_event, payload) => {
    if (channel === 'app:event-stream') {
      const { subscription, ...frame } = payload;
      if (!subscription || subscriptions.get(frame.sessionID) !== subscription) return;
      payload = frame;
    }
    listener(Object.freeze({ ...payload }));
  };
  ipcRenderer.on(channel, handler);
  return () => ipcRenderer.removeListener(channel, handler);
}

contextBridge.exposeInMainWorld('yhcDesktop', Object.freeze({
  computerSupported: process.argv.includes('--yhc-computer'),
  browserUse: (action, sessionID, value) => ipcRenderer.invoke('app:browser-use', action, sessionID, value),
  chatComputer: (action, sessionID, value) => ipcRenderer.invoke('app:computer-use', action, sessionID, value),
  textEditSupported: process.argv.includes('--yhc-textedit'),
  setColorScheme: scheme => ipcRenderer.invoke('app:color-scheme', scheme),
  getInfo: () => ipcRenderer.invoke('app:get-info'),
  getProviderStatus: () => ipcRenderer.invoke('app:provider-status'),
  configureProvider: (input) => ipcRenderer.invoke('app:configure-provider', input),
  selectWorkspace: () => ipcRenderer.invoke('app:select-workspace'),
  selectPreviewChat: chat => ipcRenderer.invoke('app:select-preview-chat', chat),
  chatBrowser: (action, sessionID, value) => ipcRenderer.invoke('app:chat-browser', action, sessionID, value),
  browserControl: (action, binding) => ipcRenderer.invoke('app:browser-control', action, binding),
  setupChromeTab: (action, profile) => ipcRenderer.invoke('app:setup-chrome-tab', action, profile),
  speech: (action, input, requestID) => ipcRenderer.invoke('app:speech', action, input, requestID),
  cancelSpeech: (action, requestID) => ipcRenderer.invoke('app:speech-cancel', action, requestID),
  api: (operation, payload = {}) => ipcRenderer.invoke('app:api', operation, payload),
  apiResult: (operation, payload = {}) => ipcRenderer.invoke('app:api-result', operation, payload),
  startEvents,
  stopEvents,
  writeClipboard: text => ipcRenderer.invoke('app:write-clipboard', text),
  openWeb: () => ipcRenderer.invoke('app:open-web'),
  onEventStream: (listener) => subscribe('app:event-stream', listener),
  onBackendExit: (listener) => subscribe('app:backend-exit', listener),
}));
