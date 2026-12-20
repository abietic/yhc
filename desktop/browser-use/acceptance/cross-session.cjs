'use strict';
const fs = require('node:fs');
const cp = require('node:child_process');
const path = require('node:path');
const crypto = require('node:crypto');
const assert = require('node:assert/strict');
const { setTimeout: sleep } = require('node:timers/promises');
const { transfer, web, native } = require('./scripted-targets.cjs');
const { traceFor, quietTraceOK } = require('./preview-observer.cjs');
const { runPreviewScenario } = require('./run-cross-window.cjs');
const { packageKey } = require('./package-identity.cjs');

const errors = {
  'stale-window': /Refresh the selected window before changing control\.$/,
  browser_changed: /refresh the current browser$/,
  browser_busy: /disconnect the existing legacy connection first$/,
};

function validateTrace(trace, automatic, {quietBatch = false, checkWatch = false} = {}) {
  if (quietBatch || checkWatch) {
    assert.ok(!automatic && !(quietBatch && checkWatch));
    assert.deepEqual(trace.readyInB.map(entry => entry.kind), ['textedit','textedit','preview','preview']);
    const ids = trace.readyInB.map(entry => entry.generation);
    assert.ok(ids.every(Number.isSafeInteger));
    assert.equal(new Set(ids).size, 4);
    if (quietBatch) assert.ok(quietTraceOK(trace));
    else {
      assert.deepEqual(trace.windows.map(row => row.kind), ['preview','computer','textedit']);
      assert.equal(trace.watchRequests, 3);
      for (const [i, row] of trace.windows.entries()) {
        assert.equal(row.owner, i === 2 ? 'B' : 'A');
        assert.equal(row.action, 'watch');
        assert.ok(row.replies > 0 && row.renderReady <= row.closed && row.lastRequest <= row.closed);
        assert.equal(row.focused, false);
        assert.equal(row.late, 0);
        assert.equal(row.replyAfterClose, 0);
      }
    }
  } else validateWatching(trace, automatic);
  assert.equal(trace.unattributedRequest, undefined);
  assert.deepEqual(trace.denials.map(d => d.reason), [
    'stale-window', 'browser_changed', 'browser_changed', 'browser_busy', ...Array(4).fill('browser_changed'),
  ]);
}

function validateWatching(trace, automatic) {
  assert.equal(trace.unattributedRequest, undefined);
  const a = automatic ? 3 : 2;
  const kinds = [
    'preview',
    'computer',
    ...(automatic ? ['computer'] : []),
    'textedit',
    'textedit',
    'preview',
    'preview',
  ];
  assert.deepEqual(
    trace.windows.map((w) => w.kind),
    kinds
  );
  const live = trace.windows;
  for (const [index, row] of live.entries()) {
    assert.equal(row.owner, index < a ? 'A' : 'B');
    assert.ok(Number.isSafeInteger(row.generation));
    assert.equal(row.late, 0);
    assert.equal(row.focused, false);
    assert.equal(row.replyAfterClose, 0);
    if (row.renderReady !== undefined) assert.ok(row.renderReady <= row.closed);
    assert.ok(row.closed >= row.created);
    if (row.requested) assert.ok(row.lastRequest <= row.closed);
  }
  // The two B documents are separate bindings, as are the two page mounts.
  assert.equal(new Set(live.slice(a).map((w) => w.generation)).size, 4);
  assert.equal(live[1].action === 'watch', !automatic);
  assert.ok(live[1].replies > 0 && live[1].shown !== undefined && live[1].renderReady !== undefined);
}
async function waitFor(fn, limit = 20000) {
  const until = Date.now() + limit;
  while (Date.now() < until) {
    const value = await fn();
    if (value) return value;
    await sleep(60);
  }
  throw Error('timeout');
}

