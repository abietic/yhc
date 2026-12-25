'use strict';

// This acceptance harness creates every browser and provider input itself.  It
// never opens, enumerates, or modifies the operator's Chrome profile.
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fsp = require('node:fs/promises');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { spawn } = require('node:child_process');

async function openCapability(main, panel) {
  if (!await panel.isVisible()) await main.locator('#tools-toggle').click();
  await panel.locator('summary').click();
}

const marker = 'YHC-HANDOFF-MARKER';

function sleep(milliseconds) {
  return new Promise(resolve => setTimeout(resolve, milliseconds));
}

async function until(check, description, timeout = 45_000, signal) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (signal?.aborted) throw signal.reason || new Error('acceptance cancelled');
    const value = await check();
    if (value) return value;
    await sleep(100);
  }
  throw new Error(`timed out waiting for ${description}`);
}

function toolName(tool) {
  return tool?.name || tool?.function?.name || '';
}

function tool(tools, suffix) {
  return tools.find(value => toolName(value).endsWith(`__${suffix}`) || toolName(value) === suffix);
}

function tabIndexes(output, firstURL, secondURL) {
  // The provider may receive MCP text inside a JSON content block, where
  // newline separators are escaped. Match the tab entries themselves.
  const rows = [...output.matchAll(/- (\d+): (?:\(current\) )?\[[^\]]*\]\((https?:\/\/[^\s)]+)\)/g)];
  const indexFor = url => {
    const row = rows.find(candidate => candidate[2] === url);
    assert.ok(row, `browser_tabs list did not include ${url}`);
    return Number(row[1]);
  };
  return { first: indexFor(firstURL), second: indexFor(secondURL) };
}

function outputFor(input, callID) {
  const outputs = (Array.isArray(input) ? input : []).filter(item => item.type === 'function_call_output' && item.call_id === callID);
  assert.equal(outputs.length, 1, `expected one output for ${callID}`);
  return typeof outputs[0].output === 'string' ? outputs[0].output : JSON.stringify(outputs[0].output);
}

function call(name, callID, argumentsJSON = '{}') {
  return { id: callID, type: 'function_call', call_id: callID, name, arguments: argumentsJSON };
}

function message(text) {
  return { id: `message-${Date.now()}`, type: 'message', role: 'assistant', content: [{ type: 'output_text', text }] };
}

function sendResponse(response, item, sequence) {
  item.status = 'completed';
  response.writeHead(200, { 'content-type': 'text/event-stream' });
  const event = (type, fields) => `event: ${type}\ndata: ${JSON.stringify({ type, sequence_number: sequence.value++, ...fields })}\n\n`;
  if (item.type === 'function_call') {
    response.write(event('response.output_item.added', { output_index: 0, item: { ...item, arguments: '', status: 'in_progress' } }));
    response.write(event('response.function_call_arguments.delta', { item_id: item.id, output_index: 0, delta: item.arguments }));
    response.write(event('response.function_call_arguments.done', { item_id: item.id, output_index: 0, arguments: item.arguments }));
  } else {
    response.write(event('response.output_item.added', { output_index: 0, item: { ...item, content: [], status: 'in_progress' } }));
    response.write(event('response.output_text.delta', { item_id: item.id, output_index: 0, content_index: 0, delta: item.content[0].text }));
  }
  response.end(event('response.output_item.done', { output_index: 0, item }) + event('response.completed', {
    response: { id: `fixture-${sequence.value}`, object: 'response', status: 'completed', output: [item], usage: {} },
  }));
}

function clickArguments(click, reference) {
  const schema = click.parameters || click.input_schema || click.function?.parameters || {};
  const properties = schema.properties || {};
  assert.ok(properties.ref || properties.target, 'browser_click lacks a target reference');
  const args = properties.ref ? { ref: reference } : { target: reference };
  if (properties.element) args.element = 'Agent action';
  return JSON.stringify(args);
}

