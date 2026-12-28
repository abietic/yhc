const { app, BrowserWindow, clipboard, dialog, ipcMain, nativeTheme, safeStorage, shell, screen } = require('electron');
const { spawn, execFile } = require('node:child_process');
const { promisify } = require('node:util');

const fs = require('node:fs');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const {
  createRendererWindowLoader,
  rendererPath: selectedRendererPath,
} = require('./renderer.cjs');
const browserRuntime = app.isPackaged ? path.join(process.resourcesPath, 'chat-browser') : __dirname;
const textEditHelper = path.join(app.isPackaged ? process.resourcesPath : path.join(__dirname, 'resources'), 'bin', 'yhc-textedit');
const textEditAvailable = process.platform === 'darwin' && Number(require('node:os').release().split('.')[0]) >= 23 && fs.existsSync(textEditHelper);
const computerHelper = path.join(path.dirname(textEditHelper), 'yhc-computer');
const computerAvailable = process.platform === 'darwin' && Number(require('node:os').release().split('.')[0]) >= 23 && fs.existsSync(computerHelper);
const { browserControl, previewFrame, previewInput, releasePreviewInput } = require(path.join(browserRuntime, 'browser_control.cjs'));
const { createFloatingPreview } = require('./floating_preview.cjs');
const { validateProfile, launcherForNode, findChromeLauncher, chromeTabEntryText, createChromeTabConfig } = require('./chrome_tab_setup.cjs');
const { createSpeechRequests } = require('./speech.cjs');
const {
  parseBackendBootstrap,
  rejectBackendBootstrap,
} = require('./bootstrap.cjs');
const {
  activeTurnQuitPrompt,
  activeTurnSessions,
  backendStopFailurePrompt,
  createBackendStopCoordinator,
  createQuitRequestScheduler,
  createWindowRestoreCoordinator,
  quitInspectionFailurePrompt,
  startDesktopHost,
} = require('./lifecycle.cjs');
const {
  ambientProviderConfigured,
  createProviderRestartCoordinator,
  providerLaunchEnvironment,
  providerProfileStatus,
  providerSetupStorageAvailable,
  readProviderLaunchProfile,
  writeProviderProfile,
} = require('./provider_setup.cjs');
const { desktopOperation, requireSessionID } = require('./request.cjs');

const BOOTSTRAP_TIMEOUT_MS = 10_000;
const MAX_BOOTSTRAP_BYTES = 1 << 20;
const PROVIDER_PROFILE_NAME = 'provider-profile.v1.json';
const LOCAL_METADATA_TIMEOUT_MS = 15_000;
const SETTINGS_TIMEOUT_MESSAGE = 'Settings request timed out. Reload before saving.';

let backend = null;
let bootstrap = null;
let mainWindow = null;
let managedProviderStatus = Object.freeze({ configured: false });
let providerRestartCoordinator = null;
let windowRestoreCoordinator = null;
let quitAllowed = false;
let quitDecision = null;
const floatingPreview = createFloatingPreview({
  manualWindowPreview: app.commandLine.hasSwitch('manual-window-preview'),
  watchOnly: app.commandLine.hasSwitch('watch-only-previews'),
  BrowserWindow, ipcMain, screen: () => screen, getMainWindow: () => mainWindow,
  assets:path.join(browserRuntime, 'floating-preview'), browserControl, previewFrame, previewInput, releasePreviewInput,
});
const eventStreams = new Map();
const speechRequests = createSpeechRequests();
const observedSenders = new Set();
const stoppingBackends = new WeakSet();
const settingsTimeoutErrors = new WeakSet();
const windowRendererPaths = new WeakMap();
const backendStopCoordinator = createBackendStopCoordinator({
  markStopping: (child) => stoppingBackends.add(child),
  unmarkStopping: (child) => stoppingBackends.delete(child),
  stopEventStreams: () => stopAllEventStreams(),
});
const quitRequestScheduler = createQuitRequestScheduler({ requestQuit });

function executableName() {
  return process.platform === 'win32' ? 'yhc.exe' : 'yhc';
}

function resolveBackend() {
  const name = executableName();
  const candidates = [
    process.env.YHC_BIN,
    path.join(process.resourcesPath || '', 'bin', name),
    path.join(__dirname, 'resources', 'bin', name),
  ].filter(Boolean);
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) return candidate;
  }
  return name;
}

function notifyBackendExit(payload) {
  floatingPreview.select('');
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.webContents.send('app:backend-exit', payload);
  }
}

function stopAllEventStreams() {
  floatingPreview.select('');
  for (const entry of eventStreams.values()) entry.controller.abort();
  eventStreams.clear();
}

function providerProfileDependencies() {
  return {
    platform: process.platform,
    profilePath: path.join(app.getPath('userData'), PROVIDER_PROFILE_NAME),
    safeStorage,
  };
}

function publicProviderStatus(status, errorCode, ambientReady = false) {
  const configured = status?.configured === true;
  return Object.freeze({
    configured,
    launchReady: configured || ambientReady,
    secureStorageAvailable: providerSetupStorageAvailable(safeStorage, process.platform),
    ...(configured ? {
      provider: status.provider,
      model: status.model,
      ...(status.baseURL ? { baseURL: status.baseURL } : {}),
    } : {}),
    ...(errorCode ? { errorCode } : {}),
  });
}

