'use strict';

// Packaged Desktop lifecycle acceptance for the isolated local-preview path.
// The caller supplies a new private root and a packaged application executable.
// It never discovers, attaches to, or terminates an existing user browser.

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const fsp = require('node:fs/promises');
const http = require('node:http');
const path = require('node:path');

const deadlineMillis = 25_000;

function delay(milliseconds) {
  return new Promise(resolve => setTimeout(resolve, milliseconds));
}

function assertActive(signal) {
  if (signal?.aborted) throw signal.reason || new Error('acceptance aborted');
}

async function until(check, label, signal, timeout = deadlineMillis) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    assertActive(signal);
    const value = await check();
    if (value) return value;
    await delay(100);
  }
  throw new Error(`timed out waiting for ${label}`);
}

function processTable() {
  const text = execFileSync('ps', ['-axo', 'pid=,ppid=,command='], { encoding: 'utf8', maxBuffer: 20 * 1024 * 1024 });
  return text.split('\n').flatMap(line => {
    const match = /^\s*(\d+)\s+(\d+)\s+(.*)$/.exec(line);
    return match ? [{ pid: Number(match[1]), parent: Number(match[2]), command: match[3] }] : [];
  });
}

function processIdentity(pid) {
  try {
    return execFileSync('ps', ['-p', String(pid), '-o', 'lstart='], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
  } catch {
    return undefined;
  }
}

function isSameProcess(record) {
  return Boolean(record?.identity) && processIdentity(record.pid) === record.identity;
}

function descendants(table, root) {
  const children = new Map();
  for (const row of table) {
    const peers = children.get(row.parent) || [];
    peers.push(row);
    children.set(row.parent, peers);
  }
  const result = [];
  const pending = [root];
  while (pending.length) {
    const parent = pending.pop();
    for (const child of children.get(parent) || []) {
      result.push(child);
      pending.push(child.pid);
    }
  }
  return result;
}

function commandArgument(command, name) {
  const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const match = name.endsWith('=')
    ? new RegExp(`${escaped}([^\\s]+)`).exec(command)
    : new RegExp(`${escaped}\\s+([^\\s]+)`).exec(command);
  return match?.[1];
}

function privateDirectory(value, label) {
  assert.equal(typeof value, 'string', `${label} is missing`);
  assert.ok(path.isAbsolute(value), `${label} is not absolute`);
  const stat = fs.lstatSync(value);
  assert.ok(stat.isDirectory(), `${label} is not a directory`);
  assert.equal(stat.uid, process.getuid(), `${label} has another owner`);
  assert.equal(stat.mode & 0o077, 0, `${label} is not private`);
  return path.resolve(value);
}

function recordProcesses(rows) {
  const records = new Map();
  for (const row of rows) {
    const identity = processIdentity(row.pid);
    assert.ok(identity, `could not identify owned pid ${row.pid}`);
    records.set(row.pid, { pid: row.pid, identity, command: row.command });
  }
  return records;
}

function stopRecorded(records) {
  for (const record of records.values()) {
    if (!isSameProcess(record)) continue;
    try { process.kill(record.pid, 'SIGTERM'); } catch {}
  }
}

async function closeServer(server) {
  if (!server) return;
  server.closeAllConnections();
  await new Promise(resolve => server.close(resolve));
}

const { call, message, openCapability, outputFor, sendResponse, tool, toolName } = require('./packaged-handoff.cjs');
const manualMarker = '浮窗输入已归还';

function observedPage(input, callID) {
  let result = JSON.parse(outputFor(input, callID));
  for (let depth = 0; depth < 3; depth++) {
    if (Array.isArray(result.elements) && Array.isArray(result.status)) return result;
    const blocks = Array.isArray(result) ? result : result.content;
    const text = blocks?.find(block => ['input_text', 'text'].includes(block.type))?.text;
    assert.equal(typeof text, 'string', 'missing browser observation in tool output');
    result = JSON.parse(text);
  }
  throw new Error('invalid fixture observation');
}

function fixtureTurn(request, state) {
  state.requests++;
  const observe = tool(request.tools || [], 'observe');
  const click = tool(request.tools || [], 'click');
  state.toolsAvailable = Boolean(observe && click);
  if (!observe || !click || state.phase !== 'returned' || state.turnStep > 2) return message('Local browser fixture.');
  if (state.turnStep === 0) {
    state.allowedTools = [toolName(observe), toolName(click)];
    state.turnStep++;
    return call(toolName(observe), 'inspect-approved-page');
  }
  if (state.turnStep === 1) {
    const snapshot = observedPage(request.input, 'inspect-approved-page');
    assert.ok(snapshot.status.includes(manualMarker), 'agent did not read the manual input after handback');
    const button = snapshot.elements.find(element => element.text === 'Confirm handback');
    assert.ok(button);
    state.turnStep++;
    return call(toolName(click), 'confirm-handback', JSON.stringify({
      session: snapshot.session, version: snapshot.version, ref: button.ref,
    }));
  }
  assert.ok(outputFor(request.input, 'confirm-handback'));
  state.turnStep++;
  return message('Local browser handback confirmed.');
}

function fixtureServer(state) {
  const sequence = { value: 0 };
  return http.createServer(async (request, response) => {
    try {
      if (request.method === 'POST') {
        let body = '';
        for await (const part of request) body += part;
        if (request.url === '/v1/responses') return sendResponse(response, fixtureTurn(JSON.parse(body), state), sequence);
        if (request.url === '/typed' && state.phase === 'paused') state.manual = body;
        else if (request.url === '/click' && state.phase === 'returned') state.clicks++;
        else return response.writeHead(409).end();
        return response.writeHead(204).end();
      }
      response.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
      response.end(`<!doctype html><title>YHC browser fixture</title>
        <button onclick="fetch('/click',{method:'POST'})">Confirm handback</button><output></output>
        <input aria-label="Manual input" style="position:fixed;left:20%;top:20%;width:60%;height:60%"
         oninput="document.querySelector('output').textContent=this.value;fetch('/typed',{method:'POST',body:this.value})">`);
    } catch (error) {
      state.error = error.message;
      response.writeHead(500).end();
    }
  });
}

async function exercisePreview(app, main, sessionID, state, signal) {
  const viewer = await until(() => app.windows().find(page => page.url().includes('/floating-preview/')), 'packaged floating window', signal);
  await viewer.locator('#frame.ready').waitFor();
  const size = await viewer.locator('#frame').evaluate(img => [img.naturalWidth, img.naturalHeight]);
  assert.ok(size.every(n => n > 0), 'CDP JPEG did not decode');
  await viewer.locator('#monitor.active').waitFor();
  await viewer.locator('#control').click();
  await viewer.locator('#monitor.paused').waitFor();
  state.phase = 'paused';
  await viewer.locator('#screen').click();
  await viewer.keyboard.insertText(manualMarker);
  await until(() => state.manual === manualMarker, 'Chinese input reached the owned origin', signal);
  await viewer.locator('#control').click();
  await viewer.locator('#monitor.active').waitFor();
  state.phase = 'returned';
  await main.evaluate(id => window.yhcDesktop.api('startTurn', {
    sessionID: id, clientTurnID: crypto.randomUUID(), prompt: 'Read the approved local page and confirm handback.',
  }), sessionID);
  await until(async () => {
    if (state.error) throw new Error(state.error);
    if (state.allowedTools) {
      await main.evaluate(names => {
        const button = [...document.querySelectorAll('button')].find(node =>
          node.textContent.trim() === 'Allow once' && node.getClientRects().length && !node.disabled);
        if (!button) return;
        const name = document.querySelector('#interaction-title')?.textContent.trim();
        if (!names.includes(name)) throw new Error('unexpected fixture tool permission: ' + name);
        button.click();
      }, state.allowedTools);
    }
    if (state.turnStep !== 3 || state.clicks !== 1) return false;
    const list = await main.evaluate(() => window.yhcDesktop.api('listSessions'));
    return list.sessions.some(s => s.id === sessionID && s.status === 'idle' && !s.active_turn_id);
  }, 'packaged agent observed manual text and clicked once', signal).catch(error => {
    throw new Error(error.message + ' (provider requests=' + state.requests + ', tools=' + state.toolsAvailable +
      ', step=' + state.turnStep + ', clicks=' + state.clicks + ')');
  });
  return { frame: size, manualInputReadBack: true, agentClicks: state.clicks, returned: true };
}

async function listen(server) {
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const address = server.address();
  assert.ok(address && typeof address === 'object' && address.port > 0, 'fixture did not bind a loopback port');
  return address.port;
}

async function closeElectron(app) {
  if (!app) return;
  const timer = setTimeout(() => {
    try { app.process().kill('SIGKILL'); } catch {}
  }, 5_000);
  timer.unref?.();
  try {
    await app.close();
  } catch {}
  clearTimeout(timer);
}

async function startPreview(app, project, port, signal) {
  const main = await app.firstWindow();
  main.setDefaultTimeout(20_000);
  await app.evaluate(({ dialog }, directory) => {
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [directory] });
  }, project);
  await main.locator('#new-session').click();
  if (!await main.locator('#browser-capability').evaluate(panel => panel.open)) {
    await openCapability(main, main.locator('#browser-capability'));
  }
  await main.locator('#chat-browser').waitFor();
  const sessionID = await main.evaluate(async () => (await window.yhcDesktop.api('listSessions')).sessions[0].id);
  await main.locator('#chat-browser-port').fill(String(port));
  await main.locator('#chat-browser-preview').click();
  return until(async () => {
    const binding = await main.evaluate(id => window.yhcDesktop.chatBrowser('status', id), sessionID);
    if (binding?.state === 'unavailable') throw new Error('packaged preview MCP failed its handshake');
    return binding?.state === 'active' ? { main, sessionID, binding } : undefined;
  }, 'isolated preview connection', signal);
}

