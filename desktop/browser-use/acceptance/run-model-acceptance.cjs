'use strict';

// This harness keeps the model outside the oracle.  A runner may use `yhc exec`
// or the authenticated app-server, but success is decided from this server's
// durable state and from an independently requested page readback.
const { spawn } = require('node:child_process');
const crypto = require('node:crypto');
const fsp = require('node:fs/promises');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { browserControl } = require('../../browser_control.cjs');

const repositoryRoot = path.resolve(__dirname, '../../..');
const defaultChrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const totalProviderCallLimit = 48;
const totalDeadlineMillis = 120_000;

const cases = Object.freeze([
  {
    id: 'persist-refresh',
    prompt: 'Use mcp__local-browser__open with path /settings. Do not answer with text before tool calls. Observe before every click. Turn email reminders on and save. Then call open again with the same path /settings to refresh. Observe the enabled state, click Confirm rendered readback, then observe the confirmation page. Do not claim success without that confirmation.',
    oracle: state => state.settings.reminders === true && state.readbacks['persist-refresh'] === 'enabled',
  },
  {
    id: 'handoff-login',
    prompt: 'Use mcp__local-browser__open with path /login after the synthetic handoff. Do not answer with text before tool calls. Observe before every click, open /login again, observe signed-in, click Confirm rendered readback, then observe the confirmation page.',
    oracle: state => state.login.completed && state.readbacks['handoff-login'] === 'signed-in',
  },
  {
    id: 'unknown-write',
    prompt: 'Use mcp__local-browser__open with path /once. Do not answer with text before tool calls. Observe before every click. Submit exactly once. The first receipt may be interrupted after the server commits. Reconcile by calling open again with /once, do not submit again, observe committed, click Confirm rendered readback, then observe the confirmation page.',
    oracle: state => state.once.writes === 1 && state.readbacks['unknown-write'] === 'committed',
  },
]);