async function backendLaunchEnvironment() {
  const deps = providerProfileDependencies();
  const status = await providerProfileStatus(deps);
  if (!status.configured) {
    managedProviderStatus = publicProviderStatus(
      status,
      status.errorCode,
      ambientProviderConfigured(process.env),
    );
    return { ...process.env };
  }
  try {
    const profile = await readProviderLaunchProfile(deps);
    managedProviderStatus = publicProviderStatus(status);
    return providerLaunchEnvironment(process.env, profile);
  } catch {
    managedProviderStatus = publicProviderStatus(
      { configured: false },
      'stored_profile_unavailable',
      ambientProviderConfigured(process.env),
    );
    return { ...process.env };
  }
}

async function startBackend() {
  const launchEnvironment = await backendLaunchEnvironment();
  const launcher = await findChromeLauncher();
  launchEnvironment.YHC_DESKTOP_BROWSER_NODE = launcher?.node || '';
  launchEnvironment.YHC_DESKTOP_BROWSER_NPX = launcher?.cli || '';
  launchEnvironment.YHC_DESKTOP_BROWSER_FLOATING = process.platform === 'darwin' ? '1' : '0';
  launchEnvironment.YHC_DESKTOP_BROWSER_DRIVER = path.join(browserRuntime, 'browser-use', 'worker.cjs');
  launchEnvironment.YHC_DESKTOP_CHROME_PREVIEW = process.platform === 'darwin' ? path.join(browserRuntime, 'browser-use', 'chrome-preview.cjs') : '';
  launchEnvironment.YHC_DESKTOP_TEXTEDIT_HELPER = textEditAvailable ? textEditHelper : '';
  launchEnvironment.YHC_DESKTOP_COMPUTER_HELPER = computerAvailable ? computerHelper : '';
  const chromium = [
    process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    ...(process.platform === 'darwin' ? ['/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'] :
      ['/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser']),
  ].find(candidate => candidate && path.isAbsolute(candidate) && fs.existsSync(candidate));
  launchEnvironment.YHC_DESKTOP_BROWSER_CHROMIUM = chromium || '';
  return new Promise((resolve, reject) => {
    const child = spawn(resolveBackend(), ['serve', 'app', '--web', '--exit-on-stdin-close'], {
      env: launchEnvironment,
      stdio: ['pipe', 'pipe', 'pipe'],
      windowsHide: true,
    });
    backend = child;
    let settled = false;
    let output = '';

    const settle = (error, value) => {
      if (settled) return;
      settled = true;
      clearTimeout(timeout);
      if (error) reject(error);
      else resolve(value);
    };
    const timeout = setTimeout(() => {
      rejectBackendBootstrap(
        child,
        stoppingBackends,
        settle,
        new Error('backend bootstrap timed out'),
      );
    }, BOOTSTRAP_TIMEOUT_MS);

    child.on('error', () => {
      if (!settled) {
        settle(new Error('backend process could not be started'));
        return;
      }
      if (backend === child && !stoppingBackends.has(child)) {
        notifyBackendExit({ code: null, signal: null, error: 'backend process failed' });
      }
    });
    child.once('exit', (code, signal) => {
      const owned = backend === child;
      if (owned) {
        backend = null;
        bootstrap = null;
        stopAllEventStreams();
      }
      if (!settled) {
        settle(new Error('backend exited before completing startup'));
      } else if (owned && !stoppingBackends.has(child)) {
        notifyBackendExit({ code, signal, error: 'backend stopped unexpectedly' });
      }
      stoppingBackends.delete(child);
    });
    child.stderr.resume();
    child.stdout.on('data', (chunk) => {
      if (settled) return;
      output += chunk.toString('utf8');
      if (output.length > MAX_BOOTSTRAP_BYTES) {
        rejectBackendBootstrap(
          child,
          stoppingBackends,
          settle,
          new Error('backend bootstrap exceeded the size limit'),
        );
        return;
      }
      const newline = output.indexOf('\n');
      if (newline < 0) return;
      try {
        const value = JSON.parse(output.slice(0, newline));
        bootstrap = parseBackendBootstrap(value, app.getVersion());
        settle(null, bootstrap);
      } catch (error) {
        rejectBackendBootstrap(child, stoppingBackends, settle, error);
      }
    });
  });
}

function stopBackend() {
  return backendStopCoordinator.stop(backend);
}

function getProviderRestartCoordinator() {
  if (providerRestartCoordinator) return providerRestartCoordinator;
  providerRestartCoordinator = createProviderRestartCoordinator({
    inspectSessions: () => operationRequest('listSessions'),
    persistProfile: async (submission) => {
      const status = await writeProviderProfile(providerProfileDependencies(), submission);
      managedProviderStatus = publicProviderStatus(status);
      return status;
    },
    stopEventStreams: () => stopAllEventStreams(),
    stopBackend: () => stopBackend(),
    startBackend,
  });
  return providerRestartCoordinator;
}

function showQuitMessageBox(options) {
  if (mainWindow && !mainWindow.isDestroyed()) {
    return dialog.showMessageBox(mainWindow, options);
  }
  return dialog.showMessageBox(options);
}