function fixtureServer(state) {
  const sequence = { value: 0 };
  return http.createServer(async (request, response) => {
    try {
      const url = new URL(request.url, 'http://127.0.0.1');
      if (url.pathname === '/first' || url.pathname === '/second') {
        state.pageVisited = true;
        const second = url.pathname === '/second';
        const title = second ? 'YHC packaged handoff B' : 'YHC packaged handoff A';
        response.setHeader('content-type', 'text/html; charset=utf-8');
        response.end(`<!doctype html><title>${title}</title>
          <style>body{background:${second ? '#b8d6f2' : '#b6e6c0'};font:24px system-ui;margin:48px}button,input{font:inherit;padding:10px}</style>
          <h1>${title}</h1><p>Fixed marker: ${marker}</p>
          <label>Manual marker <input id=human></label><button id=save>Save manual change</button>
          <button id=agent>Agent action</button><pre id=result></pre>
          <script>
          const result=document.querySelector('#result');
          save.onclick=async()=>{const r=await fetch('/human',{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({text:human.value})});result.textContent=r.ok?'MANUAL CHANGE COMPLETE':'manual blocked'};
          agent.onclick=async()=>{const r=await fetch('/agent-action',{method:'POST'});if(r.ok)document.body.style.background='#daaadf';result.textContent=r.ok?'AGENT ACTION COMPLETE':'agent blocked'};
          </script>`);
        return;
      }
      if (url.pathname === '/human' && request.method === 'POST') {
        let input = '';
        for await (const chunk of request) input += chunk;
        if (state.phase !== 'paused' || JSON.parse(input || '{}').text !== marker) return response.writeHead(409).end();
        state.manualComplete = true;
        return response.writeHead(204).end();
      }
      if (url.pathname === '/agent-action' && request.method === 'POST') {
        state.clickRequests++;
        if (state.phase !== 'returned' || state.agentClicks !== 0) return response.writeHead(409).end();
        state.agentClicks++;
        state.mark?.('click');
        return response.writeHead(204).end();
      }
      if (url.pathname !== '/v1/responses' || request.method !== 'POST') return response.writeHead(404).end();
      let body = '';
      for await (const chunk of request) body += chunk;
      const requestBody = JSON.parse(body || '{}');
      const tabs = tool(requestBody.tools || [], 'browser_tabs');
      const snapshot = tool(requestBody.tools || [], 'browser_snapshot');
      const click = tool(requestBody.tools || [], 'browser_click');
      if (!tabs || !snapshot || !click) return sendResponse(response, message('Local handoff acceptance helper.'), sequence);
      state.tools = requestBody.tools.map(toolName).filter(Boolean);
      const tabsName = toolName(tabs);
      const snapshotName = toolName(snapshot);
      const clickName = toolName(click);
      if (state.flow === 'first-request') {
        state.flow = 'first-output';
        return sendResponse(response, call(tabsName, 'list-tabs', '{"action":"list"}'), sequence);
      }
      if (state.flow === 'first-output') {
        const indexes = tabIndexes(outputFor(requestBody.input, 'list-tabs'), state.firstURL, state.secondURL);
        state.firstIndex = indexes.first;
        state.secondIndex = indexes.second;
        state.flow = 'first-select-output';
        return sendResponse(response, call(tabsName, 'select-first', JSON.stringify({ action: 'select', index: indexes.first })), sequence);
      }
      if (state.flow === 'first-select-output') {
        outputFor(requestBody.input, 'select-first');
        state.firstSelected = true;
        state.flow = 'first-selected';
        return sendResponse(response, message('The first approved test tab is selected.'), sequence);
      }
      if (state.flow === 'first-selected') {
        state.flow = 'second-select-output';
        return sendResponse(response, call(tabsName, 'select-second', JSON.stringify({ action: 'select', index: state.secondIndex })), sequence);
      }
      if (state.flow === 'second-select-output') {
        outputFor(requestBody.input, 'select-second');
        state.secondSelected = true;
        state.flow = 'selection-complete';
        return sendResponse(response, message('Both approved test tabs were selected in order.'), sequence);
      }
      if (state.flow === 'selection-complete') {
        state.flow = 'first-snapshot-output';
        return sendResponse(response, call(snapshotName, 'first-snapshot'), sequence);
      }
      if (state.flow === 'first-snapshot-output') {
        assert.match(outputFor(requestBody.input, 'first-snapshot'), /YHC packaged handoff B/);
        state.snapshots++;
        state.flow = 'paused-probe-request';
        return sendResponse(response, message('Initial page observed.'), sequence);
      }
      if (state.flow === 'paused-probe-request') {
        state.flow = 'paused-probe-output';
        return sendResponse(response, call(snapshotName, 'paused-snapshot'), sequence);
      }
      if (state.flow === 'paused-probe-output') {
        assert.match(outputFor(requestBody.input, 'paused-snapshot'), /manual control is active/i);
        state.pausedRejected = true;
        state.flow = 'returned-request';
        return sendResponse(response, message('Paused browser request was rejected.'), sequence);
      }
      if (state.flow === 'returned-request') {
        state.flow = 'returned-snapshot-output';
        return sendResponse(response, call(snapshotName, 'returned-snapshot'), sequence);
      }
      if (state.flow === 'returned-snapshot-output') {
        const output = outputFor(requestBody.input, 'returned-snapshot').replaceAll('\\"', '"');
        assert.match(output, /MANUAL CHANGE COMPLETE/);
        const match = output.match(/button "Agent action" \[ref=([^\]]+)\]/);
        assert.ok(match, 'a fresh snapshot must contain the agent action reference');
        state.snapshots++;
        state.mark?.('clickRequested');
        state.flow = 'returned-click-output';
        return sendResponse(response, call(clickName, 'returned-click', clickArguments(click, match[1])), sequence);
      }
      if (state.flow === 'returned-click-output') {
        const output = outputFor(requestBody.input, 'returned-click');
        state.mark?.('clickOutput');
        if (/^### Error\b/m.test(output)) state.mark?.('toolError');
        if (/TimeoutError|Timeout \d+ms exceeded/i.test(output)) state.mark?.('toolTimeout');
        // MCP can finish before the button's asynchronous POST. Hold this
        // response until the second page has applied the result. The outer
        // 45 s guard still covers the entire snapshot/click/readback turn.
        state.flow = 'awaiting-action';
        await state.waitForAction();
        state.mark?.('actionComplete');
        assert.equal(state.agentClicks, 1, 'the fixture accepts one agent action');
        assert.equal(state.clickRequests, 1, 'the fixture receives only one action request');
        state.flow = 'final-snapshot-output';
        return sendResponse(response, call(snapshotName, 'final-snapshot'), sequence);
      }
      if (state.flow === 'final-snapshot-output') {
        assert.match(outputFor(requestBody.input, 'final-snapshot'), /AGENT ACTION COMPLETE/);
        state.snapshots++;
        state.mark?.('readback');
        state.flow = 'complete';
        return sendResponse(response, message('Handoff completed.'), sequence);
      }
      throw new Error(`unexpected provider flow ${state.flow}`);
    } catch (error) {
      state.serverError = error;
      if (!response.headersSent) response.writeHead(500);
      response.end('fixture error');
    }
  });
}