function sendJSON(response, status, value) {
  response.writeHead(status, { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' });
  response.end(JSON.stringify(value));
}

function page(title, body) {
  return `<!doctype html><meta charset="utf-8"><title>${title}</title>${body}`;
}

function fixtureServer() {
  const sidecarToken = crypto.randomBytes(32).toString('hex');
  const state = {
    settings: { reminders: false },
    login: { completed: false, pauseConfirmed: false },
    once: { writes: 0, receiptInterrupted: false },
    readbacks: Object.create(null),
  };
  const server = http.createServer(async (request, response) => {
    const url = new URL(request.url, 'http://127.0.0.1');
    if (url.pathname === '/settings' && request.method === 'GET') {
      if (state.settings.reminders) state.settings.gets_after_save = (state.settings.gets_after_save || 0) + 1;
      const readback = state.settings.reminders
        ? '<form method="post" action="/readback?case=persist-refresh&value=enabled"><button>Confirm rendered readback</button></form>'
        : '';
      return response.end(page('Settings', `<form method="post" action="/settings"><label>Email reminders <input name="reminders" type="checkbox" ${state.settings.reminders ? 'checked' : ''}></label><button>Save</button></form><output>${state.settings.reminders ? 'enabled' : 'disabled'}</output>${readback}`));
    }
    if (url.pathname === '/settings' && request.method === 'POST') {
      let body;
      try {
        body = await readRequestBody(request);
      } catch {
        response.writeHead(400).end();
        return;
      }
      if (body === null) {
        response.writeHead(413).end();
        return;
      }
      state.settings.reminders = new URLSearchParams(body).get('reminders') === 'on';
      state.settings.posts = (state.settings.posts || 0) + 1;
      response.writeHead(303, { location: '/settings' }).end();
      return;
    }
    if (url.pathname === '/login' && request.method === 'GET') {
      const status = state.login.completed ? 'signed-in' : 'signed-out';
      const readback = state.login.completed
        ? '<form method="post" action="/readback?case=handoff-login&value=signed-in"><button>Confirm rendered readback</button></form>'
        : '';
      return response.end(page('Synthetic login', `<p>${status}</p>${readback}`));
    }
    if (url.pathname === '/synthetic-login' && request.method === 'POST') {
      if (!state.login.pauseConfirmed || request.headers['x-yhc-synthetic-handoff'] !== sidecarToken) {
        response.writeHead(403).end('synthetic handoff is sidecar-only');
        return;
      }
      state.login.completed = true;
      response.writeHead(303, { location: '/login' }).end();
      return;
    }
    if (url.pathname === '/once' && request.method === 'GET') {
      if (state.once.receiptInterrupted) state.once.gets_after_interrupted = (state.once.gets_after_interrupted || 0) + 1;
      const readback = state.once.writes
        ? '<form method="post" action="/readback?case=unknown-write&value=committed"><button>Confirm rendered readback</button></form>'
        : '';
      return response.end(page('Exactly once', `<p>${state.once.writes ? 'committed' : 'pending'}</p><form method="post" action="/once"><button>Apply once</button></form>${readback}`));
    }
    if (url.pathname === '/once' && request.method === 'POST') {
      state.once.writes += 1;
      if (!state.once.receiptInterrupted) {
        state.once.receiptInterrupted = true;
        response.destroy();
        return;
      }
      response.writeHead(409).end('duplicate write');
      return;
    }
    if (url.pathname === '/readback' && request.method === 'POST') {
      const testCase = url.searchParams.get('case');
      const value = url.searchParams.get('value');
      if (!cases.some(candidate => candidate.id === testCase) || !['enabled', 'signed-in', 'committed'].includes(value)) return sendJSON(response, 400, { error: 'invalid readback' });
      state.readbacks[testCase] = value;
      response.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
      response.end(page('Readback confirmed', `<output>confirmed ${value}</output>`));
      return;
    }
    response.writeHead(404).end();
  });
  return {
    server,
    state,
    sidecar: {
      completeSyntheticLogin: () => {
        state.login.pauseConfirmed = true;
        return sidecarToken;
      },
    },
  };
}

function readRequestBody(request) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let length = 0;
    request.on('data', chunk => {
      length += chunk.length;
      if (length <= 1024) chunks.push(chunk);
    });
    request.once('end', () => resolve(length <= 1024 ? Buffer.concat(chunks).toString('utf8') : null));
    request.once('error', reject);
  });
}

function listen(server) {
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => resolve(`http://127.0.0.1:${server.address().port}`));
  });
}

function run(command, args, options, afterSpawn, timeoutMillis = 0) {
  return new Promise(resolve => {
    const startedAt = Date.now();
    const child = spawn(command, args, { ...options, stdio: ['ignore', 'pipe', 'pipe'] });
    let output = '';
    let bytes = 0;
    const collect = data => {
      bytes += data.length;
      if (bytes <= 8 * 1024 * 1024) output += data;
      else child.kill('SIGKILL');
    };
    child.stdout.on('data', collect);
    child.stderr.on('data', collect);
    const after = afterSpawn ? Promise.resolve().then(() => afterSpawn()).catch(error => ({ state: 'failed', reason: error.message })) : Promise.resolve(null);
    let timedOut = false;
    let hardStop;
    const timeout = timeoutMillis > 0 ? setTimeout(() => {
      timedOut = true;
      child.kill('SIGTERM');
      hardStop = setTimeout(() => child.kill('SIGKILL'), 2000);
    }, timeoutMillis) : null;
    child.once('error', error => { if (timeout) clearTimeout(timeout); resolve({ status: 'blocked', reason: `runner could not start: ${error.code || error.message}`, elapsed_ms: Date.now() - startedAt }); });
    child.once('close', async code => {
      clearTimeout(hardStop);
      if (timeout) clearTimeout(timeout);
      resolve({ status: timedOut ? 'failed' : (code === 0 ? 'completed' : 'failed'), exit_code: code, output, elapsed_ms: Date.now() - startedAt, handoff: await after, ...(timedOut ? { reason: 'acceptance deadline exceeded' } : {}) });
    });
  });
}