async function requestQuit() {
  if (quitAllowed || quitDecision) return;
  quitDecision = (async () => {
    if (!backend) {
      quitAllowed = true;
      app.quit();
      return;
    }
    if (!bootstrap) {
      try {
        await stopBackend();
      } catch {
        await showQuitMessageBox(backendStopFailurePrompt());
        return;
      }
      quitAllowed = true;
      app.quit();
      return;
    }
    let active = [];
    let inspectionFailed = false;
    try {
      active = activeTurnSessions(await operationRequest('listSessions'));
    } catch {
      inspectionFailed = true;
    }
    if (inspectionFailed) {
      const choice = await showQuitMessageBox(quitInspectionFailurePrompt());
      if (choice.response !== 1) return;
    }
    if (!inspectionFailed && active.length > 0) {
      const choice = await showQuitMessageBox(activeTurnQuitPrompt(active.length));
      if (choice.response !== 1) return;
    }
    try {
      await stopBackend();
    } catch {
      await showQuitMessageBox(backendStopFailurePrompt());
      return;
    }
    quitAllowed = true;
    app.quit();
  })().finally(() => {
    quitDecision = null;
  });
  await quitDecision;
}

function createWindow() {
  const targetWindow = new BrowserWindow({
    title: 'YHC',
    width: 1440,
    height: 920,
    minWidth: 700,
    minHeight: 560,
    show: false,
    backgroundColor: '#f9fafc',
    // The window is created before bootstrap selects a renderer. Both the
    // workbench and the sessions catalog reserve the same macOS title area.
    ...(process.platform === 'darwin'
      ? { titleBarStyle: 'hiddenInset', trafficLightPosition: { x: 16, y: 22 } }
      : {}),
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      additionalArguments: [...(textEditAvailable ? ['--yhc-textedit'] : []), ...(computerAvailable ? ['--yhc-computer'] : [])],
      contextIsolation: true,
      sandbox: true,
      nodeIntegration: false,
      webSecurity: true,
      devTools: !app.isPackaged,
    },
  });
  mainWindow = targetWindow;
  const contents = targetWindow.webContents;
  const trustedMicrophoneFrame = (sender, details) =>
    process.env.YHC_DESKTOP_RECORD_DRAFT === '1' &&
    sender === contents && mainWindow === targetWindow &&
    details.isMainFrame && windowRendererPaths.get(targetWindow) === rendererPath('workbench') &&
    contents.getURL() === pathToFileURL(rendererPath('workbench')).href;
  contents.session.setPermissionCheckHandler((sender, permission, _origin, details) =>
    permission === 'media' && details.mediaType === 'audio' &&
    trustedMicrophoneFrame(sender, details));
  contents.session.setPermissionRequestHandler((sender, permission, callback, details) => {
    callback(permission === 'media' && details.mediaTypes?.length === 1 &&
      details.mediaTypes[0] === 'audio' && trustedMicrophoneFrame(sender, details));
  });
  contents.on('render-process-gone', () => { if (mainWindow === targetWindow) floatingPreview.select(''); });
  contents.on('did-start-navigation', (_event, _url, isInPlace, isMainFrame) => {
    if (mainWindow === targetWindow && isMainFrame && !isInPlace) floatingPreview.select('');
  });
  targetWindow.once('closed', () => {
    if (mainWindow === targetWindow) {
      speechRequests.cancelAll();
      mainWindow = null;
      floatingPreview.select('');
    }
  });
  targetWindow.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  targetWindow.webContents.on('will-navigate', (event) => event.preventDefault());
  return targetWindow;
}

function rendererPath(name) {
  return selectedRendererPath({
    name,
    packaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    desktopPath: __dirname,
  });
}

const loadRenderer = createRendererWindowLoader({
  currentWindow: () => mainWindow,
  pathFor: rendererPath,
  record: (targetWindow, pathname) => windowRendererPaths.set(targetWindow, pathname),
  ready: (targetWindow) => targetWindow.show(),
});

function getWindowRestoreCoordinator() {
  if (windowRestoreCoordinator) return windowRestoreCoordinator;
  windowRestoreCoordinator = createWindowRestoreCoordinator({
    currentWindow: () => mainWindow,
    backendAvailable: () => Boolean(bootstrap),
    createWindow,
    loadRenderer: (targetWindow) => loadRenderer(targetWindow, bootstrap?.desktopRenderer),
  });
  return windowRestoreCoordinator;
}

function restoreMainWindow() {
  return getWindowRestoreCoordinator().restore();
}

function assertTrustedFrame(event, operation) {
  if (!mainWindow || mainWindow.isDestroyed() || event.sender !== mainWindow.webContents) {
    throw new Error('untrusted desktop IPC sender');
  }
  const mounted = windowRendererPaths.get(mainWindow);
  if (!mounted || event.senderFrame !== event.sender.mainFrame ||
      event.senderFrame?.url !== pathToFileURL(mounted).href) {
    throw new Error('Untrusted Desktop frame.');
  }
  if (mounted !== rendererPath('workbench') && operation !== 'listDurableSessions') {
    throw new Error('Operation unavailable in this Desktop renderer.');
  }
}