function profileInsideControl(profile, controlDir) {
  const relative = path.relative(controlDir, profile);
  return relative !== '' && !relative.startsWith(`..${path.sep}`) && relative !== '..' && !path.isAbsolute(relative);
}

function isPrivateControlDirectory(directory) {
  return /^\/tmp\/yhc-b-[a-zA-Z0-9]+$/.test(directory);
}

function observation(appRecord, backendPid, chromiumPath) {
  const table = processTable();
  const backend = table.find(row => row.pid === backendPid && row.command.includes('serve app --web'));
  assert.ok(backend, 'packaged Desktop backend is missing');
  assert.equal(backend.parent, appRecord.pid, 'backend is not a direct packaged Desktop child');
  const driver = table.find(row => row.parent === backend.pid && row.command.includes(' serve browser-preview '));
  assert.ok(driver, 'isolated preview driver is missing');
  const controlDir = privateDirectory(commandArgument(driver.command, '--control-dir'), 'browser control directory');
  assert.ok(isPrivateControlDirectory(controlDir), 'browser control directory is outside /tmp/yhc-b-*');
  const driverDescendants = descendants(table, driver.pid);
  const worker = driverDescendants.find(row => row.parent === driver.pid && row.command.includes('browser-use/worker.cjs'));
  assert.ok(worker, 'packaged browser worker is missing');
  const guardian = driverDescendants.find(row => row.parent === worker.pid && row.command.includes('chromium-owner.cjs'));
  assert.ok(guardian, 'isolated Chromium guardian is missing');
  const guardianDescendants = descendants(table, guardian.pid);
  const browser = guardianDescendants.find(row => row.command.includes('--user-data-dir=') && row.command.includes(chromiumPath));
  assert.ok(browser, 'isolated Chromium was not observed');
  assert.ok(browser.command.includes('--remote-debugging-pipe'));
  assert.ok(!browser.command.includes('--remote-debugging-port'));
  const profile = privateDirectory(commandArgument(browser.command, '--user-data-dir='), 'isolated Chromium profile');
  assert.ok(profileInsideControl(profile, controlDir), 'isolated Chromium profile is outside its control directory');
  const ownedRows = [driver, ...driverDescendants];
  return {
    backend: { ...backend, identity: processIdentity(backend.pid) },
    driver: { ...driver, identity: processIdentity(driver.pid) },
    worker: { ...worker, identity: processIdentity(worker.pid) },
    browser: { ...browser, identity: processIdentity(browser.pid) },
    controlDir,
    controlIdentity: fs.lstatSync(controlDir, {bigint:true}),
    profile,
    owned: recordProcesses(ownedRows),
  };
}