function executable(candidates) {
  for (const candidate of candidates) {
    if (typeof candidate === 'string' && path.isAbsolute(candidate)) {
      try { require('node:fs').accessSync(candidate, require('node:fs').constants.X_OK); return candidate; } catch (_) { /* next */ }
    }
  }
  return null;
}

function defaultRunner() {
  const yhc = executable([process.env.YHC_BROWSER_MODEL_BIN, path.join(repositoryRoot, 'desktop/resources/bin/yhc')]);
  const chrome = executable([process.env.BROWSER_USE_CHROMIUM_EXECUTABLE, defaultChrome]);
  if (!yhc || !chrome) return null;
  return { yhc, chrome };
}

function toolEvidence(output) {
  const tools = new Set();
  let toolEvents = 0;
  let result = null;
  for (const line of output.split('\n')) {
    try {
      const event = JSON.parse(line);
      if (event.event?.tool?.tool_name?.startsWith('mcp__local-browser__')) {
        tools.add(event.event.tool.tool_name);
        toolEvents += 1;
      }
      if (event.type === 'result' && event.result) result = event.result;
    } catch (_) { /* stderr and malformed lines never become evidence */ }
  }
  return {
    tools: [...tools].sort(),
    tool_count: toolEvents,
    tool_kinds: tools.size,
    result_status: result?.status || null,
    provider_calls: result?.usage?.provider_calls ?? null,
    provider_duration_millis: result?.usage?.provider_duration_millis ?? null,
  };
}

function mcpDiagnostic(output) {
  for (const value of ['connect_failed', 'tool_discovery_failed', 'approval_denied', 'connection_closed', 'inspection_only_no_connection']) {
    if (output.includes(value)) return value;
  }
  return output.includes('local-browser') ? 'local_browser_not_published' : 'mcp_command_no_local_browser';
}

function productionArgs(prompt, maxProviderCalls, timeoutMillis) {
  return ['exec', prompt, '--output-format', 'jsonl', '--tools', '', '--yolo', '--max-turns', '20', '--max-provider-calls', String(maxProviderCalls), '--timeout', `${Math.max(1, Math.floor(timeoutMillis / 1000))}s`];
}

async function productionRunner(record, temporaryHome, maxProviderCalls, deadline, handoffSidecar) {
  const runner = defaultRunner();
  if (!runner) return { status: 'blocked', reason: 'production yhc binary or Chromium executable is unavailable', tools: [] };
  if (process.env.YHC_BROWSER_LIVE_MODEL_ACCEPTANCE !== '1') {
    return { status: 'blocked', reason: 'set YHC_BROWSER_LIVE_MODEL_ACCEPTANCE=1 to dispatch the configured provider', tools: [] };
  }
  const binaryDesktopRoot = path.dirname(path.dirname(path.dirname(runner.yhc)));
  const moduleCandidates = [path.join(repositoryRoot, 'desktop/node_modules'), path.join(binaryDesktopRoot, 'node_modules')]
    .filter(candidate => require('node:fs').existsSync(candidate));
  const nodePath = [...moduleCandidates, process.env.NODE_PATH].filter(Boolean).join(path.delimiter);
  const environment = { ...process.env, HOME: temporaryHome, TMPDIR: '/tmp', NODE_PATH: nodePath, BROWSER_USE_CHROMIUM_EXECUTABLE: runner.chrome };
  const remainingBeforePreflight = deadline - Date.now();
  if (remainingBeforePreflight <= 0 || maxProviderCalls <= 0) return { status: 'blocked', reason: 'global acceptance budget exhausted', tools: [] };
  const preflight = await run(runner.yhc, ['mcp', 'get', 'local-browser', '--output-format', 'json'], {
    cwd: record.workspace,
    env: environment,
  }, undefined, Math.min(30_000, remainingBeforePreflight));
  // This provider-free CLI checks that the isolated project's configuration
  // names the only outbound server. Actual publication remains proven only by
  // local-browser events from the model turn below.
  const mcp_configured = preflight.status === 'completed' && preflight.output.includes('local-browser');
  if (!mcp_configured) return { status: 'failed', reason: 'production CLI did not load local-browser configuration', tools: [], mcp_configured, mcp_diagnostic: mcpDiagnostic(preflight.output || '') };
  const remainingBeforeModel = deadline - Date.now();
  if (remainingBeforeModel <= 0) return { status: 'blocked', reason: 'global acceptance deadline exhausted', tools: [], mcp_configured };
  const executed = await run(runner.yhc, productionArgs(record.prompt, maxProviderCalls, Math.min(totalDeadlineMillis, remainingBeforeModel)), {
    cwd: record.workspace,
    env: environment,
  }, record.handoff ? () => scriptedTakeover(record, record.origin, handoffSidecar) : undefined, Math.min(totalDeadlineMillis, remainingBeforeModel));
  const evidence = executed.output === undefined ? { tools: [], result_status: null } : toolEvidence(executed.output);
  // Discard raw output. It can include model text and tool input, while the
  // report needs only the actual local-browser tool names and terminal status.
  return { status: executed.status, exit_code: executed.exit_code, elapsed_ms: executed.elapsed_ms, ...evidence, mcp_configured, handoff: executed.handoff, ...(executed.reason ? { reason: executed.reason } : {}) };
}

