import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import path from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import test from 'node:test';

const pilot = process.env.NATIVE_USE_PILOT;
const fixtureApp = process.env.NATIVE_USE_FIXTURE_APP || '/private/tmp/yhc-native-use-missing.app';
const physical = process.env.NATIVE_USE_PHYSICAL_ACCEPTANCE === '1';

function startPilot(target = fixtureApp) {
  assert.ok(pilot, 'NATIVE_USE_PILOT must point to a compiled pilot binary');
  return spawn(pilot, ['--fixture-app', target], { stdio: ['pipe', 'pipe', 'pipe'] });
}

function requests(child) {
  let pending = [];
  let buffered = '';
  child.stdout.setEncoding('utf8');
  child.stdout.on('data', chunk => {
    buffered += chunk;
    for (;;) {
      const newline = buffered.indexOf('\n');
      if (newline < 0) return;
      const line = buffered.slice(0, newline);
      buffered = buffered.slice(newline + 1);
      const resolve = pending.shift();
      if (resolve) resolve(JSON.parse(line));
    }
  });
  return value => new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('MCP response timed out')), 8000);
    pending.push(response => {
      clearTimeout(timer);
      resolve(response);
    });
    child.stdin.write(JSON.stringify(value) + '\n');
  });
}

async function stop(child) {
  child.stdin.end();
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('pilot did not exit after stdin EOF')), 5000);
    child.once('exit', code => {
      clearTimeout(timer);
      assert.equal(code, 0);
      resolve();
    });
  });
}

test('native pilot exposes only fixture-safe MCP behavior', async () => {
  const child = startPilot('/private/tmp/yhc-native-use-missing.app');
  const request = requests(child);
  try {
    const initialized = await request({ jsonrpc: '2.0', id: 1, method: 'initialize', params: {} });
    assert.equal(initialized.result.serverInfo.name, 'yhc-native-use-pilot');

    const ping = await request({ jsonrpc: '2.0', id: 2, method: 'ping', params: {} });
    assert.deepEqual(ping.result, {});

    const tools = await request({ jsonrpc: '2.0', id: 3, method: 'tools/list', params: {} });
    assert.deepEqual(tools.result.tools.map(tool => tool.name), ['observe', 'set_enabled']);

    const badObserve = await request({ jsonrpc: '2.0', id: 4, method: 'tools/call', params: {
      name: 'observe', arguments: { unexpected: true },
    } });
    assert.equal(badObserve.result.isError, true);
    assert.match(badObserve.result.content[0].text, /observe accepts no arguments/);

    const badSet = await request({ jsonrpc: '2.0', id: 5, method: 'tools/call', params: {
      name: 'set_enabled', arguments: { observation_id: 'x', enabled: 'true' },
    } });
    assert.equal(badSet.result.isError, true);
    assert.match(badSet.result.content[0].text, /requires observation_id and enabled/);

    const unavailable = await request({ jsonrpc: '2.0', id: 6, method: 'tools/call', params: {
      name: 'observe', arguments: {},
    } });
    assert.equal(unavailable.result.isError, true);
    assert.match(unavailable.result.content[0].text, /Accessibility is not authorized|fixture is not running|fixture is not frontmost/i);

    const unknown = await request({ jsonrpc: '2.0', id: 7, method: 'fixture/escape', params: {} });
    assert.equal(unknown.error.code, -32601);
  } finally {
    await stop(child);
  }
});

function runDriver(action) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.env.NATIVE_USE_PHYSICAL_DRIVER, ['--fixture-app', fixtureApp, action], {
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    let stdout = '';
    let stderr = '';
    child.stdout.setEncoding('utf8');
    child.stderr.setEncoding('utf8');
    child.stdout.on('data', chunk => { stdout += chunk; });
    child.stderr.on('data', chunk => { stderr += chunk; });
    child.once('error', reject);
    child.once('exit', code => code === 0 ? resolve(stdout) : reject(new Error(stderr || 'physical driver exited ' + code)));
  });
}

test('physical fixture acceptance is opt-in', { skip: !physical }, async () => {
  assert.ok(process.env.NATIVE_USE_PHYSICAL_DRIVER,
    'set NATIVE_USE_PHYSICAL_DRIVER to the exact-fixture pause/resume driver');
  assert.match(fixtureApp, /YHCNativeUseFixture\.app$/);
  const child = startPilot();
  const request = requests(child);
  try {
    const observed = await request({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: {
      name: 'observe', arguments: {},
    } });
    assert.equal(observed.result.isError, false);
    const observation = JSON.parse(observed.result.content[0].text).observation_id;

    assert.match(await runDriver('pause'), /fixture_bound=true paused=true/);
    const paused = await request({ jsonrpc: '2.0', id: 2, method: 'tools/call', params: {
      name: 'observe', arguments: {},
    } });
    assert.equal(paused.result.isError, true);
    const stale = await request({ jsonrpc: '2.0', id: 3, method: 'tools/call', params: {
      name: 'set_enabled', arguments: { observation_id: observation, enabled: true },
    } });
    assert.equal(stale.result.isError, true);

    assert.match(await runDriver('resume'), /fixture_bound=true paused=false/);
    const staleAfterResume = await request({ jsonrpc: '2.0', id: 7, method: 'tools/call', params: {
      name: 'set_enabled', arguments: { observation_id: observation, enabled: true },
    } });
    assert.equal(staleAfterResume.result.isError, true);
    const afterResume = await request({ jsonrpc: '2.0', id: 4, method: 'tools/call', params: {
      name: 'observe', arguments: {},
    } });
    assert.equal(afterResume.result.isError, false);
  } finally {
    await stop(child);
  }
});

// This case owns the spawned processes. Run it with all other fixture copies closed.
test('a long-lived connection accepts the relaunched fixture only after a new observation',
  { skip: process.env.NATIVE_USE_RELAUNCH_ACCEPTANCE !== '1', timeout: 25000 }, async () => {
    const child = startPilot();
    const request = requests(child);
    const executable = path.join(fixtureApp, 'Contents', 'MacOS', 'YHCNativeUseFixture');
    const launch = () => spawn(executable, [], { stdio: 'ignore' });
    const stopFixture = async app => {
      if (app.exitCode !== null || app.signalCode) return;
      const exited = once(app, 'exit');
      app.kill('SIGTERM');
      await exited;
    };
    async function observe() {
      for (let attempt = 0; attempt < 50; attempt++) {
        const result = (await request({ jsonrpc: '2.0', id: 1, method: 'tools/call',
          params: { name: 'observe', arguments: {} } })).result;
        if (!result.isError) return JSON.parse(result.content[0].text);
        await delay(100);
      }
      throw new Error('The running pilot could not observe the foreground fixture');
    }
    let app = launch();
    try {
      const original = await observe();
      await stopFixture(app);
      app = launch();
      const stale = await request({ jsonrpc: '2.0', id: 2, method: 'tools/call',
        params: { name: 'set_enabled', arguments: {
          observation_id: original.observation_id, enabled: !original.enabled,
        } } });
      assert.equal(stale.result.isError, true);
      const current = await observe();
      assert.notEqual(current.observation_id, original.observation_id);
      assert.equal(current.enabled, original.enabled);
    } finally {
      await stopFixture(app);
      await stop(child);
    }
  });
