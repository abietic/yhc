'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { _electron } = require('playwright-core');
const {
  closeElectron, commandArgument, descendants, environmentFor, isPrivateControlDirectory,
  isSameProcess, processIdentity, processTable, until,
} = require('./packaged-cleanup.cjs');
const { openCapability } = require('./packaged-handoff.cjs');
const { chooseReceiptWindow, startReceiptFixture } = require('./cross-window-fixture.cjs');
const { startRecovery } = require('./cross-window-recovery.cjs');
const { runCrossWindowTurn } = require('./cross-window-turn.cjs');

function scenarioLocation(error) {
  if (typeof error?.stack !== 'string') return;
  for (const frame of error.stack.split('\n').slice(1)) {
    if (!/^\s*at /.test(frame)) continue;
    const match = frame.match(/(?:^|[/\\( ])((?:native-ownership|native-desktop|scripted-targets|plugin-scenario|cross-session|preview-observer|dual-composer)\.cjs:\d+):\d+\)?$/);
    if (match) return match[1];
  }
}

async function expandCapability(main, name, receipt) {
  const trace = receipt.panels ??= [];
  async function step(stage, operation) {
    const start = performance.now();
    let result = 'failed';
    try {
      const value = await operation();
      result = 'ok';
      return value;
    } finally {
      // Only record the fixed step labels. The error and session ID stay local.
      trace.push({panel:name, stage, result, elapsedMs:Math.round(performance.now() - start)});
    }
  }

  const panel = main.locator(`#${name}-capability`);
  if (!await step('state', () => panel.evaluate(details => details.open))) {
    await step('expand', () => openCapability(main, panel));
  }
  await step('visible', () => main.locator(`#chat-${name}`).waitFor());
  if (name === 'browser') {
    return step('session', () => main.evaluate(async () => (await window.yhcDesktop.api('listSessions')).sessions[0].id));
  }
}

function viewers(app) {
  return app.windows().filter(w => w.url().endsWith('/floating-preview/index.html'));
}

async function hideAndMonitorViewer(app, viewer, signal) {
  let reopened = false;
  // A replacement can open and disappear before the Hide click resolves.
  app.once('window', () => { reopened = true; });
  await viewer.locator('#hide').click({timeout:3000});
  await until(() => viewer.isClosed(), 'viewer closed', signal, 3000);
  return () => !reopened && viewers(app).length === 0;
}

function ownedResources(app) {
  const pid = app.process().pid;
  const owner = {pid, identity:processIdentity(pid)};
  const processes = new Map();
  const directories = new Map();
  function sample() {
    if (!isSameProcess(owner)) return [];
    const table = processTable();
    const rows = descendants(table, pid);
    const parent = table.find(row => row.pid === pid);
    if (parent) rows.push(parent);
    for (const row of rows) {
      if (!processes.has(row.pid)) {
        const identity = processIdentity(row.pid);
        if (identity) processes.set(row.pid, {pid:row.pid, identity});
      }
      if (!row.command.includes(' serve browser-preview ')) continue;
      const dir = commandArgument(row.command, '--control-dir');
      if (!dir || !isPrivateControlDirectory(dir) || directories.has(dir)) continue;
      const stat = fs.lstatSync(dir, {throwIfNoEntry:false});
      if (stat?.isDirectory() && stat.uid === process.getuid() && !(stat.mode & 0o077)) directories.set(dir, stat);
    }
    return rows;
  }
  async function finish(receipt) {
    const remaining = () => [...processes.values()].filter(isSameProcess);
    for (const signal of ['SIGTERM', 'SIGKILL']) {
      if (!remaining().length) break;
      for (const record of remaining()) {
        try { process.kill(record.pid, signal); } catch (error) { if (error.code !== 'ESRCH') throw error; }
      }
      await until(() => !remaining().length, 'owned processes', undefined, 2000).catch(() => {});
    }
    receipt.remainingProcesses = remaining().length;
    if (receipt.remainingProcesses) throw new Error('owned process survived');
    finishControlDirectories(directories, receipt);
  }
  sample();
  return {sample, finish};
}

function finishControlDirectories(directories, receipt) {
  receipt.controlDirectories = directories.size;
  let stage;
  try {
    for (const [dir, before] of directories) {
      stage = 'inspect';
      const after = fs.lstatSync(dir, {throwIfNoEntry:false});
      if (!after) continue;
      stage = 'identity';
      assert.ok(after.isDirectory() && before.dev === after.dev && before.ino === after.ino, 'control directory changed owner');
      stage = 'remove';
      fs.rmSync(dir, {recursive:true});
    }
    stage = 'verify';
    // Do not follow or delete a replacement. Only ENOENT proves absence.
    receipt.remainingControlDirectories = [...directories.keys()].filter(dir =>
      fs.lstatSync(dir, {throwIfNoEntry:false})).length;
    assert.equal(receipt.remainingControlDirectories, 0, 'control directory remained');
  } catch (error) {
    receipt.controlCleanupFailure = stage;
    throw error;
  }
}