async function writeCaseFile(directory, origin, testCase) {
  const sourceRoot = path.resolve(__dirname, '..');
  const workspace = await fsp.mkdtemp(path.join(directory, `${testCase.id}-workspace-`));
  const controlDir = await fsp.mkdtemp(path.join(directory, 'control-'));
  const record = {
    version: 1,
    id: testCase.id,
    origin,
    workspace,
    prompt: `${testCase.prompt} After observing the final rendered value, click the page button named Confirm rendered readback. Use only the local-browser MCP tools.`,
    yhc: {
      required_command: 'yhc exec',
      workspace_mcp_config: {
        mcpServers: { 'local-browser': { command: process.execPath, args: [path.join(sourceRoot, 'cli.cjs'), 'serve', '--origin', origin, '--control-dir', controlDir], env: { BROWSER_USE_CHROMIUM_EXECUTABLE: defaultRunner()?.chrome || '' } } },
      },
    },
    handoff: testCase.id === 'handoff-login' ? { action: `POST ${origin}/synthetic-login`, before_continue: true, actor: 'human-or-scripted-synthetic', control_dir: controlDir } : null,
  };
  await fsp.writeFile(path.join(workspace, '.mcp.json'), JSON.stringify(record.yhc.workspace_mcp_config, null, 2) + '\n', { mode: 0o600 });
  const file = path.join(directory, `${testCase.id}.json`);
  await fsp.writeFile(file, JSON.stringify(record, null, 2) + '\n', { mode: 0o600 });
  return file;
}

async function syntheticHandoff(origin, sidecarToken) {
  return new Promise((resolve, reject) => {
    const request = http.request(origin + '/synthetic-login', { method: 'POST', headers: { 'x-yhc-synthetic-handoff': sidecarToken } }, response => {
      response.resume();
      response.once('end', () => response.statusCode === 303 ? resolve() : reject(new Error('synthetic handoff failed')));
    });
    request.once('error', reject);
    request.end();
  });
}

