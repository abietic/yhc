import assert from 'node:assert/strict';
import fsp from 'node:fs/promises';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import acceptance from '../browser-use/acceptance/run-model-acceptance.cjs';

const { execute, fixtureServer, listen, mcpDiagnostic, productionArgs, toolEvidence, writeCaseFile } = acceptance;

const directories = [];
after(async () => Promise.all(directories.map(directory => fsp.rm(directory, { recursive: true, force: true }))));

function request(origin, pathname, method = 'GET', body = '', headers = {}) {
  return new Promise((resolve, reject) => {
    const req = http.request(origin + pathname, { method, headers }, response => {
      let responseBody = '';
      response.setEncoding('utf8');
      response.on('data', chunk => { responseBody += chunk; });
      response.once('end', () => resolve({ status: response.statusCode, body: responseBody }));
    });
    req.once('error', reject);
    req.end(body);
  });
}

test('settings state follows the submitted reminder field', async () => {
  const fixture = fixtureServer();
  const origin = await listen(fixture.server);
  try {
    assert.equal((await request(origin, '/settings', 'POST')).status, 303);
    assert.equal(fixture.state.settings.reminders, false);
    assert.equal((await request(origin, '/settings', 'POST', 'reminders=on', { 'content-type': 'application/x-www-form-urlencoded' })).status, 303);
    assert.equal(fixture.state.settings.reminders, true);
    assert.equal((await request(origin, '/settings', 'POST', 'a'.repeat(1025))).status, 413);
    assert.equal(fixture.state.settings.reminders, true);
    assert.equal((await request(origin, '/settings', 'POST', 'reminders=', { 'content-type': 'application/x-www-form-urlencoded' })).status, 303);
    assert.equal(fixture.state.settings.reminders, false);
  } finally {
    await new Promise(resolve => fixture.server.close(resolve));
  }
});

test('synthetic login is sidecar-only and absent from the browser page', async () => {
  const fixture = fixtureServer();
  const origin = await listen(fixture.server);
  try {
    const page = await request(origin, '/login');
    assert.equal(page.status, 200);
    assert.doesNotMatch(page.body, /synthetic-login|Use synthetic test login/);
    assert.equal((await request(origin, '/synthetic-login', 'POST')).status, 403);
    const token = fixture.sidecar.completeSyntheticLogin();
    assert.equal((await request(origin, '/synthetic-login', 'POST', '', { 'x-yhc-synthetic-handoff': 'wrong-token' })).status, 403);
    assert.equal((await request(origin, '/synthetic-login', 'POST', '', { 'x-yhc-synthetic-handoff': token })).status, 303);
    assert.equal(fixture.state.login.completed, true);
  } finally {
    await new Promise(resolve => fixture.server.close(resolve));
  }
});

test('fixture persists only one committed write after a lost receipt', async () => {
  const fixture = fixtureServer();
  const origin = await listen(fixture.server);
  try {
    await assert.rejects(request(origin, '/once', 'POST'));
    assert.equal(fixture.state.once.writes, 1);
    assert.equal((await request(origin, '/readback?case=unknown-write&value=committed', 'POST')).status, 200);
    assert.equal(fixture.state.readbacks['unknown-write'], 'committed');
  } finally {
    await new Promise(resolve => fixture.server.close(resolve));
  }
});

test('default execution records unavailable production execution without treating it as a pass', async t => {
  const optIn = process.env.YHC_BROWSER_LIVE_MODEL_ACCEPTANCE;
  delete process.env.YHC_BROWSER_LIVE_MODEL_ACCEPTANCE;
  t.after(() => {
    if (optIn !== undefined) process.env.YHC_BROWSER_LIVE_MODEL_ACCEPTANCE = optIn;
  });
  const directory = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-browser-acceptance-test-'));
  directories.push(directory);
  const result = await execute({ temporaryDirectory: directory, scriptedHandoff: false });
  assert.equal(result.model_execution, 'blocked');
  assert.equal(result.results.length, 3);
  assert.ok(result.results.every(entry => entry.runner.status === 'blocked' && entry.oracle === 'failed'));
});

test('case files pin the production yhc exec requirement and private browser control directory', async () => {
  const directory = await fsp.mkdtemp(path.join(os.tmpdir(), 'yhc-browser-acceptance-case-'));
  directories.push(directory);
  const file = await writeCaseFile(directory, 'http://127.0.0.1:43123', { id: 'persist-refresh', prompt: 'fixture' });
  const record = JSON.parse(await fsp.readFile(file, 'utf8'));
  assert.equal(record.yhc.required_command, 'yhc exec');
  assert.equal(record.workspace.startsWith(directory), true);
  assert.equal(await fsp.stat(path.join(record.workspace, '.mcp.json')).then(info => (info.mode & 0o777)), 0o600);
  assert.equal(record.yhc.workspace_mcp_config.mcpServers['local-browser'].args.at(-2), '--control-dir');
  assert.match(record.yhc.workspace_mcp_config.mcpServers['local-browser'].args.at(-1), /control-/);
});

test('production evidence accepts only local-browser tool events and a completed result', () => {
  const evidence = toolEvidence('{"type":"event","event":{"tool":{"tool_name":"mcp__local-browser__open"}}}\n{"type":"event","event":{"tool":{"tool_name":"Bash"}}}\n{"type":"result","result":{"status":"completed"}}\nnot-json');
  assert.deepEqual(evidence, {
    tools: ['mcp__local-browser__open'], tool_count: 1, tool_kinds: 1, result_status: 'completed',
    provider_calls: null, provider_duration_millis: null,
  });
  const args = productionArgs('fixture', 48, 120000);
  assert.deepEqual(args.slice(0, 3), ['exec', 'fixture', '--output-format']);
  assert.ok(args.includes('--yolo'));
  assert.ok(args.includes('20'));
  assert.ok(args.includes('48'));
  assert.equal(mcpDiagnostic('health=connect_failed local-browser'), 'connect_failed');
});