async function closeAll(cleanup) {
  const results = await Promise.allSettled(cleanup.map(action => Promise.resolve().then(action)));
  const failures = results.filter(result => result.status === 'rejected');
  if (failures.length) throw new AggregateError(failures.map(result => result.reason), 'acceptance cleanup failed');
}

async function stopDesktop(app) {
  if (!app) return;
  const child = app.process();
  const timeout = setTimeout(() => { if (child.exitCode === null && !child.signalCode) child.kill('SIGKILL'); }, 5000);
  try { await app.close(); } finally { clearTimeout(timeout); }
}

function stopEditor(child) {
  if (!child || child.exitCode !== null || child.signalCode) return Promise.resolve();
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => child.kill('SIGKILL'), 2_000);
    child.once('error', reject);
    child.once('exit', () => { clearTimeout(timer); resolve(); });
    if (!child.kill('SIGTERM')) reject(new Error('could not stop foreground editor'));
  });
}

function testEnvironment({ home, tmp, shim, profile, chromiumPath, root, providerEnv, npmCache }) {
  return {
    PATH: process.env.PATH || '',
    HOME: home,
    USERPROFILE: home,
    TMPDIR: tmp,
    NODE_OPTIONS: `--require=${shim}`,
    npm_config_node_options: `--require=${shim}`,
    npm_config_offline: 'true',
    npm_config_cache: npmCache || path.join(root, 'npm-cache'),
    YHC_FIXTURE_PROFILE: profile,
    YHC_FIXTURE_BINARY: chromiumPath,
    YHC_FIXTURE_MARKER: path.join(root, 'consent-requested'),
    ...providerEnv,
    PLAYWRIGHT_MCP_EXTENSION_TOKEN: '',
    PLAYWRIGHT_MCP_CDP_ENDPOINT: '',
    PLAYWRIGHT_MCP_CDP_HEADERS: '',
    PLAYWRIGHT_MCP_CONFIG: '',
    PLAYWRIGHT_MCP_EXECUTABLE_PATH: '',
    PLAYWRIGHT_MCP_ISOLATED: '',
    PLAYWRIGHT_MCP_USER_DATA_DIR: '',
  };
}