function environmentFor(acceptanceRoot, chromiumPath, port) {
  const home = path.join(acceptanceRoot, 'home');
  const temporary = path.join(acceptanceRoot, 'tmp');
  return {
    PATH: process.env.PATH || '',
    LANG: process.env.LANG || 'C',
    LC_CTYPE: process.env.LC_CTYPE || 'C',
    HOME: home,
    USERPROFILE: home,
    TMPDIR: temporary,
    BROWSER_USE_CHROMIUM_EXECUTABLE: chromiumPath,
    PROV: 'openai',
    PROV_MODEL: 'fixture',
    PROV_API_KEY: 'fixture',
    PROV_BASE_URL: `http://127.0.0.1:${port}/v1`,
    npm_config_offline: 'true',
  };
}

async function waitForOwnedExit(observed, signal) {
  await until(() => [...observed.owned.values()].every(record => !isSameProcess(record)), 'owned processes to exit', signal);
}

async function removeOwnedDirectories(observed) {
  if (![...observed.owned.values()].every(record => !isSameProcess(record))) return;
  if (!isPrivateControlDirectory(observed.controlDir) || !profileInsideControl(observed.profile, observed.controlDir)) return;
  const current = fs.lstatSync(observed.controlDir, {bigint:true, throwIfNoEntry:false});
  if (!current) return;
  const before = observed.controlIdentity;
  assert.ok(current.isDirectory() && current.dev === before.dev && current.ino === before.ino,
    'refusing to clean a replaced control directory');
  await fsp.rm(observed.controlDir, { recursive: true, force: true, maxRetries: 3, retryDelay: 100 });
}