function cleanupPassed(cleanup, {ownershipChecked, session, bothMounted}) {
  return ownershipChecked && cleanup.fixtureRemoved === true &&
    cleanup.remainingProcesses === 0 && cleanup.remainingControlDirectories === 0 &&
    (!session || (cleanup.browserDetached === true && cleanup.windowDetached === true)) &&
    (!bothMounted || cleanup.windowStillReady === true);
}

async function runAttempt({root, paths, scenario, compiled, provider, pixels, orders, suite, closePreview, noPreview, quietBatch, signal, receipt, save}) {
  const tracing = scenario?.name === 'cross-session';
  const watchOnly = quietBatch || scenario?.checkWatch;
  const manual = noPreview || (tracing && !scenario.automatic);
  let app, main, session, resources, fixture, recovery, captures, observeTeardown;
  const status = type => main.evaluate(([type, id]) => window.yhcDesktop[type]('status', id), [type, session]);
  async function drop(type) {
    const entry = await status(type);
    if (entry.id) await main.evaluate(([type, id, binding]) => window.yhcDesktop[type]('disconnect', id, binding), [type, session, entry.id]);
    await until(async () => (await status(type)).state === 'none', 'disconnect', undefined, 7000);
  }
  async function ready(type) {
    await until(async () => {
      const entry = await status(type);
      if (entry.state === 'unavailable') throw new Error('mount unavailable');
      return ['ready', 'active'].includes(entry.state);
    }, 'mount ready', signal, 65000);
  }
  function phase(name) { receipt.phase = name; save(); signal.throwIfAborted(); }
  try {
    phase('fixture');
    const project = path.join(root, 'project');
    for (const dir of ['home','tmp','project','data']) fs.mkdirSync(path.join(root, dir), {mode:0o700});
    if (scenario) {
      assert.ok(!provider && !suite && (tracing && !quietBatch ? !noPreview : noPreview) && !closePreview);
      await scenario.setup?.({root, paths, compiled, signal, receipt, phase});
      phase('local-provider');
      recovery = await require('./scripted-targets.cjs').startScript();
      provider = recovery.provider;
    }
    fixture = await startReceiptFixture(root, compiled, {pixels, orders, suite, index:receipt.index});
    if (pixels) receipt.pixelSHA256 = fixture.pixelSHA256;
    if (suite === 'recovery') {
      recovery = await startRecovery(fixture.number, receipt);
      provider = recovery.provider;
    }
    phase('desktop');
    const env = environmentFor(root, paths.chromiumPath, fixture.port);
    if (provider) {
      delete env.PROV_BASE_URL;
      delete env.PROV_MODEL;
      Object.assign(env, provider);
    }
    const args = ['--user-data-dir=' + path.join(root, 'data'), '--use-mock-keychain'];
    if (watchOnly) args.push('--watch-only-previews');
    if (manual) args.push('--manual-window-preview');
    app = await _electron.launch({executablePath:paths.executable, args, env, timeout:45000});
    resources = ownedResources(app);
    // Only these scenarios have a fixed, independently known set of helpers.
    if ((tracing || (!scenario && provider)) && process.env.YHC_ACCEPTANCE_NATIVE_FRAMES === '1') {
      const scope = tracing ? 'cross-session' : 'single-window';
      captures = require('./native-captures.cjs').observeCaptures(paths.app, scope);
    }
    main = await app.firstWindow({timeout:25000});
    main.setDefaultTimeout(20000);
    if (tracing || quietBatch) await require('./preview-observer.cjs').observePreviews(app);
    await app.evaluate(({dialog}, project) => {
      dialog.showOpenDialog = async () => ({canceled:false, filePaths:[project]});
    }, project);
    await main.locator('#new-session').click();
    phase('browser-panel');
    session = await expandCapability(main, 'browser', receipt);
    phase('browser');
    await main.locator('#chat-browser-port').fill(String(fixture.port));
    await main.locator('#chat-browser-preview').click();
    await ready('browserUse');
    receipt.browserReady = true;
    // Keep the original first-frame and Hide barrier even in watch-only mode.
    if (watchOnly) {
      const target = await status('browserUse');
      await main.evaluate(([id, target]) => window.yhcDesktop.browserUse('watch', id, target), [session, target.id]);
    }
    phase('computer-panel');
    await expandCapability(main, 'computer', receipt);
    let stayedClosed;
    if (noPreview || tracing) {
      // Finish the isolated page viewer before selecting a native window.
      // Count any subsequent window creation, even a short-lived viewer.
      phase('hide-page-preview');
      const page = await until(() => viewers(app)[0], 'page viewer', signal, 8000);
      await page.locator('#frame.ready').waitFor({timeout:8000});
      stayedClosed = await hideAndMonitorViewer(app, page, signal);
      assert.ok(stayedClosed(), 'unexpected window while hiding page viewer');
    }
    const preview = receipt.preview = {connectAt:Date.now()};
    phase('window');
    await main.locator('#chat-computer-computer').click();
    const helper = path.join(paths.app, 'Contents/Resources/bin/yhc-computer');
    phase('find-picker');
    const picker = await until(() => resources.sample().find(row => row.command === helper + ' --pick'), 'owned picker', signal);
    preview.pickerAt = Date.now();
    phase('select-receipt');
    chooseReceiptWindow({pickerPath:compiled.pickerPath, pickerPID:picker.pid, title:fixture.title, receipt});
    phase('window-ready');
    await ready('chatComputer');
    const mounted = resources.sample();
    captures?.sample(mounted);
    receipt.bothMounted = true;
    preview.readyAt = Date.now();
    if (manual) {
      phase('check-manual-preview');
      const bound = await status('chatComputer');
      assert.ok(bound.id && bound.kind === 'computer' && bound.state === 'ready' && bound.floating);
      preview.neverOpened = stayedClosed();
      assert.ok(preview.neverOpened, 'unexpected viewer during native mount');
    }
    if (closePreview) {
      phase('close-preview');
      const bound = await status('chatComputer');
      assert.ok(bound.id && bound.kind === 'computer' && bound.state === 'ready');
      const viewer = await until(async () => {
        const wins = viewers(app);
        if (wins.length !== 1) return;
        const win = wins[0];
        if (await win.evaluate(() => document.querySelector('#target')?.textContent === 'Shared window' &&
            document.querySelector('#frame')?.classList.contains('ready'))) return win;
      }, 'shared window viewer', signal, 8000);
      preview.frameObservedAt = Date.now();
      stayedClosed = await hideAndMonitorViewer(app, viewer, signal);
      preview.closedAt = Date.now();
      assert.ok(stayedClosed(), 'unexpected window while hiding shared viewer');
      const kept = await status('chatComputer');
      assert.equal(kept.id, bound.id);
      assert.equal(kept.state, 'ready');
    }
    if (provider) {
      phase(scenario ? 'local-scenario' : 'model');
      save();
      preview.turnAt = Date.now();
      try {
        const ctx = {main, sessionID:session, number:fixture.number, decoyNumber:fixture.decoyNumber,
          readField:fixture.readField, pixels, orders, signal};
        if (scenario) {
          await scenario.exercise({...ctx, root, receipt, phase, app, captures, port:fixture.port, script:recovery.script,
            onTeardown: callback => { observeTeardown = callback; }});
        } else {
          receipt.turn = {};
          await runCrossWindowTurn({...ctx, evidence:receipt.turn});
        }
      } finally {
        preview.endAt = Date.now();
        if (closePreview || noPreview) {
          preview.stayedClosed = stayedClosed();
          assert.ok(preview.stayedClosed, 'preview reopened during turn');
        }
      }
    }
    phase('disconnect');
  } catch (error) {
    if (scenario) {
      const at = scenarioLocation(error);
      if (at) receipt.failureLocation = at;
    }
    if (receipt.phase === 'select-receipt') {
      try { receipt.changesAtPickFailure = fixture.readField().changes; } catch { /* unavailable */ }
    }
    if (Number.isInteger(error.status)) receipt.childExitCode = error.status;
    receipt.failedPhase = receipt.phase;
  } finally {
    observeTeardown?.('beforeCleanup');
    const cleanup = receipt.cleanup = {passed:false};
    let ownershipChecked = true;
    try {
      const rows = resources?.sample();
      if (rows) captures?.sample(rows);
    } catch { ownershipChecked = false; }
    if (session) {
      try {
        await drop('browserUse');
        if (receipt.bothMounted) cleanup.windowStillReady = (await status('chatComputer')).state === 'ready';
        cleanup.browserDetached = true;
      } catch { cleanup.browserDetached = false; }
      try { await drop('chatComputer'); cleanup.windowDetached = true; }
      catch { cleanup.windowDetached = false; }
      if (quietBatch && receipt.preview) {
        // Include transient windows, rejected Watch and frame requests through detach.
        const { traceFor, quietTraceOK } = require('./preview-observer.cjs');
        try { receipt.preview.trace = await traceFor(app); } catch { /* Fail closed below. */ }
        receipt.preview.traceVerified = quietTraceOK(receipt.preview.trace);
        if (!receipt.preview.traceVerified) receipt.failedPhase ??= 'quiet-preview';
      }
    }
    try {
      await closeElectron(app);
      observeTeardown?.('beforeSweep');
      if (resources) await resources.finish(cleanup);
      observeTeardown?.('afterSweep');
    } finally {
      try {
        try {
          if (captures) receipt.nativeCaptures = await captures.finish();
        } finally {
          try { await recovery?.close(); }
          finally { if (fixture) await fixture.close(); }
        }
      }
      finally {
        fs.rmSync(root, {recursive:true, force:true});
        cleanup.fixtureRemoved = !fs.existsSync(root);
      }
    }
    cleanup.passed = cleanupPassed(cleanup, {ownershipChecked, session, bothMounted:receipt.bothMounted});
    receipt.passed = !receipt.failedPhase && receipt.bothMounted === true && cleanup.passed &&
      (!scenario || receipt.turn?.passed === true);
    save();
  }
}

module.exports = { cleanupPassed, expandCapability, finishControlDirectories, hideAndMonitorViewer, runAttempt, scenarioLocation };