async function previewColor(panel) {
  return panel.locator('#frame').evaluate(image => {
    if (!image.naturalWidth) return null;
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const context = canvas.getContext('2d');
    context.drawImage(image, 4, 4, 1, 1, 0, 0, 1, 1);
    return [...context.getImageData(0, 0, 1, 1).data];
  });
}

// Run this only against a freshly packaged app and caller-created temporary
// directory.  The supplied editor emits the documented armed/typed/stop files.
async function runHandoff({ executable, watchOnly = false, chromiumPath, extensionPath, editorPath, root, npmCache, signal, liveProvider, evidence, afterHandback }) {
  for (const [name, value] of Object.entries({ executable, chromiumPath, extensionPath, root })) {
    if (typeof value !== 'string' || !path.isAbsolute(value)) throw new Error(`${name} must be an absolute path`);
  }
  const state = { phase: 'starting', pageVisited: false, manualComplete: false, agentClicks: 0, clickRequests: 0, snapshots: 0, pausedRejected: false, tools: [], flow: 'first-request' };
  const home = path.join(root, 'home');
  const data = path.join(root, 'data');
  const profile = path.join(root, 'generated-profile');
  const profileDirectory = path.join(profile, 'Profile 2');
  const project = path.join(root, 'project');
  const tmp = path.join(root, 'tmp');
  await Promise.all([home, data, profileDirectory, project, tmp].map(directory => fsp.mkdir(directory, { recursive: true, mode: 0o700 })));
  await fsp.mkdir(path.join(profileDirectory, 'Extensions', 'mmlmfjhmonkocbjadbfplnigmagldckm'), { recursive: true, mode: 0o700 });

  const shipment = liveProvider ? require('./shipment-fixture.cjs').createShipmentFixture() : null;
  const server = shipment ? shipment.server : fixtureServer(state);
  const pages = shipment ? shipment.pages : [
    {title:'YHC packaged handoff A', path:'/first?opaque=one#first'},
    {title:'YHC packaged handoff B', path:'/second?opaque=two#second'},
  ];
  const { _electron, chromium } = require('playwright-core');
  let app, probe, frameTrace;
  let browser;
  let editor;
  let permissions;
  let permissionError, status;
  const closeServer = () => new Promise((resolve, reject) => server.close(error => error ? reject(error) : resolve()));
  try {
    await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
    const origin = `http://127.0.0.1:${server.address().port}`;
    browser = await chromium.launchPersistentContext(profile, {
      executablePath: chromiumPath,
      env: { HOME: home, TMPDIR:tmp, PATH:process.env.PATH },
      headless: false,
      args: ['--profile-directory=Profile 2', '--remote-debugging-port=0', `--disable-extensions-except=${extensionPath}`, `--load-extension=${extensionPath}`],
      ignoreDefaultArgs: ['--disable-extensions'],
    });
    const first = await browser.newPage();
    const second = await browser.newPage();
    state.firstURL = origin + pages[0].path;
    state.secondURL = origin + pages[1].path;
    await first.goto(state.firstURL);
    await second.goto(state.secondURL);


    // npm passes NODE_OPTIONS to its child; the generated /tmp path is safe
    // even when the checkout lives in a directory containing spaces.
    const shim = path.join(root, 'consent-launch.cjs');
    await fsp.copyFile(path.join(__dirname, 'packaged-handoff-browser-shim.cjs'), shim);
    const providerEnv = liveProvider || {PROV:'openai', PROV_MODEL:'scripted-handoff', PROV_API_KEY:'fixture', PROV_BASE_URL:`${origin}/v1`};
    const environment = testEnvironment({ home, tmp, shim, profile, chromiumPath, root, providerEnv, npmCache });
    app = await _electron.launch({ executablePath: executable, args: [`--user-data-dir=${data}`, '--use-mock-keychain', ...(watchOnly ? ['--watch-only-previews'] : [])], env: environment, timeout: 30_000 });
    const main = await app.firstWindow();
    if (!liveProvider) await require('./preview-observer.cjs').observePreviews(app);
    main.setDefaultTimeout(30_000);
    await app.evaluate(({ dialog }, values) => { dialog.showOpenDialog = async (_window, options) => options?.title?.includes('Chrome profile') ? { canceled: false, filePaths: [values.profileDirectory] } : { canceled: false, filePaths: [values.project] }; }, { profileDirectory, project });
    await main.locator('#new-session').click();
    if (!await main.locator('#browser-capability').evaluate(panel => panel.open)) {
      await openCapability(main, main.locator('#browser-capability'));
    }
    await main.locator('#chat-browser').waitFor();
    const sessionID = await main.evaluate(async () => (await window.yhcDesktop.api('listSessions')).sessions[0].id);
    await main.locator('#chat-browser-chrome').click();
    state.phase = 'consent-pending';
    const consent = await until(() => browser.pages().find(page => page.url().startsWith('chrome-extension://') && page.url().includes('connect')), 'extension consent', 30_000, signal);
    await consent.getByText(pages[0].title, { exact: true }).click();
    await consent.getByText(pages[1].title, { exact: true }).click();
    assert.match(await consent.locator('body').innerText(), /2 tabs selected/);
    await consent.getByRole('button', { name: 'Allow', exact: true }).click().catch(error => { if (!String(error.message).includes('has been closed')) throw error; });
    status = () => main.evaluate(id => window.yhcDesktop.chatBrowser('status', id), sessionID);
    const initial = await until(async () => { const value = await status(); return value.state === 'ready' && value.origin && value; }, 'Chrome connection', 30_000, signal);
    assert.equal(initial.origin, origin);
    assert.ok(fs.existsSync(path.join(root, 'consent-requested')), 'fixture Chrome spawn was not pinned to the generated profile');
    const binding = { id: initial.id, session: initial.session, epoch: initial.epoch };
    const panel = () => until(() => app.windows().find(window => window.url().endsWith('/floating-preview/index.html')), 'floating preview', 15_000, signal);
    const watch = async (target, index) => {
      const trace = await require('./preview-observer.cjs').traceFor(app);
      assert.equal(trace.windows.length, index);
      assert.equal(trace.watchRequests, index);
      await main.evaluate(([id, tab]) => window.yhcDesktop.chatBrowser('watch', id, tab), [sessionID, target.id]);
    };
    if (watchOnly) await watch(initial, 0);
    const floating = await panel();
    await floating.locator('#frame.ready').waitFor();

    permissions = setInterval(async () => {
      try {
        const denied = await main.evaluate(() => {
          const allow = [...document.querySelectorAll('button')].find(button => button.textContent.trim() === 'Allow once' && button.getClientRects().length && !button.disabled);
          if (!allow) return '';
          const title = document.querySelector('#interaction-title')?.textContent || '';
          if (!/(?:^|__)browser_(?:tabs|snapshot|click)$/.test(title.trim())) return 'unexpected tool permission';
          allow.click();
          return '';
        });
        if (denied) permissionError = new Error(denied);
      } catch (error) { permissionError = error; }
    }, 150);
    const guarded = (check, description, timeout = 45_000) => until(async () => {
      if (state.serverError) throw state.serverError;
      if (permissionError) throw permissionError;
      return check();
    }, description, timeout, signal);
    if (shipment) {
      const {runSelection} = require('./live-tab-selection.cjs');
      await runSelection({main, floating, sessionID, shipment, initial, origin, guarded, evidence});
      await main.evaluate(([id, browserID]) => window.yhcDesktop.chatBrowser('disconnect', id, browserID), [sessionID, binding.id]);
      assert.equal((await status()).state, 'none');
      return evidence;
    }
    const start = async prompt => {
      const turnID = crypto.randomUUID();
      await guarded(async () => {
        try {
          await main.evaluate(([id, text, clientTurnID]) => window.yhcDesktop.api('startTurn', { sessionID: id, prompt: text, clientTurnID }), [sessionID, prompt, turnID]);
          return true;
        } catch (error) {
          if (/active turn/i.test(String(error))) return false;
          throw error;
        }
      }, 'previous active turn to settle');
    };
    const expectedTarget = page => 'Signed-in Chrome · ' + origin + page;
    await start('List approved tabs, then select the first test tab. Do not snapshot or click.');
    await guarded(() => state.flow === 'first-selected', 'first test tab selection');
    await guarded(async () => (await main.locator('#chat-browser-detail').innerText()).includes(`${origin}/first`), 'workbench target A');
    await guarded(async () => (await floating.locator('#target').innerText()) === expectedTarget('/first'), 'preview target A');
    await start('Select the second approved test tab. Do not snapshot or click.');
    await guarded(() => state.flow === 'selection-complete', 'second test tab selection');
    await guarded(async () => (await main.locator('#chat-browser-detail').innerText()).includes(`${origin}/second`), 'workbench target B');
    await guarded(async () => (await floating.locator('#target').innerText()) === expectedTarget('/second'), 'preview target B');
    assert.ok(!(await main.locator('#chat-browser-detail').innerText()).includes('?opaque='));
    assert.ok(!(await floating.locator('#target').innerText()).includes('#'));
    const before = await previewColor(floating);
    assert.ok(before && before[2] > before[0], 'preview did not switch to the blue second tab');
    await start('Use browser_snapshot once and report the local page. Do not click.');
    await guarded(() => state.flow === 'paused-probe-request', 'initial snapshot');
    await main.locator('#chat-browser-control').click();
    const paused = await guarded(async () => { const value = await status(); return value.state === 'paused' && value; }, 'paused handoff');
    assert.ok(paused.epoch > binding.epoch);
    const viaCurrent = await main.evaluate(id=>window.yhcDesktop.browserUse('status',id),sessionID);
    assert.equal(viaCurrent.id,initial.id);
    assert.equal(viaCurrent.epoch,paused.epoch);
    await assert.rejects(
      main.evaluate(([id,value]) => window.yhcDesktop.chatBrowser('resume',id,value), [sessionID,binding]),
      error => /Refresh the selected Chrome tab before changing control\.$/.test(error.message.split('\n', 1)[0])
    );
    assert.equal((await status()).state,'paused');
    state.phase = 'paused';
    await start('Attempt browser_snapshot once while paused.');
    await guarded(() => state.pausedRejected, 'paused tool rejection');
    await second.locator('#human').fill(marker);
    await second.locator('#save').click();
    await guarded(() => state.manualComplete, 'manual marker');
    await main.locator('#chat-browser-control').click();
    const returned = await guarded(async () => { const value = await status(); return value.state === 'ready' && value; }, 'returned handoff');
    assert.ok(returned.epoch > paused.epoch);
    state.phase = 'returned';
    if (watchOnly) await watch(returned, 1);
    const resumed = await panel();
    await resumed.locator('#frame.ready').waitFor();
    const passive = await app.evaluate(({ BrowserWindow }) => {
      const window = BrowserWindow.getAllWindows().find(candidate => candidate.webContents.getURL().endsWith('/floating-preview/index.html'));
      return [window.isAlwaysOnTop(), window.isVisible(), window.isFocusable(), window.isFocused()];
    });
    assert.deepEqual(passive, [true, true, false, false]);
    probe = await require('./handoff-trace.cjs').observeHandoff(app, second, resumed, returned, state);
    state.waitForAction = () => second.locator('#result').filter({hasText:/^AGENT ACTION COMPLETE$/})
      .waitFor({state:'attached', timeout:45_000});
    editor = spawn(editorPath, [root], {stdio:'ignore', env:{HOME:home, TMPDIR:tmp, PATH:process.env.PATH}});
    await guarded(() => fs.existsSync(path.join(root, 'armed')), 'foreground editor');
    await start('Use browser_snapshot, click Agent action once, then browser_snapshot.');
    await guarded(() => state.flow === 'complete', 'fresh snapshot, one click, and readback');
    assert.equal(state.clickRequests, 1, 'every click request, including rejected duplicates, is counted');
    const after = await until(async () => {
      const color = await previewColor(resumed);
      probe.sample(color);
      if (evidence) evidence.lastColor = color;
      return color && color[0] > color[1] && color[2] > color[1] ? color : null;
    }, 'purple post-action preview', 12_000, signal);
    frameTrace = await probe.finish();
    await guarded(() => fs.existsSync(path.join(root, 'typed')), 'at least ten foreground keys');
    await fsp.writeFile(path.join(root, 'stop'), '');
    await guarded(() => fs.existsSync(path.join(root, 'focus.json')), 'foreground typing evidence');
    const focus = JSON.parse(await fsp.readFile(path.join(root, 'focus.json'), 'utf8'));
    assert.ok(focus.keysReceived >= 10 && focus.keysReceived === focus.keysSent && focus.outside === 0 && focus.allExpected, 'foreground editor remained authoritative');

    afterHandback?.();

    // The connection outlives a page. Neither surface may keep displaying
    // the previous web target when the current tab has no web document.
    await second.goto('about:blank');
    await guarded(async () => (await main.locator('#chat-browser-detail').innerText()).includes('Current shared tab is unavailable') &&
      (await resumed.locator('#target').innerText()) === 'Waiting for preview', 'clear both target labels');
    await second.goto(state.secondURL);
    await guarded(async () => (await resumed.locator('#target').innerText()) === expectedTarget('/second'), 'restored web target');
    await main.locator('#chat-browser-control').click();
    const takeover = await guarded(async () => {
      const value = await status();
      return value.state === 'paused' && value;
    }, 'second takeover');
    frameTrace.closedTab = {pausedEpoch:takeover.epoch};
    await first.goto(state.secondURL);
    assert.equal(first.url(),second.url());
    await second.close();
    assert.equal(first.url(),state.secondURL);
    await main.locator('#chat-browser-control').click();
    await guarded(async () => (await main.locator('#chat-browser-detail').innerText()).includes('Restore ' + origin + '/second, then Return control'),
      'recovery label for the closed original tab');
    const rejected = await status();
    Object.assign(frameTrace.closedTab, {state:rejected.state, epoch:rejected.epoch});
    assert.equal(rejected.state, 'paused', 'closing the original tab must keep the agent paused');

    await main.evaluate(([id, browserID]) => window.yhcDesktop.chatBrowser('disconnect', id, browserID), [sessionID, binding.id]);
    assert.equal((await status()).state, 'none');
    await guarded(() => resumed.isClosed(), 'preview close after disconnect');
    const trace = await require('./preview-observer.cjs').traceFor(app);
    frameTrace.windows = trace.windows;
    let watchTrace;
    if (watchOnly) {
      watchTrace = trace;
      assert.equal(watchTrace.watchRequests, 2);
      assert.equal(watchTrace.unattributedRequest, undefined);
      assert.deepEqual(watchTrace.windows.map(row => row.action), ['watch','watch']);
      assert.ok(watchTrace.windows.every(row => row.kind === 'chrome' && row.replies > 0 &&
        !row.focused && !row.late && !row.replyAfterClose && row.lastRequest <= row.closed));
    }
    return {localhostOnly:true, profileType:'generated', model:'scripted-localhost', watchTrace, frameTrace,
      firstTabSelected:state.firstSelected, secondTabSelected:state.secondSelected, clearedTarget:true, closedTabHandbackRejected:true, identicalURL:true, crossClientStaleEpochRejected:true,
      selectedActionClicks:state.agentClicks, clickRequests:state.clickRequests, snapshots:state.snapshots,
      pausedToolRejected:state.pausedRejected, manualMarkerAccepted:state.manualComplete, disconnected:true,
      foregroundTyping:focus, passive, selectedFrame:{before, after}};
  } catch (error) {
    if (!liveProvider && evidence && app) {
      evidence.frameTrace = frameTrace ?? await probe?.finish();
      if (frameTrace?.closedTab && !frameTrace.closedTab.state) {
        const value = await status().catch(() => null);
        if (value) Object.assign(frameTrace.closedTab, {state:value.state, epoch:value.epoch});
      }
      evidence.clickRequests = state.clickRequests;
      evidence.snapshots = state.snapshots;
      const trace = await require('./preview-observer.cjs').traceFor(app).catch(() => null);
      if (watchOnly) evidence.watchTrace = trace;
      if (evidence.frameTrace) evidence.frameTrace.windows = trace?.windows;
    }
    throw error;
  } finally {
    clearInterval(permissions);
    server.closeAllConnections();
    await closeAll([
      () => stopEditor(editor),
      () => stopDesktop(app),
      () => browser ? browser.close() : Promise.resolve(),
      closeServer,
    ]);
  }
}

module.exports = { fixtureServer, openCapability, runHandoff, call, message, outputFor, sendResponse, tool, toolName };