function backendRecordFor(appRecord, backendPid) {
  const backend = processTable().find(row => row.pid === backendPid && row.command.includes('serve app --web'));
  assert.ok(backend, 'packaged Desktop backend is missing');
  assert.equal(backend.parent, appRecord.pid, 'backend is not a direct packaged Desktop child');
  const identity = processIdentity(backend.pid);
  assert.ok(identity, 'could not identify packaged Desktop backend');
  return { ...backend, identity };
}

async function disconnect(main, sessionID, binding) {
  await main.evaluate(([id, browserID]) => window.yhcDesktop.chatBrowser('disconnect', id, browserID), [sessionID, binding.id]);
  const state = await main.evaluate(id => window.yhcDesktop.chatBrowser('status', id), sessionID);
  assert.equal(state.state, 'none', 'disconnect did not revoke the preview binding');
}

// Runs one mode and returns only aggregate evidence. The caller owns creation
// and removal of root, so a failed assertion can preserve its local receipts.
async function runCleanup({ executable, chromiumPath, root, mode, signal }) {
  assert.ok(['disconnect', 'drop', 'worker-drop', 'browser-drop', 'crash', 'backend-drop'].includes(mode), 'unknown cleanup mode');
  assert.ok(path.isAbsolute(executable) && fs.existsSync(executable), 'executable must be an existing absolute path');
  assert.ok(path.isAbsolute(chromiumPath) && fs.existsSync(chromiumPath), 'chromiumPath must be an existing absolute path');
  const acceptanceRoot = privateDirectory(root, 'acceptance root');
  const project = path.join(acceptanceRoot, 'project');
  const data = path.join(acceptanceRoot, 'desktop-data');
  await fsp.mkdir(project, { mode: 0o700 });
  await fsp.mkdir(data, { mode: 0o700 });

  const { _electron } = require('playwright-core');
  const state = { phase: 'active', clicks: 0, manual: '', turnStep: 0, requests: 0 };
  const server = fixtureServer(state);
  let app;
  let observed;
  let appRecord;
  let backendRecord;
  try {
    const port = await listen(server);
    const environment = environmentFor(acceptanceRoot, chromiumPath, port);
    await fsp.mkdir(environment.HOME, { mode: 0o700 });
    await fsp.mkdir(environment.TMPDIR, { mode: 0o700 });
    app = await _electron.launch({
      executablePath: executable,
      args: [`--user-data-dir=${data}`, '--use-mock-keychain'],
      env: environment,
      timeout: 30_000,
    });
    appRecord = { pid: app.process().pid, identity: processIdentity(app.process().pid) };
    assert.ok(appRecord.identity, 'packaged Desktop process is missing');
    const startupWindow = await app.firstWindow();
    await startupWindow.locator('html[data-yhc-bootstrap="ready"]').waitFor({ state: 'attached' });
    const startupInfo = await startupWindow.evaluate(() => window.yhcDesktop.getInfo());
    backendRecord = backendRecordFor(appRecord, startupInfo.pid);
    const { main, sessionID, binding } = await startPreview(app, project, port, signal);
    const info = await main.evaluate(() => window.yhcDesktop.getInfo());
    observed = observation(appRecord, info.pid, chromiumPath);
    assert.equal(observed.backend.pid, backendRecord.pid, 'Desktop backend changed while opening the preview');
    assert.equal(observed.backend.identity, backendRecord.identity, 'Desktop backend identity changed while opening the preview');
    assert.ok(fs.existsSync(observed.controlDir), 'control directory did not exist before shutdown');
    assert.ok(fs.existsSync(observed.profile), 'profile did not exist before shutdown');

    let workbench;
    if (mode === 'disconnect') {
      workbench = await exercisePreview(app, main, sessionID, state, signal);
      await disconnect(main, sessionID, binding);
    } else if (mode === 'backend-drop') {
      // Kill only this verified fixture's backend. Check the independent
      // preview tree and directory before the test's fallback cleanup.
      assert.ok(isSameProcess(backendRecord), 'backend identity changed before drop');
      process.kill(backendRecord.pid, 'SIGKILL');
      await until(() => !isSameProcess(backendRecord), 'backend exit after drop', signal);
    } else if (['drop', 'worker-drop', 'browser-drop'].includes(mode)) {
      const victim = { drop: observed.driver, 'worker-drop': observed.worker, 'browser-drop': observed.browser }[mode];
      assert.ok(isSameProcess(victim), 'owned preview process disappeared before drop');
      process.kill(victim.pid, 'SIGKILL');
      await until(async () => {
        try {
          const state = await main.evaluate(id => window.yhcDesktop.chatBrowser('status', id), sessionID);
          return state?.state === 'unavailable' && isSameProcess(observed.backend);
        } catch {
          return false;
        }
      }, 'driver-loss unavailable state while backend remains', signal);
    } else {
      app.process().kill('SIGKILL');
      await until(() => !isSameProcess(observed.backend), 'backend exit after Desktop crash', signal);
    }

    await until(() => {
      const ownedExited = [...observed.owned.values()].every(record => !isSameProcess(record));
      const cleaned = !fs.existsSync(observed.controlDir) && !fs.existsSync(observed.profile);
      return ownedExited && cleaned;
    }, `${mode} cleanup`, signal);

    if (mode !== 'crash' && mode !== 'backend-drop') {
      assert.ok(isSameProcess(observed.backend), `${mode} terminated the Desktop backend`);
      await closeElectron(app);
      await until(() => !isSameProcess(observed.backend), 'backend shutdown after Desktop close', signal);
      app = undefined;
    }

    return {
      mode,
      workbench,
      backendExited: !isSameProcess(observed.backend),
      driverExited: !isSameProcess(observed.driver),
      isolatedChromeExited: [...observed.owned.values()].every(record => !isSameProcess(record)),
      ownedProcesses: observed.owned.size,
      profileRemoved: !fs.existsSync(observed.profile),
      controlRemoved: !fs.existsSync(observed.controlDir),
    };
  } finally {
    await closeServer(server);
    if (app && isSameProcess(appRecord)) await closeElectron(app);
    if (backendRecord && isSameProcess(backendRecord)) {
      await until(() => !isSameProcess(backendRecord), 'backend shutdown during cleanup', undefined, 5_000).catch(() => {});
    }
    if (observed) stopRecorded(observed.owned);
    if (backendRecord && isSameProcess(backendRecord)) stopRecorded(new Map([[backendRecord.pid, backendRecord]]));
    await delay(500);
    if (backendRecord && isSameProcess(backendRecord)) {
      try { process.kill(backendRecord.pid, 'SIGKILL'); } catch {}
      await until(() => !isSameProcess(backendRecord), 'forced backend shutdown during cleanup', undefined, 5_000);
    }
    if (observed) {
      for (const record of observed.owned.values()) {
        if (!isSameProcess(record)) continue;
        try { process.kill(record.pid, 'SIGKILL'); } catch {}
      }
    }
    if (observed) {
      await waitForOwnedExit(observed);
      await removeOwnedDirectories(observed);
    }
  }
}

module.exports = { runCleanup, until, processTable, descendants, processIdentity, isSameProcess,
  closeElectron, environmentFor, isPrivateControlDirectory, commandArgument };