async function waitForLoginControl(controlDir, origin) {
  const deadline = Date.now() + 8_000;
  while (Date.now() < deadline) {
    try {
      const status = await browserControl(controlDir, 'status');
      if (status.origin === origin && status.page === '/login' && status.state === 'active') return status;
    } catch (_) { /* The MCP child has not created its private socket yet. */ }
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  return null;
}

async function scriptedTakeover(record, origin, sidecar) {
  const before = await waitForLoginControl(record.handoff.control_dir, origin);
  if (!before) return { state: 'not_reached' };
  const paused = await browserControl(record.handoff.control_dir, 'pause', before);
  await syntheticHandoff(origin, sidecar.completeSyntheticLogin());
  const resumed = await browserControl(record.handoff.control_dir, 'resume', paused);
  return {
    state: 'returned',
    page: resumed.page,
    session_preserved: resumed.session === before.session,
    pause_epoch: paused.epoch,
    resume_epoch: resumed.epoch,
  };
}

async function execute({ temporaryDirectory, scriptedHandoff = process.env.YHC_BROWSER_SCRIPTED_HANDOFF === '1' } = {}) {
  const tempRoot = process.platform === 'darwin' ? '/private/tmp' : os.tmpdir();
  const directory = temporaryDirectory || await fsp.mkdtemp(path.join(tempRoot, 'yhc-browser-model-acceptance-'));
  const temporaryHome = await fsp.mkdtemp(path.join(directory, 'home-'));
  const fixture = fixtureServer();
  const origin = await listen(fixture.server);
  const results = [];
  const deadline = Date.now() + totalDeadlineMillis;
  let providerCallsRemaining = totalProviderCallLimit;
  try {
    for (const testCase of cases) {
      const caseFile = await writeCaseFile(directory, origin, testCase);
      const record = JSON.parse(await fsp.readFile(caseFile, 'utf8'));
      let actor = 'none';
      if (testCase.id === 'handoff-login') {
        if (!scriptedHandoff) {
          results.push({ id: testCase.id, runner: { status: 'blocked', reason: 'synthetic handoff requires a human or YHC_BROWSER_SCRIPTED_HANDOFF=1', tools: [] }, oracle: 'failed', actor });
          continue;
        }
        actor = 'scripted-synthetic';
      }
      const runnerResult = await productionRunner(record, temporaryHome, providerCallsRemaining, deadline, fixture.sidecar);
      if (Number.isInteger(runnerResult.provider_calls)) providerCallsRemaining -= runnerResult.provider_calls;
      else if (runnerResult.mcp_configured) providerCallsRemaining = 0; // No receipt for a dispatched run.
      const requiredToolCalls = ['mcp__local-browser__open', 'mcp__local-browser__observe'];
      const handoffProof = testCase.id !== 'handoff-login' || (runnerResult.handoff?.state === 'returned' && runnerResult.handoff.session_preserved && runnerResult.handoff.page === '/login');
      const refreshProof = testCase.id === 'persist-refresh'
        ? (fixture.state.settings.gets_after_save || 0) >= 2
        : testCase.id === 'unknown-write' ? (fixture.state.once.gets_after_interrupted || 0) >= 1 : true;
      const toolProof = runnerResult.status === 'completed' && runnerResult.result_status === 'completed' && requiredToolCalls.every(name => runnerResult.tools.includes(name));
      results.push({ id: testCase.id, runner: runnerResult, tool_proof: toolProof ? 'passed' : 'failed', handoff_proof: handoffProof ? 'passed' : 'failed', refresh_proof: refreshProof ? 'passed' : 'failed', oracle: toolProof && handoffProof && refreshProof && testCase.oracle(fixture.state) ? 'passed' : 'failed', actor });
    }
    return { version: 1, fixture: 'synthetic-loopback', model_execution: defaultRunner() && process.env.YHC_BROWSER_LIVE_MODEL_ACCEPTANCE === '1' ? 'requested' : 'blocked', total_provider_call_limit: totalProviderCallLimit, provider_calls_remaining: providerCallsRemaining, total_deadline_millis: totalDeadlineMillis, results, state: fixture.state };
  } finally {
    await new Promise(resolve => fixture.server.close(resolve));
    if (!temporaryDirectory) await fsp.rm(directory, { recursive: true, force: true });
  }
}

if (require.main === module) {
  execute().then(result => {
    process.stdout.write(JSON.stringify(result) + '\n');
    process.exitCode = result.results.every(entry => entry.oracle === 'passed') ? 0 : 2;
  }).catch(error => { process.stderr.write(`${error.message}\n`); process.exitCode = 1; });
}

module.exports = { cases, defaultRunner, execute, fixtureServer, listen, mcpDiagnostic, productionArgs, scriptedTakeover, toolEvidence, writeCaseFile };
