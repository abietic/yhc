'use strict';

// Packaged Desktop acceptance for revoking a pending or active local preview.
// It creates every provider, profile and browser input under a private root.
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { once } = require('node:events');
const { sendResponse, message, openCapability } = require('./packaged-handoff.cjs');
const { packagedBrowserPaths, dailyChrome } = require('./run-packaged.cjs');
const {
  until,
  processTable,
  descendants,
  commandArgument,
  isPrivateControlDirectory,
  closeElectron,
  environmentFor,
  isSameProcess,
  processIdentity,
} = require('./packaged-cleanup.cjs');
const { packageIdentity, packageKey } = require('./package-identity.cjs');

const staleBrowserMessage = 'refresh the current browser';

function isStaleBrowserIDRejection(error) {
  return (
    error instanceof Error && error.message.split('\n', 1)[0].split('Error: ').at(-1) === staleBrowserMessage
  );
}

function safePackageIdentity(identity) {
  const key = packageKey(identity);
  assert.ok(key, 'package identity is incomplete');
  assert.equal(identity.modified, false, 'packaged application must be unmodified');
  return crypto.createHash('sha256').update(key).digest('hex');
}

async function main(receipt) {
  const paths = packagedBrowserPaths();
  const before = dailyChrome();
  const root = fs.mkdtempSync('/private/tmp/yhc-cancel-session-');
  const dirs = new Set();
  const records = new Map();
  let app,
    pending,
    serverListening = false;
  const sample = () => {
    for (const row of descendants(processTable(), app.process().pid)) {
      if (!records.has(row.pid)) records.set(row.pid, { pid: row.pid, identity: processIdentity(row.pid) });
      if (row.command.includes(' serve browser-preview ')) {
        const directory = commandArgument(row.command, '--control-dir');
        if (directory && isPrivateControlDirectory(directory)) dirs.add(directory);
      }
    }
  };
  const sequence = { value: 0 };
  const server = http.createServer(async (request, response) => {
    if (request.method === 'GET')
      return response.writeHead(200, { 'Content-Type': 'text/html' }).end('<body>local fixture</body>');
    if (
      request.method !== 'POST' ||
      request.url !== '/v1/responses' ||
      request.headers.authorization !== 'Bearer fixture'
    ) {
      return response.writeHead(403).end();
    }
    let input = '';
    for await (const chunk of request) input += chunk;
    let names;
    try {
      names = (JSON.parse(input).tools || []).map((tool) => tool.name);
    } catch {
      return response.writeHead(400).end();
    }
    if (names.includes('mcp__yhc-chat-browser__observe') && !pending) {
      receipt.advertised = {
        observe: true,
        Bash: names.includes('Bash'),
        WebFetch: names.includes('WebFetch'),
      };
      pending = response;
    } else sendResponse(response, message('Local fixture only.'), sequence);
  });
  try {
    receipt.package = safePackageIdentity(await packageIdentity(paths.app));
    server.listen(0, '127.0.0.1');
    await once(server, 'listening');
    serverListening = true;
    const port = server.address().port;
    for (const name of ['home', 'tmp', 'data', 'project'])
      fs.mkdirSync(path.join(root, name), { mode: 0o700 });
    receipt.steps.push('launch');
    app = await require('playwright-core')._electron.launch({
      executablePath: paths.executable,
      args: ['--use-mock-keychain', '--manual-window-preview', '--user-data-dir=' + path.join(root, 'data')],
      env: environmentFor(root, paths.chromiumPath, port),
      timeout: 30_000,
    });
    const window = await app.firstWindow();
    window.setDefaultTimeout(16_000);
    await app.evaluate(
      ({ dialog }, project) => {
        dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [project] });
      },
      path.join(root, 'project')
    );
    await window.locator('#new-session').click();
    if (!(await window.locator('#browser-capability').evaluate((panel) => panel.open)))
      await openCapability(window, window.locator('#browser-capability'));
    await window.locator('#chat-browser').waitFor();
    const sessionID = await window.evaluate(
      async () => (await window.yhcDesktop.api('listSessions')).sessions[0].id
    );
    const invoke = (action = 'status', value) =>
      window.evaluate(
        ([id, action, value]) => window.yhcDesktop.browserUse(action, id, value),
        [sessionID, action, value]
      );

    receipt.steps.push('cancel-pending');
    const first = await invoke('preview', port);
    assert.equal(first.state, 'connecting');
    assert.ok(first.id);
    sample();
    assert.equal((await invoke('disconnect', first.id)).state, 'none');
    assert.equal((await invoke()).state, 'none');
    assert.ok(
      [...dirs].every((directory) => !fs.existsSync(directory)),
      'pending preview left a control directory'
    );

    receipt.steps.push('reject-old-id');
    const next = await invoke('preview', port);
    assert.ok(next.id && next.id !== first.id);
    const active = await until(
      async () => {
        const status = await invoke();
        return status.state === 'active' && status;
      },
      'active local preview',
      undefined,
      35_000
    );
    assert.equal(active.id, next.id);
    sample();
    await assert.rejects(invoke('disconnect', first.id), (error) => {
      assert.ok(isStaleBrowserIDRejection(error), 'old browser ID must report the fixed refresh message');
      return true;
    });
    assert.equal((await invoke()).id, next.id, 'old ID rejection changed the active browser');

    receipt.steps.push('cancel-active-turn');
    const turn = await window.evaluate(async (id) => {
      window.testEnd = null;
      window.yhcDesktop.onEventStream(({ sessionID, event }) => {
        if (sessionID === id && event?.type === 'turn.finished')
          window.testEnd = { id: event.turn_id, reason: event.data.reason };
      });
      return window.yhcDesktop.api('startTurn', {
        sessionID: id,
        prompt: 'Reply only with OK.',
        clientTurnID: crypto.randomUUID(),
      });
    }, sessionID);
    assert.ok(turn.accepted && turn.turn_id);
    await until(() => pending, 'local fixture request', undefined, 12_000);
    assert.ok(!pending.destroyed && !pending.writableEnded, 'fixture request ended before cancellation');
    assert.equal(await window.evaluate(() => window.testEnd), null, 'turn finished before cancellation');
    assert.equal((await invoke('disconnect', next.id)).state, 'none');
    assert.ok(!pending.destroyed && !pending.writableEnded, 'disconnect canceled the authorized turn');
    assert.equal((await invoke()).state, 'none');
    assert.equal(await window.evaluate(() => window.testEnd), null);
    sendResponse(pending, message('OK'), sequence);
    assert.deepEqual(
      await until(() => window.evaluate(() => window.testEnd), 'turn completion', undefined, 15_000),
      { id: turn.turn_id, reason: 'completed' }
    );
    assert.equal((await invoke()).state, 'none');
    assert.ok(
      dirs.size && [...dirs].every((directory) => !fs.existsSync(directory)),
      'active preview left a control directory'
    );
    assert.equal(safePackageIdentity(await packageIdentity(paths.app)),receipt.package,'package changed');
    receipt.passed = true;
  } finally {
    try {
      if (app) await closeElectron(app);
    } finally {
      if (serverListening) {
        const stopped = once(server, 'close');
        server.close();
        server.closeAllConnections();
        await stopped;
      }
      try {
        await until(
          () => [...records.values()].every((record) => !isSameProcess(record)),
          'owned cleanup',
          undefined,
          6_000
        );
      } finally {
        receipt.cleanup = {
          fixtureRemoved: false,
          controlDirectoriesRemoved: [...dirs].every((directory) => !fs.existsSync(directory)),
          sampledProcessesRemoved: [...records.values()].every((record) => !isSameProcess(record)),
          dailyChromePreserved: JSON.stringify(before) === JSON.stringify(dailyChrome()),
        };
        fs.rmSync(root, { recursive: true, force: true });
        receipt.cleanup.fixtureRemoved = !fs.existsSync(root);
        receipt.passed &&= Object.values(receipt.cleanup).every(Boolean);
        receipt.directories = dirs.size;
      }
    }
  }
  return receipt;
}

if (require.main === module) {
  const receipt = { package: null, steps: [], passed: false, cleanup: {} };
  main(receipt)
    .catch(() => {
      receipt.passed = false;
    })
    .finally(() => {
      console.log(JSON.stringify(receipt));
      if (!receipt.passed) process.exitCode = 1;
    });
}

module.exports = { isStaleBrowserIDRejection, safePackageIdentity, staleBrowserMessage };