async function exercise(ctx, {automatic, quietBatch, checkWatch}) {
  const { main, sessionID: A, app, root, port, receipt, phase } = ctx;
  const t = (receipt.cross = { checks: [], automatic, quietBatch, checkWatch }),
    browser = 'browserUse',
    nativeRoute = 'chatComputer',
    legacy = 'chatBrowser';
  const step = (action) => {
    t.step = action;
    phase(action);
  };
  const ok = () => {
    t.checks.push(t.step);
  };
  const select = (id) => main.evaluate((i) => window.yhcDesktop.selectPreviewChat(i), id);
  const invoke = (route, op = 'status', value = undefined, id = A) =>
    main.evaluate(
      ([route, op, value, id]) => window.yhcDesktop[route](op, id, value),
      [route, op, value, id]
    );
  const dialog = (filename) =>
    app.evaluate(({ dialog }, file) => {
      dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [file] });
    }, filename);
  const active = async (r, id = A) =>
    waitFor(async () => {
      const x = await invoke(r, 'status', undefined, id);
      if (x.state === 'unavailable') throw Error('unavailable');
      return x.id && ['active', 'ready'].includes(x.state) ? x : null;
    }, 30000);
  const drop = async (r, x, id = A) => {
    await invoke(r, 'disconnect', x.id, id);
    assert.equal((await invoke(r, 'status', undefined, id)).state, 'none');
  };
  const present = async (r, x, id = A) => assert.equal((await active(r, id)).id, x.id);
  const reject = (promise, reason = 'browser_changed') =>
    assert.rejects(promise, (error) => errors[reason].test(error.message.split('\n', 1)[0]));
  const doc = path.join(root, 'joint-' + crypto.randomUUID() + '.txt'),
    projectB = path.join(root, 'projectB');
  const probe = (op) =>
    cp.execFileSync(path.join(root, 'text-probe'), [op, doc], { timeout: 31000, stdio: 'ignore' });
  const { processTable, descendants, commandArgument, isPrivateControlDirectory } = require(
    path.join(__dirname, 'packaged-cleanup.cjs')
  );
  const dirs = () =>
    new Set(
      descendants(processTable(), app.process().pid)
        .filter((r) => / serve (browser-preview|native-use) /.test(r.command))
        .map((r) => commandArgument(r.command, '--control-dir'))
        .filter((r) => r && isPrivateControlDirectory(r) && fs.existsSync(r))
    );
  const added = (before) => [...dirs()].filter((x) => !before.has(x));
  const removed = async (xs) => waitFor(() => xs.every((x) => !fs.existsSync(x)), 10000);
  let opened = false;
  try {
    step('both-mounted');
    const w = await active(browser),
      n = await active(nativeRoute);
    assert.equal((await invoke(legacy)).id, w.id);
    assert.equal(n.session, n.id);
    assert(Number.isInteger(n.epoch));
    ok();
    step('visible-actions');
    const screen = async (paused) => {
      await main.evaluate(() => {
        for (const kind of ['browser', 'computer'])
          document.getElementById('chat-' + kind + '-refresh').click();
      });
      await main.waitForFunction(
        (paused) => {
          const detail = (kind) => document.getElementById('chat-' + kind + '-detail').textContent;
          return (
            detail('browser').includes('select text') &&
            detail('browser').includes('scroll an observed element') &&
            (paused
              ? !detail('computer').includes('Available when observed')
              : detail('computer').includes('press Enter or Escape'))
          );
        },
        paused,
        { timeout: 12000 }
      );
    };
    t.browserActions = w.supportedActions;
    t.nativeActions = n.supportedActions;
    assert.deepEqual(w.supportedActions, [
      'observe',
      'click',
      'type',
      'select_text',
      'insert_text',
      'drag',
      'scroll',
    ]);
    assert.deepEqual(n.supportedActions, ['observe', 'press', 'type_text', 'scroll', 'press_key']);
    await screen(false);
    ok();
    const hideNative = async () => {
      const viewer = await waitFor(
        () => app.windows().find((w) => w.url().endsWith('/floating-preview/index.html')),
        8000
      );
      await viewer.locator('#frame.ready').waitFor({ timeout: 8000 });
      await viewer.locator('#hide').click({ timeout: 3000 });
      await waitFor(() => viewer.isClosed(), 3000);
    };
    if (automatic) await hideNative();
    else if (!quietBatch) {
      await invoke(nativeRoute, 'watch', n.id);
      await hideNative();
    }
    await present(nativeRoute, n);
    step('native-epoch');
    const control = { session: n.session, epoch: n.epoch };
    const pause = await invoke(nativeRoute, 'pause', control);
    assert.equal(pause.state, 'paused');
    assert(pause.epoch > n.epoch);
    assert(!pause.supportedActions?.length);
    await screen(true);
    t.pauseHidesNativeOnly = true;
    await reject(invoke(nativeRoute, 'resume', control), 'stale-window');
    assert.equal((await invoke(nativeRoute)).state, 'paused');
    const resumed = await invoke(nativeRoute, 'resume', { session: n.session, epoch: pause.epoch });
    assert.equal(resumed.state, 'ready');
    assert(resumed.epoch > pause.epoch);
    await present(browser, w);
    ok();
    await screen(false);
    t.visibleAfterResume = true;
    if (automatic) await hideNative();
    const initial = await traceFor(app);
    assert.equal(initial.windows.length, quietBatch ? 1 : automatic ? 3 : 2);
    assert.ok(initial.windows.every((w) => w.closed !== undefined && w.replies > 0));
    const orig = dirs();
    t.originalDirs = orig.size;
    assert.equal(orig.size, 2);
    step('new-workspace');
    fs.mkdirSync(projectB, { mode: 0o700 });
    await dialog(projectB);
    const B = await main.evaluate(async (id) => {
      const y = window.yhcDesktop,
        s = await y.selectWorkspace();
      await y.api('createSession', { workspaceHandle: s.workspace_handle });
      const other = (await y.api('listSessions')).sessions.filter((x) => x.id !== id);
      if (other.length === 1) return other[0].id;
    }, A);
    assert(B && B !== A);
    await select(B);
    ok();
    step('no-inheritance');
    for (const r of [legacy, browser, nativeRoute])
      assert.equal((await invoke(r, 'status', undefined, B)).state, 'none');
    await reject(invoke(legacy, 'disconnect', w.id, B));
    await reject(invoke(nativeRoute, 'disconnect', n.id, B));
    ok();
    step('legacy-textedit');
    fs.writeFileSync(doc, 'YHC isolated desktop test\n', { flag: 'wx', mode: 0o600 });
    cp.execFileSync('/usr/bin/open', ['-a', '/System/Applications/TextEdit.app', doc], {
      timeout: 6000,
      stdio: 'ignore',
    });
    opened = true;
    await sleep(1500);
    probe('check');
    await dialog(doc);
    await invoke(legacy, 'textedit', undefined, B);
    const old = await active(legacy, B);
    assert.equal(old.kind, 'textedit');
    t.legacyTextActions = old.supportedActions;
    assert.deepEqual(old.supportedActions, ['observe_document', 'append_text']);
    await present(nativeRoute, old, B);
    if (checkWatch) {
      await invoke(nativeRoute, 'watch', old.id, B);
      await hideNative();
      await present(nativeRoute, old, B);
    }
    assert.equal((await invoke(browser, 'status', undefined, B)).state, 'none');
    ok();
    const oldDirs = added(orig);
    assert.equal(oldDirs.length, 1);
    step('name-conflict');
    await reject(invoke(browser, 'preview', port, B), 'browser_busy');
    await present(nativeRoute, old, B);
    ok();
    step('remove-via-new');
    await drop(nativeRoute, old, B);
    await removed(oldDirs);
    assert.equal((await invoke(legacy, 'status', undefined, B)).state, 'none');
    ok();
    step('new-textedit-legacy-browser');
    await invoke(nativeRoute, 'textedit', undefined, B);
    const cur = await active(nativeRoute, B);
    assert.notEqual(cur.id, old.id);
    assert.equal(cur.kind, 'textedit');
    await invoke(legacy, 'preview', port, B);
    const other = await active(legacy, B);
    assert.equal(other.kind, 'preview');
    await present(browser, other, B);
    await present(nativeRoute, cur, B);
    ok();
    step('stale-id-cross-session');
    await reject(invoke(nativeRoute, 'disconnect', old.id, B));
    await reject(invoke(legacy, 'disconnect', w.id, B));
    await present(browser, other, B);
    await present(nativeRoute, cur, B);
    ok();
    step('concurrent-remount');
    const prev = added(orig);
    assert.equal(prev.length, 2);
    await drop(browser, other, B);
    assert.equal(added(orig).length, 1);
    await Promise.all([
      reject(invoke(legacy, 'disconnect', other.id, B)),
      invoke(browser, 'preview', port, B),
    ]);
    const again = await active(browser, B);
    assert.notEqual(again.id, other.id);
    await present(legacy, again, B);
    await reject(invoke(legacy, 'disconnect', other.id, B));
    await present(nativeRoute, cur, B);
    ok();
    const replaceDirs = added(orig);
    assert.equal(replaceDirs.length, 2);
    assert.equal(replaceDirs.filter((x) => prev.includes(x)).length, 1);
    step('remove-via-legacy');
    await drop(legacy, again, B);
    await present(nativeRoute, cur, B);
    ok();
    step('close-b-while-attached');
    await select(A);
    await main.evaluate((id) => window.yhcDesktop.api('closeSession', { sessionID: id }), B);
    assert(
      await main.evaluate(
        async (id) => !(await window.yhcDesktop.api('listSessions')).sessions.some((x) => x.id === id),
        B
      )
    );
    ok();
    await removed([...prev, ...replaceDirs]);
    assert.deepEqual(dirs(), orig);
    t.privateDirectoriesReleased = 4;
    step('return-a');
    await present(browser, w);
    await present(nativeRoute, n);
    assert.equal(ctx.readField().changes, 0);
    assert.equal(fs.readFileSync(doc, 'utf8'), 'YHC isolated desktop test\n');
    probe('close');
    opened = false;
    ok();
    step('authorized-copy-after-return');
    await transfer(ctx, (request) => {
      const names = request.tools.map((tool) => tool.name);
      t.projected = ['CatalogStatus', web + 'observe', native + 'observe', native + 'type_text'].map((n) =>
        names.includes(n)
      );
      assert.deepEqual(t.projected, [false, true, true, true]);
    });
    await present(browser, w);
    await present(nativeRoute, n);
    ok();
    assert.equal(t.checks.length, 15);
  } finally {
    try {
      t.trace = await traceFor(app);
    } finally {
      if (opened) probe('close');
    }
    await select(A);
  }
  validateTrace(t.trace, automatic, t);
  t.passed = true;
}
function main(args) {
  assert.ok(!args.length || (args.length === 1 && ['--automatic','--quiet-batch','--check-watch'].includes(args[0])));
  const automatic = args[0] === '--automatic';
  const quietBatch = args[0] === '--quiet-batch';
  const checkWatch = args[0] === '--check-watch';
  return runPreviewScenario({
    name: 'cross-session',
    automatic, quietBatch, checkWatch,
    preflight(pkg) {
      assert.ok(packageKey(pkg) && !pkg.modified);
    },
    setup({ root }) {
      cp.execFileSync(
        'xcrun',
        ['swiftc', path.join(__dirname, 'TestDocument.swift'), '-o', path.join(root, 'text-probe')],
        { timeout: 120000 }
      );
    },
    exercise: (ctx) => exercise(ctx, {automatic, quietBatch, checkWatch}),
  });
}
if (require.main === module)
  main(process.argv.slice(2)).catch(() => {
    process.exitCode = 1;
  });
module.exports = { validateTrace, errors };