async function backendRequest(pathname, method = 'GET', body) {
  if (!bootstrap) throw new Error('backend is unavailable');
  const headers = { Authorization: `Bearer ${bootstrap.token}` };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  const requestPath = new URL(pathname, bootstrap.url).pathname;
  const isSettingsRequest = requestPath === '/v1/settings' || requestPath === '/v1/permission-settings';
  const controller = (isSettingsRequest || requestPath === '/v1/workbench/panels') ? new AbortController() : null;
  const timeout = controller ? setTimeout(() => controller.abort(), LOCAL_METADATA_TIMEOUT_MS) : null;
  try {
    const response = await fetch(`${bootstrap.url}${pathname}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      ...(controller ? { signal: controller.signal } : {}),
    });
    if (!response.ok) {
      const payload = await response.json().catch(() => ({}));
      const message = payload?.error?.message;
      const error = new Error(
        typeof message === 'string' && message
          ? message : `backend request failed (${response.status})`,
      );
      const code = payload?.error?.code;
      if (typeof code === 'string' && /^[a-z][a-z0-9_]{0,127}$/.test(code)) {
        error.code = code;
      }
      error.status = response.status;
      throw error;
    }
    return response.status === 204 ? null : await response.json();
  } catch (error) {
    if (isSettingsRequest && controller?.signal.aborted) {
      const timeoutError = new Error(SETTINGS_TIMEOUT_MESSAGE);
      settingsTimeoutErrors.add(timeoutError);
      throw timeoutError;
    }
    throw error;
  } finally {
    if (timeout !== null) clearTimeout(timeout);
  }
}

function operationRequest(operation, payload = {}) {
  const [pathname, method, body] = desktopOperation(operation, payload);
  return backendRequest(pathname, method, body);
}

function rendererOperation(operation, payload = {}) {
  if (operation === 'createWorkspace') {
    throw new Error('workspace creation is available only through the native picker');
  }
  return desktopOperation(operation, payload);
}

function backendErrorResult(error) {
  if (settingsTimeoutErrors.has(error)) {
    return { ok: false, error: { message: SETTINGS_TIMEOUT_MESSAGE, code: 'settings_timeout' } };
  }
  // Only HTTP errors have a public backend message. Do not copy network causes,
  // stack traces or unknown host error messages into the renderer.
  if (!Number.isInteger(error?.status) || error.status < 400 || error.status > 599) {
    return { ok: false, error: { message: 'desktop backend request failed' } };
  }
  return {
    ok: false,
    error: {
      message: error.message,
      ...(error.code ? { code: error.code } : {}),
      status: error.status,
    },
  };
}

function eventStreamKey(sender, sessionID) {
  return `${sender.id}:${sessionID}`;
}

function observeSender(sender) {
  if (observedSenders.has(sender.id)) return;
  observedSenders.add(sender.id);
  sender.once('destroyed', () => {
    observedSenders.delete(sender.id);
    const prefix = `${sender.id}:`;
    for (const [key, entry] of eventStreams) {
      if (!key.startsWith(prefix)) continue;
      entry.controller.abort();
      eventStreams.delete(key);
    }
  });
}

async function startEventStream(sender, payload) {
  const sessionID = requireSessionID(payload.sessionID);
  const subscription = payload.subscription;
  if (typeof subscription !== 'string' || subscription.length !== 36) {
    throw new TypeError('valid event subscription required');
  }
  const after = Number(payload.after || 0);
  if (!Number.isSafeInteger(after) || after < 0) {
    throw new TypeError('valid event cursor required');
  }
  if (!bootstrap) throw new Error('backend is unavailable');
  observeSender(sender);
  const key = eventStreamKey(sender, sessionID);
  eventStreams.get(key)?.controller.abort();
  const entry = { controller: new AbortController(), subscription };
  eventStreams.set(key, entry);
  let response;
  try {
    response = await fetch(
      `${bootstrap.url}/v1/sessions/${encodeURIComponent(sessionID)}/events?after=${after}`,
      {
        headers: { Authorization: `Bearer ${bootstrap.token}` },
        signal: entry.controller.signal,
      },
    );
  } catch (error) {
    if (eventStreams.get(key) === entry) eventStreams.delete(key);
    throw error;
  }
  if (response.status === 409) {
    const gap = await response.json().catch(() => ({}));
    if (eventStreams.get(key) === entry) eventStreams.delete(key);
    return { status: 'gap', gap };
  }
  if (!response.ok || !response.body) {
    if (eventStreams.get(key) === entry) eventStreams.delete(key);
    throw new Error(`event stream unavailable (${response.status})`);
  }
  void pumpEventStream(sender, sessionID, key, entry, response.body);
  return { status: 'open' };
}

async function pumpEventStream(sender, sessionID, key, entry, body) {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffered = '';
  let failure = null;
  try {
    while (!entry.controller.signal.aborted) {
      const { value, done } = await reader.read();
      // A buffered read can resolve after this window replaced the stream.
      if (eventStreams.get(key) !== entry) return;
      if (done) break;
      buffered += decoder.decode(value, { stream: true });
      buffered = emitSSEFrames(sender, sessionID, entry.subscription, buffered);
    }
    buffered += decoder.decode();
    emitSSEFrames(sender, sessionID, entry.subscription, buffered);
  } catch (error) {
    if (error.name !== 'AbortError' && !entry.controller.signal.aborted) {
      failure = error.message;
    }
  } finally {
    if (eventStreams.get(key) === entry) {
      eventStreams.delete(key);
      if (!sender.isDestroyed()) {
        sender.send('app:event-stream', {
          kind: failure ? 'error' : 'closed',
          sessionID,
          subscription: entry.subscription,
          error: failure,
        });
      }
    }
  }
}

function emitSSEFrames(sender, sessionID, subscription, input) {
  let buffered = input;
  for (;;) {
    const boundary = buffered.search(/\r?\n\r?\n/);
    if (boundary < 0) return buffered;
    const separator = buffered.slice(boundary).match(/^\r?\n\r?\n/)[0];
    const frame = buffered.slice(0, boundary);
    buffered = buffered.slice(boundary + separator.length);
    const data = frame
      .split(/\r?\n/)
      .filter((line) => line.startsWith('data:'))
      .map((line) => line.slice(5).trimStart())
      .join('\n');
    if (!data || sender.isDestroyed()) continue;
    try {
      sender.send('app:event-stream', {
        kind: 'event',
        sessionID,
        subscription,
        event: JSON.parse(data),
      });
    } catch (error) {
      sender.send('app:event-stream', {
        kind: 'error',
        sessionID,
        subscription,
        error: `invalid event payload: ${error.message}`,
      });
    }
  }
}

function stopEventStream(sender, sessionID, subscription) {
  const key = eventStreamKey(sender, requireSessionID(sessionID));
  const entry = eventStreams.get(key);
  if (!entry || entry.subscription !== subscription) return;
  eventStreams.delete(key);
  entry.controller.abort();
}

ipcMain.handle('app:get-info', (event) => {
  assertTrustedFrame(event);
  return bootstrap
    ? {
      protocolVersion: bootstrap.protocolVersion,
      pid: bootstrap.pid,
      surface: 'desktop',
      webAvailable: Boolean(bootstrap.webURL),
      build: bootstrap.build,
    }
    : null;
});
ipcMain.handle('app:provider-status', (event) => {
  assertTrustedFrame(event);
  return managedProviderStatus;
});
ipcMain.handle('app:configure-provider', (event, input) => {
  assertTrustedFrame(event);
  return getProviderRestartCoordinator().configure(input);
});
ipcMain.handle('app:select-workspace', async (event) => {
  assertTrustedFrame(event);
  const result = await dialog.showOpenDialog(mainWindow, {
    properties: ['openDirectory', 'createDirectory'],
  });
  if (result.canceled || !result.filePaths[0]) return null;
  const workspace = await operationRequest('createWorkspace', { cwd: result.filePaths[0] });
  if (
    !workspace ||
    typeof workspace.workspace_handle !== 'string' ||
    typeof workspace.workspace_label !== 'string'
  ) {
    throw new Error('backend returned an invalid workspace selection');
  }
  return Object.freeze({
    workspace_handle: workspace.workspace_handle,
    workspace_label: workspace.workspace_label,
  });
});
ipcMain.handle('app:setup-chrome-tab', async (event, action, profile) => {
  assertTrustedFrame(event);
  if (action !== 'create' && action !== 'copy') throw new Error('Invalid Chrome tab setup action.');
  validateProfile(profile);
  let launcher = await findChromeLauncher();
  assertTrustedFrame(event);
  if (!launcher) {
    const choice = await dialog.showOpenDialog(mainWindow, {
      title: 'Choose the Node.js executable from your Node and npm installation',
      properties: ['openFile', 'showHiddenFiles'],
    });
    assertTrustedFrame(event);
    if (choice.canceled || !choice.filePaths[0]) return { state: 'canceled' };
    launcher = await launcherForNode(choice.filePaths[0]);
    assertTrustedFrame(event);
    if (!launcher) return { state: 'node-missing' };
  }
  if (action === 'copy') {
    clipboard.writeText(chromeTabEntryText(profile, launcher));
    return { state: 'copied' };
  }
  const result = await dialog.showOpenDialog(mainWindow, {
    title: 'Create .mcp.json in a trusted project',
    buttonLabel: 'Create project configuration',
    properties: ['openDirectory'],
  });
  assertTrustedFrame(event);
  if (result.canceled || !result.filePaths[0]) return { state: 'canceled' };
  try {
    return { state: await createChromeTabConfig(result.filePaths[0], profile, launcher) };
  } catch {
    throw new Error('Could not create the project configuration. Copy the server entry instead.');
  }
});

ipcMain.handle('app:select-preview-chat', (event, chat) => {
  assertTrustedFrame(event);
  floatingPreview.select(chat === '' ? '' : requireSessionID(chat));
});
ipcMain.handle('app:chat-browser', (event, action, sessionID, value) => desktopCapability(event, 'chat-browser', action, sessionID, value));
ipcMain.handle('app:browser-use', (event, action, sessionID, value) => desktopCapability(event, 'capabilities/browser-use', action, sessionID, value));
ipcMain.handle('app:computer-use', (event, action, sessionID, value) => desktopCapability(event, 'capabilities/computer-use', action, sessionID, value));

async function desktopCapability(event, route, action, sessionID, value) {
  assertTrustedFrame(event);
  const endpoint = '/v1/sessions/' + encodeURIComponent(requireSessionID(sessionID)) + '/' + route;
  const owner = floatingPreview.ownerFor(sessionID);
  const attach = ['computer', 'textedit', 'preview', 'chrome'].includes(action);
  if (route !== 'chat-browser' && !owner) throw new Error('Select this conversation first.');
  if (attach && (route === 'capabilities/computer-use' ? !['computer','textedit'].includes(action) :
      route === 'capabilities/browser-use' ? !['preview','chrome'].includes(action) : action === 'computer')) {
    throw new Error('Unsupported target for this capability.');
  }
  let reply;
  let handoffIssue;
  if (action === 'preview') {
    if (!Number.isInteger(value) || value < 1 || value > 65535 || value === 80) throw new Error('Invalid project port.');
    reply = await backendRequest(endpoint, 'POST', {kind: 'preview', port: value});
  } else if (action === 'computer') {
    if (!computerAvailable || value !== undefined) throw new Error('Choose a window on macOS 14 or later.');
    const checkOwner = () => {
      assertTrustedFrame(event);
      if (!owner || owner !== floatingPreview.ownerFor(sessionID)) throw new Error('The selected conversation changed.');
    };
    const run = async (args, timeout) => (await promisify(execFile)(computerHelper, args, {timeout, maxBuffer:1024})).stdout.trim();
    const permission = await run(['--request-access'], 60_000);
    checkOwner();
    if (permission === 'accessibility-required' || permission === 'screen-recording-required') {
      return {kind:'computer', state:'unavailable', issue:permission};
    }
    if (permission !== 'ready') throw new Error('Window access is unavailable.');
    const target = await run(['--pick'], 120_000);
    checkOwner();
    if (target) {
      if (!/^[1-9][0-9]{0,9}:[1-9][0-9]{0,9}:[1-9][0-9]{0,18}$/.test(target)) throw new Error('Invalid window selection.');
      reply = await backendRequest(endpoint, 'POST', {kind:'computer', window:target});
    }
  } else if (action === 'textedit') {
    if (!textEditAvailable || !owner || value !== undefined) throw new Error('Select a conversation on macOS 14 or later.');
    const choice = await dialog.showOpenDialog(mainWindow, {
      title: 'Share an open TextEdit document',
      message: 'The agent can read and append to this plain text document. The floating preview shows its TextEdit window.',
      buttonLabel: 'Share document', properties: ['openFile'], filters: [{name:'Plain text', extensions:['txt']}],
    });
    assertTrustedFrame(event);
    if (!choice.canceled && choice.filePaths.length === 1) {
      const document = choice.filePaths[0];
      if (owner !== floatingPreview.ownerFor(sessionID)) throw new Error('The selected conversation changed.');
      if (!path.isAbsolute(document) || path.extname(document).toLowerCase() !== '.txt') throw new Error('Choose an open plain text document.');
      let permission;
      try { permission = (await promisify(execFile)(textEditHelper, ['--request-access'], {timeout:60_000, maxBuffer:1024})).stdout.trim(); }
      catch { throw new Error('Could not check TextEdit access. Reopen the preview and try again.'); }
      if (permission === 'accessibility-required' || permission === 'screen-recording-required') {
        return {kind:'textedit', state:'unavailable', issue:permission};
      }
      if (permission !== 'ready') throw new Error('TextEdit access is unavailable.');
      assertTrustedFrame(event);
      if (owner !== floatingPreview.ownerFor(sessionID)) throw new Error('The selected conversation changed.');
      reply = await backendRequest(endpoint, 'POST', {kind:'textedit', document});
    }
  } else if (action === 'chrome') {
    if (!owner) throw new Error('Select the conversation before connecting Chrome.');
    const roots = {darwin: ['Google', 'Chrome'], win32: ['Google', 'Chrome', 'User Data'], linux: ['google-chrome']};
    const base = process.platform === 'win32' ? process.env.LOCALAPPDATA : app.getPath('appData');
    const selection = await dialog.showOpenDialog(mainWindow, {
      title: 'Choose the Chrome profile with Playwright Extension installed',
      message: 'Choose a trusted profile. Allow grants the client browser-wide access, including other tabs, signed-in sessions and cookies. The extension may allow future connections without another prompt.' + (process.platform === 'darwin' ? ' A floating preview will show the selected tab.' : ''),
      defaultPath: path.join(base || app.getPath('home'), ...(roots[process.platform] || [])),
      buttonLabel: 'Use this profile', properties: ['openDirectory', 'showHiddenFiles'],
    });
    assertTrustedFrame(event);
    if (!selection.canceled && selection.filePaths[0]) {
      if (owner !== floatingPreview.ownerFor(sessionID)) throw new Error('The selected conversation changed.');
      const profile = selection.filePaths[0];
      validateProfile(profile);
      // Chrome may defer writing Preferences until a fresh profile closes.
      if (!fs.statSync(profile, {throwIfNoEntry:false})?.isDirectory() ||
          !fs.statSync(path.join(path.dirname(profile), 'Local State'), {throwIfNoEntry:false})?.isFile()) {
        throw new Error('Select the Chrome profile folder, such as Default or Profile 2.');
      }
      reply = await backendRequest(endpoint, 'POST', {kind:'chrome', profile});
    }
  } else if (action === 'disconnect') {
    if (typeof value !== 'string' || !value || value.length > 128) throw new Error('Refresh the browser session first.');
    if (owner && floatingPreview.bound(value)) floatingPreview.close();
    reply = await backendRequest(endpoint, 'DELETE', {id:value});
  } else if (action === 'pause' || action === 'resume') {
    if (!owner || owner !== floatingPreview.ownerFor(sessionID) || !value || typeof value !== 'object' ||
        typeof value.session !== 'string' || !value.session || value.session.length > 256 ||
        !Number.isSafeInteger(value.epoch) || value.epoch < 0) {
      throw new Error('Refresh the selected browser before changing control.');
    }
    // Read the binding before deciding which control plane owns it. Chrome
    // gates agent work in the backend; previews and TextEdit retain their
    // existing private socket control path below.
    const binding = await backendRequest(endpoint);
    assertTrustedFrame(event);
    if (owner !== floatingPreview.ownerFor(sessionID)) throw new Error('The selected conversation changed.');
    if (binding.kind === 'chrome' || binding.kind === 'computer') {
      const canHandoff = (binding.state === 'ready' || binding.state === 'pausing' || binding.state === 'paused') &&
        typeof binding.id === 'string' && binding.id.length > 0 && typeof binding.session === 'string' &&
        binding.session === value.session && Number.isSafeInteger(binding.epoch) && binding.epoch === value.epoch;
      if (!canHandoff) {
        const target = binding.kind === 'chrome' ? 'Chrome tab' : 'window';
        throw new Error(`Refresh the selected ${target} before changing control.`);
      }
      if (action === 'pause' && floatingPreview.bound(binding.id)) floatingPreview.close();
      try {
        reply = await backendRequest(endpoint, 'PATCH', {id:value.session, epoch:value.epoch, action});
      } catch (error) {
        if (action !== 'resume' || error.code !== 'chrome_target_changed') throw error;
        reply = await backendRequest(endpoint);
        if (reply.id !== value.session || reply.state !== 'paused' || reply.epoch !== value.epoch) throw error;
        handoffIssue = 'chrome-target-changed';
      }
    } else {
      reply = binding;
    }
  } else if (!['status','pause','resume','watch'].includes(action)) {
    throw new Error('Invalid chat browser request.');
  }
  reply ??= await backendRequest(endpoint);
  assertTrustedFrame(event);
  const {id, kind, state, floating} = reply;
  const selected = owner && owner === floatingPreview.ownerFor(sessionID);
  // Paused socket targets can still have a connected MCP server.
  const actions = current => (selected && (current === 'ready' || current === 'active') &&
    Array.isArray(reply.supportedActions)) ? {supportedActions:reply.supportedActions} : {};
  const gated = kind === 'chrome' || kind === 'computer';
  const previewReady = gated && state === 'ready' && floating === true;
  const canHandoff = gated && (state === 'ready' || state === 'pausing' || state === 'paused') &&
    typeof reply.session === 'string' && reply.session.length > 0 && Number.isSafeInteger(reply.epoch) && reply.epoch >= 0;
  if (action === 'watch' && (!selected || !floating || !id || value !== id || (state !== 'active' && !previewReady))) {
    throw new Error('Refresh the selected preview.');
  }
  const viewable = kind === 'preview' || kind === 'textedit';
  if (selected && attach && floating) owner.awaiting = id;
  const changeControl = action === 'pause' || action === 'resume';
  if (changeControl && (!selected || (gated ? !canHandoff : !viewable || state !== 'active'))) throw new Error('Refresh the current preview.');
  if (selected && gated && id && (state === 'pausing' || state === 'paused') && floatingPreview.bound(id)) floatingPreview.close();
  if (previewReady || (gated && floating && canHandoff)) {
    let status;
    try {
      status = await browserControl(reply.directory, 'status', undefined, kind);
      if (selected && previewReady) await floatingPreview.openPassive(owner, reply, status, action);
    } catch {
      if (action === 'watch') throw new Error('Window preview unavailable. Refresh and try again.');
    }
    assertTrustedFrame(event);
    if (!owner || owner !== floatingPreview.ownerFor(sessionID)) throw new Error('The selected conversation changed.');
    return {id, kind, state, floating, ...actions(state), ...(canHandoff ? {session:reply.session, epoch:reply.epoch} : {}), origin:status?.origin, page:status?.page,
      resumeOrigin:reply.resumeOrigin, resumePage:reply.resumePage, issue:handoffIssue};
  }
  if (selected && gated && id && state === 'unavailable' && floatingPreview.bound(id)) floatingPreview.close();
  if (viewable && state === 'active') {
    let status;
    try { status = await browserControl(reply.directory, changeControl ? action : 'status', value, kind); }
    catch (error) {
      if (changeControl || action === 'watch') throw error;
      return {id, kind, state:'unavailable'};
    }
    if (selected && floating && (action === 'watch' || owner.awaiting === id || floatingPreview.bound(id) || (changeControl && !floatingPreview.watching()))) {
      await floatingPreview.open(owner, reply, status, action === 'pause' || (action === 'watch' && status.state === 'paused'), action);
    }
    return {id, kind, floating, ...status, ...actions(status.state)};
  }
  return {id, kind, state, floating, ...actions(state), origin:reply.origin, page:reply.page, ...(canHandoff ? {session:reply.session, epoch:reply.epoch} : {})};
}

// Operator selection belongs to the Desktop host, independently of the active chat.
let browserControlDir = process.env.YHC_BROWSER_CONTROL_DIR || null;
let changingBrowserControl = false;

async function selectedBrowserStatus() {
  if (!browserControlDir) return { state: 'unconfigured' };
  try {
    return await browserControl(browserControlDir, 'status');
  } catch {
    return { state: 'unavailable' };
  }
}

ipcMain.handle('app:browser-control', async (event, action, binding) => {
  assertTrustedFrame(event);
  if (process.platform === 'win32') return { state: 'unsupported' };
  if (action === 'status') return selectedBrowserStatus();
  if (changingBrowserControl) throw new Error('A browser control request is already pending.');
  changingBrowserControl = true;
  try {
    if (action === 'select') {
      const result = await dialog.showOpenDialog(mainWindow, {
        title: 'Choose the running browser’s control directory',
        properties: ['openDirectory', 'showHiddenFiles'],
      });
      assertTrustedFrame(event);
      if (result.canceled || !result.filePaths[0]) return selectedBrowserStatus();
      const directory = result.filePaths[0];
      const status = await browserControl(directory, 'status').catch(() => {
        throw new Error('Choose the private control directory of a running YHC browser.');
      });
      assertTrustedFrame(event);
      browserControlDir = directory;
      return status;
    }
    if (!browserControlDir || (action !== 'pause' && action !== 'resume')) {
      throw new Error('Invalid browser control request.');
    }
    return await browserControl(browserControlDir, action, binding);
  } finally {
    changingBrowserControl = false;
  }
});

ipcMain.handle('app:speech', (event, action, input, requestID) => {
  assertTrustedFrame(event);
  return speechRequests.request(bootstrap, action, input, requestID);
});
ipcMain.handle('app:speech-cancel', (event, action, requestID) => {
  assertTrustedFrame(event);
  speechRequests.cancel(action, requestID);
});

ipcMain.handle('app:api', (event, operation, payload) => {
  assertTrustedFrame(event, operation);
  return backendRequest(...rendererOperation(operation, payload));
});
ipcMain.handle('app:api-result', async (event, operation, payload) => {
  assertTrustedFrame(event, operation);
  let request;
  try {
    request = rendererOperation(operation, payload);
  } catch (error) {
    // This catch covers only our synchronous, bounded operation validators.
    return { ok: false, error: { message: error.message } };
  }
  try {
    return { ok: true, value: await backendRequest(...request) };
  } catch (error) {
    return backendErrorResult(error);
  }
});
ipcMain.handle('app:events-start', (event, payload) => {
  assertTrustedFrame(event);
  return startEventStream(event.sender, payload);
});
ipcMain.handle('app:events-stop', (event, sessionID, subscription) => {
  assertTrustedFrame(event);
  stopEventStream(event.sender, sessionID, subscription);
});
ipcMain.handle('app:color-scheme', (event, scheme) => {
  assertTrustedFrame(event);
  if (scheme !== 'light' && scheme !== 'dark') throw new Error('Invalid color scheme');
  nativeTheme.themeSource = scheme;
});
ipcMain.handle('app:write-clipboard', (event, text) => {
  assertTrustedFrame(event);
  if (typeof text !== 'string' || text.length > 262144) throw new Error('Invalid clipboard text');
  clipboard.writeText(text);
});

ipcMain.handle('app:open-web', async (event) => {
  assertTrustedFrame(event);
  if (!bootstrap?.webURL) return false;
  const pairing = await backendRequest('/v1/auth/browser-pairing', 'POST');
  const target = new URL(pairing?.web_url || '');
  if (
    target.origin !== bootstrap.url ||
    target.pathname !== '/' ||
    !target.hash.startsWith('#pair=')
  ) {
    throw new Error('backend returned an invalid Web launch URL');
  }
  await shell.openExternal(target.toString());
  return true;
});

const hasSingleInstanceLock = app.requestSingleInstanceLock();
if (!hasSingleInstanceLock) {
  app.quit();
} else {
  app.on('second-instance', () => {
    void restoreMainWindow().catch(() => {});
  });
  nativeTheme.themeSource = 'light';
  app.whenReady().then(() => startDesktopHost({
    prepareWindow: createWindow,
    startBackend,
    backendAvailable: () => Boolean(bootstrap),
    loadRenderer: (targetWindow) => loadRenderer(targetWindow, bootstrap?.desktopRenderer),
    stopBackend,
  })).catch(async () => {
      if (backend) {
        await showQuitMessageBox(backendStopFailurePrompt());
        return;
      }
      await dialog.showMessageBox({
        type: 'error',
        message: 'Unable to start YHC',
        detail: 'The local backend could not be started. Restart the App and try again.',
      });
      quitAllowed = true;
      app.quit();
  });
  app.on('activate', () => {
    void restoreMainWindow().catch(() => {});
  });
  app.on('window-all-closed', () => {
    if (process.platform !== 'darwin') app.quit();
  });
  app.on('before-quit', (event) => {
    if (quitAllowed) return;
    event.preventDefault();
    quitRequestScheduler.request();
  });
}
