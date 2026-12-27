// Exercise the packaged workbench through its actual durable-session and
// review-diff paths. This is deliberately separate from unit fixtures: it
// creates a throwaway Git workspace, uses yhc exec to persist the transcript,
// then launches the packaged Electron host against that same local state.
const assert = require('node:assert/strict');
const { spawn, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const zlib = require('node:zlib');
const { once } = require('node:events');
const { _electron } = require(process.env.PLAYWRIGHT_MODULE_PATH || 'playwright');
const {
  activeTurnFixtureEnvironment,
  makeIsolatedEnvironment,
} = require('./unpacked_lifecycle_smoke.cjs');

const { BACKEND_GRACEFUL_STOP_TIMEOUT_MS, BACKEND_FORCE_EXIT_TIMEOUT_MS } = require('../lifecycle.cjs');
const { checkWorkbenchBounds } = require('./workbench_bounds.cjs');

const MESSAGE_COUNT = 206;
const DIFF_LINES = 1_600;
const FIXTURE_KEY = 'heavy-workbench-fixture-key';
const FIXTURE_MODEL = 'heavy-workbench-fixture-model';

function crc32(value) {
  let crc = 0xffffffff;
  for (const byte of value) {
    crc ^= byte;
    for (let bit = 0; bit < 8; bit += 1) crc = (crc >>> 1) ^ (0xedb88320 & -(crc & 1));
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function pngChunk(kind, value) {
  const type = Buffer.from(kind, 'ascii');
  const length = Buffer.alloc(4);
  const checksum = Buffer.alloc(4);
  length.writeUInt32BE(value.length);
  checksum.writeUInt32BE(crc32(Buffer.concat([type, value])));
  return Buffer.concat([length, type, value, checksum]);
}

function mediumImage() {
  const width = 640;
  const height = 360;
  const row = Buffer.alloc(1 + width * 4, 0);
  for (let column = 0; column < width; column += 1) {
    const offset = 1 + column * 4;
    row[offset] = 38; row[offset + 1] = 119; row[offset + 2] = 183; row[offset + 3] = 255;
  }
  const pixels = Buffer.alloc(row.length * height);
  for (let line = 0; line < height; line += 1) row.copy(pixels, line * row.length);
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width); header.writeUInt32BE(height, 4); header[8] = 8; header[9] = 6;
  return `data:image/png;base64,${Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    pngChunk('IHDR', header), pngChunk('IDAT', zlib.deflateSync(pixels)), pngChunk('IEND', Buffer.alloc(0)),
  ]).toString('base64')}`;
}

const IMAGE = mediumImage();

function usage() {
  throw new Error('usage: heavy_workbench_acceptance.cjs --app PATH --output PATH [--mode LABEL] [--cli PATH] [--selection cross|single] [--require-60fps]');
}

function parseArguments(argv) {
  const values = {};
  for (let index = 0; index < argv.length; index += 1) {
    const flag = argv[index];
    if (flag === '--require-60fps') { values.require60FPS = true; continue; }
    if (!['--selection', '--app', '--output', '--mode', '--cli'].includes(flag) || values[flag.slice(2)] || !argv[index + 1]) usage();
    values[flag.slice(2)] = argv[++index];
  }
  if (!values.app || !values.output || !['cross', 'single'].includes(values.selection || 'cross')) usage();
  return {
    app: path.resolve(values.app), output: path.resolve(values.output),
    selection: values.selection || 'cross', require60FPS: values.require60FPS === true,
    mode: values.mode || 'baseline', cli: values.cli && path.resolve(values.cli),
  };
}

function deadline(promise, milliseconds, label) {
  let timer;
  return Promise.race([
    promise,
    new Promise((_, reject) => { timer = setTimeout(() => reject(new Error(`${label} timed out`)), milliseconds); }),
  ]).finally(() => clearTimeout(timer));
}

async function run(command, args, options = {}) {
  const child = spawn(command, args, { ...options, stdio: ['ignore', 'pipe', 'pipe'] });
  let stdout = '';
  let stderr = '';
  child.stdout.on('data', chunk => { stdout += chunk; });
  child.stderr.on('data', chunk => { stderr += chunk; });
  const timer = setTimeout(() => child.kill('SIGKILL'), 60_000);
  try {
    const [code, signal] = await once(child, 'exit');
    if (code !== 0 || signal) throw new Error(`${path.basename(command)} failed (${code ?? signal}): ${stderr.slice(-1024)}`);
    return stdout;
  } finally { clearTimeout(timer); }
}

function command(command, args, cwd) {
  const child = spawnSync(command, args, { cwd, encoding: 'utf8', timeout: 30_000 });
  if (child.error || child.status !== 0) throw new Error(`${command} ${args[0] || ''} failed`);
}

function layout(app, cli) {
  const macOS = path.dirname(app);
  const contents = path.dirname(macOS);
  if (path.basename(app) !== 'YHC' || path.basename(macOS) !== 'MacOS' || path.basename(contents) !== 'Contents') {
    throw new Error('macOS unpacked YHC executable required');
  }
  const backend = cli || path.join(contents, 'Resources', 'bin', 'yhc');
  if (!fs.existsSync(backend)) throw new Error('full yhc CLI unavailable; pass --cli PATH');
  return { backend };
}

async function closeDesktop(desktop) {
  if (!desktop) return;
  const child = desktop.process();
  if (child.exitCode !== null || child.signalCode !== null) return;
  const exited = once(child, 'exit');
  try {
    // Quit through Electron's host and leave time for its backend stop policy.
    await deadline(desktop.close(), BACKEND_GRACEFUL_STOP_TIMEOUT_MS + BACKEND_FORCE_EXIT_TIMEOUT_MS + 5_000, 'packaged Electron exit');
  } finally {
    if (child.exitCode === null && child.signalCode === null) child.kill('SIGTERM');
    const timer = setTimeout(() => child.kill('SIGKILL'), 3_000);
    try { await exited; } finally { clearTimeout(timer); }
  }
}

function assistantText(turn) {
  const parts = [`History item ${turn}.`];
  if (turn % 6 === 0) parts.push('```js\nconst item = ' + turn + ';\n```');
  if (turn % 10 === 0) parts.push('| Item | Value |\n| --- | --- |\n| ' + turn + ' | ready |');
  if (turn === 1 || turn % 14 === 0) parts.push('![fixture image](' + IMAGE + ')');
  return parts.join('\n\n');
}

function writeEvent(response, event, value) {
  response.write(`event: ${event}\ndata: ${JSON.stringify(value)}\n\n`);
}

function outputItem(id, text, status = 'completed') {
  return { id, type: 'message', role: 'assistant', status,
    content: text ? [{ type: 'output_text', text, annotations: [], logprobs: [] }] : [] };
}

function streamResponse(response, index, slow, barrier, onDelta) {
  const id = `fixture-${index}`;
  const text = slow
    ? `${assistantText(index)}\n\n${'streaming fixture '.repeat(120)}`
    : assistantText(index);
  response.writeHead(200, { 'Cache-Control': 'no-cache', Connection: 'keep-alive', 'Content-Type': 'text/event-stream' });
  writeEvent(response, 'response.output_item.added', { type: 'response.output_item.added', sequence_number: 0, output_index: 0, item: outputItem(id, '', 'in_progress') });
  writeEvent(response, 'response.content_part.added', { type: 'response.content_part.added', sequence_number: 1, item_id: id, output_index: 0, content_index: 0, part: { type: 'output_text', text: '', annotations: [], logprobs: [] } });
  const chunks = slow ? Array.from({ length: 240 }, (_, item) => text.slice(item * Math.ceil(text.length / 240), (item + 1) * Math.ceil(text.length / 240))).filter(Boolean) : [text];
  let sequence = 2;
  const send = () => {
    const delta = chunks.shift();
    if (delta) {
      writeEvent(response, 'response.output_text.delta', { type: 'response.output_text.delta', sequence_number: sequence++, item_id: id, output_index: 0, content_index: 0, delta, logprobs: [] });
      onDelta?.();
      if (slow && sequence === 3) return barrier.then(() => setTimeout(send, 16));
      if (slow) return setTimeout(send, 16);
      return send();
    }
    const item = outputItem(id, text);
    writeEvent(response, 'response.content_part.done', { type: 'response.content_part.done', sequence_number: sequence++, item_id: id, output_index: 0, content_index: 0, part: item.content[0] });
    writeEvent(response, 'response.output_item.done', { type: 'response.output_item.done', sequence_number: sequence++, output_index: 0, item });
    writeEvent(response, 'response.completed', { type: 'response.completed', sequence_number: sequence, response: { id: `response-${index}`, object: 'response', status: 'completed', model: FIXTURE_MODEL, output: [item], usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 } } });
    response.end();
  };
  send();
}

async function startProvider() {
  let calls = 0;
  let activeDeltas = 0;
  let activeResolve;
  const active = new Promise(resolve => { activeResolve = resolve; });
  let releaseStreaming;
  const streamBarrier = new Promise(resolve => { releaseStreaming = resolve; });
  const server = http.createServer((request, response) => {
    if (request.method !== 'POST' || request.url !== '/responses' || request.headers.authorization !== `Bearer ${FIXTURE_KEY}`) {
      response.writeHead(404).end();
      return;
    }
    let body = '';
    request.setEncoding('utf8');
    request.on('data', chunk => { body += chunk; });
    request.on('end', () => {
      let input;
      try { input = JSON.parse(body); } catch { response.writeHead(400).end(); return; }
      if (input.model !== FIXTURE_MODEL || input.stream !== true) { response.writeHead(422).end(); return; }
      calls += 1;
      const encoded = JSON.stringify(input.input || []);
      const slow = encoded.includes('HEAVY_WORKBENCH_ACTIVE_STREAM');
      if (slow) activeResolve();
      streamResponse(response, calls, slow, streamBarrier, slow ? () => { activeDeltas += 1; } : undefined);
    });
  });
  await new Promise((resolve, reject) => server.listen(0, '127.0.0.1', error => error ? reject(error) : resolve()));
  const address = server.address();
  if (!address || typeof address === 'string') throw new Error('fixture provider did not bind loopback');
  return {
    baseURL: `http://127.0.0.1:${address.port}`,
    waitForActive: () => active,
    releaseStreaming: () => releaseStreaming(),
    activeDeltas: () => activeDeltas,
    calls: () => calls,
    close: () => {
      releaseStreaming();
      const closed = new Promise(resolve => server.close(resolve));
      server.closeAllConnections();
      return closed;
    },
  };
}

function makeWorkspace(root) {
  const workspace = path.join(root, 'workspace');
  fs.mkdirSync(workspace, { recursive: true, mode: 0o700 });
  fs.writeFileSync(path.join(workspace, 'large-change.txt'), 'baseline\n');
  command('git', ['init', '-q'], workspace);
  command('git', ['config', 'user.email', 'fixture@yhc.invalid'], workspace);
  command('git', ['config', 'user.name', 'YHC fixture'], workspace);
  command('git', ['add', 'large-change.txt'], workspace);
  command('git', ['commit', '-qm', 'baseline'], workspace);
  fs.appendFileSync(path.join(workspace, 'large-change.txt'), Array.from({ length: DIFF_LINES }, (_, index) => `changed line ${index + 1}`).join('\n') + '\n');
  return workspace;
}

async function seedHistory(backend, environment, workspace) {
  let sessionID = '';
  for (let turn = 0; turn < MESSAGE_COUNT / 2; turn += 1) {
    const args = ['exec', `HEAVY_WORKBENCH_SEED_${turn}`, '--output-format', 'json', '--max-turns', '1', '--tools', ''];
    if (sessionID) args.push('--resume', sessionID);
    const output = await run(backend, args, { cwd: workspace, env: environment });
    const envelope = JSON.parse(output);
    if (envelope.status !== 'completed' || typeof envelope.session_id !== 'string') throw new Error('durable seed did not complete');
    sessionID = envelope.session_id;
  }
  return sessionID;
}

async function measure(page, sessionID, selectionMode) {
  await page.locator('#inspector-toggle').click();
  await page.locator('#review-tab').click();
  await page.waitForFunction(() => document.querySelector('#review-view')?.hidden === false);
  return page.evaluate(async ({ sessionID, messageCount, selectionMode }) => {
    const quantile = (values, ratio) => {
      const sorted = [...values].sort((left, right) => left - right);
      return sorted[Math.min(sorted.length - 1, Math.floor(sorted.length * ratio))] || 0;
    };
    const timeline = document.querySelector('#timeline');
    const diff = document.querySelector('#review-diff');
    if (!timeline || !diff) throw new Error('workbench timeline or diff root unavailable');
    const response = await window.yhcDesktop.api('reviewDiff', { sessionID, ignoreWhitespace: false });
    const snapshot = await window.yhcDesktop.api('snapshot', { sessionID });
    const durableMessages = [];
    let cursor = '';
    for (let index = 0; index < 4; index += 1) {
      const page = await window.yhcDesktop.api('transcriptPage', { sessionID, cursor, limit: 128 });
      if (!Array.isArray(page?.messages)) throw new Error('durable transcript page unavailable');
      durableMessages.unshift(...page.messages);
      if (!page.next_cursor) break;
      cursor = page.next_cursor;
    }
    const sources = Array.isArray(response?.sources) ? response.sources : [];
    const diffLines = sources.reduce((count, source) => count + String(source.diff || '').split('\n').length, 0);
    if (durableMessages.length < messageCount) throw new Error('durable logical history unavailable');
    if (!diff.querySelector('.review-diff-row') || !diff.textContent.includes('changed line')) throw new Error('expanded Changes diff is not visible');
    timeline.scrollTop = 0;
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    const image = timeline.querySelector('img');
    image?.scrollIntoView({ block: 'center' });
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    for (let attempt = 0; image && image.naturalWidth === 0 && attempt < 20; attempt += 1) {
      await new Promise(resolve => setTimeout(resolve, 50));
      await image.decode?.().catch(() => {});
    }
    if (!image || diffLines < 1500) throw new Error('history image or expanded diff unavailable');
    if (image.naturalWidth === 0 || image.naturalHeight === 0) throw new Error('history image did not decode');
    const visit = async (text, fraction) => {
      let node;
      for (let attempt = 0; attempt < 24 && !node; attempt += 1) {
        timeline.scrollTop = Math.max(0, (timeline.scrollHeight - timeline.clientHeight) * fraction);
        await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
        node = [...timeline.querySelectorAll('.message')].find(candidate => candidate.textContent.includes(text));
      }
      if (!node) {
        const visible = [...timeline.querySelectorAll('.message')]
          .map(candidate => /^History item \d+\./.exec(candidate.textContent)?.[0]).filter(Boolean);
        throw new Error(`history target ${text} is not mounted after scrolling: ${JSON.stringify({
          visible: [visible.slice(0, 3), visible.slice(-3)], mounted: timeline.querySelectorAll('.message').length,
          scrollTop: timeline.scrollTop, clientHeight: timeline.clientHeight, scrollHeight: timeline.scrollHeight,
          spacers: [...timeline.querySelectorAll('.timeline-spacer')].map(node => node.style.height),
          loadEarlierHidden: document.querySelector('#load-earlier')?.hidden,
        })}`);
      }
      node.scrollIntoView({ block: 'center' });
      await new Promise(resolve => requestAnimationFrame(resolve));
      const box = node.getBoundingClientRect();
      const host = timeline.getBoundingClientRect();
      return box.bottom > host.top && box.top < host.bottom;
    };
    const firstReachable = await visit('History item 1.', 0);
    const middleReachable = await visit(`History item ${Math.floor(messageCount / 4)}.`, .5);
    const lastReachable = await visit(`History item ${messageCount / 2}.`, 1);
    const lastTurn = messageCount / 2;
    const paragraph = turn => [...timeline.querySelectorAll('.message p')]
      .find(node => node.textContent === `History item ${turn}.`)?.firstChild;
    const last = paragraph(lastTurn);
    const first = selectionMode === 'cross' ? paragraph(lastTurn - 1) : last;
    if (!first || !last) throw new Error('selection text nodes unavailable');
    const selection = getSelection();
    timeline.focus();
    // Backward across two replies and their intervening user message.
    if (selectionMode === 'cross') selection.setBaseAndExtent(last, last.length, first, 0);
    else selection.setBaseAndExtent(first, 0, first, first.length);
    const {anchorNode, anchorOffset, focusNode, focusOffset} = selection;
    const selected = selection.toString();
    if (selectionMode === 'cross') {
      if (first.parentElement.closest('.message') === last.parentElement.closest('.message') ||
          !selected.startsWith(first.data) || !selected.includes(`HEAVY_WORKBENCH_SEED_${lastTurn - 1}`) ||
          !selected.endsWith(last.data)) throw new Error('incomplete cross-message selection');
    }
    const selectionIntact = () => selection.toString() === selected &&
      selection.anchorNode === anchorNode && selection.anchorOffset === anchorOffset &&
      selection.focusNode === focusNode && selection.focusOffset === focusOffset &&
      document.activeElement === timeline;
    window.__heavySelectionReady = true;
    const intervals = [];
    let previous;
    let scrolledFrames = 0;
    for (let frame = 0; frame < 150; frame += 1) {
      const now = await new Promise(resolve => requestAnimationFrame(resolve));
      if (previous !== undefined) intervals.push(now - previous);
      previous = now;
      const travel = Math.max(0, timeline.scrollHeight - timeline.clientHeight);
      const phase = frame / 149;
      const next = travel * (phase < .5 ? phase * 2 : (1 - phase) * 2);
      if (Math.abs(timeline.scrollTop - next) > .5) scrolledFrames += 1;
      timeline.scrollTop = next;
    }
    await window.heavySamplingEnded();
    const logicalMessages = durableMessages.length;
    const mountedMessages = timeline.querySelectorAll('.message').length;
    const away = first.parentElement.getBoundingClientRect().top > timeline.getBoundingClientRect().bottom;
    const stableAway = away && selectionIntact();
    await visit(`History item ${lastTurn}.`, 1);
    const stableReturned = selectionIntact();
    const summary = {
      logicalMessages, snapshotMessages: Array.isArray(snapshot?.messages) ? snapshot.messages.length : 0,
      mountedMessages, viewport: { width: window.innerWidth, height: window.innerHeight },
      image: { width: image.naturalWidth, height: image.naturalHeight },
      diffLines, diffMountedRows: diff.querySelectorAll('.review-diff-row').length,
      selection: {
        mode: selectionMode, string: selected, anchorOffset, focusOffset,
        timelineFocused: document.activeElement === timeline, stableAway, stableReturned,
        anchorStable: selection.anchorNode === anchorNode && selection.anchorOffset === anchorOffset,
        focusStable: selection.focusNode === focusNode && selection.focusOffset === focusOffset,
      },
      reachability: { first: firstReachable, middle: middleReachable, last: lastReachable },
      frames: { intervalsMS: intervals.map(ms => Number(ms.toFixed(3))), samples: intervals.length, scrolledFrames, p50: quantile(intervals, .5), p95: quantile(intervals, .95), dropped: intervals.filter(value => value > 25).length, meanFPS: intervals.length * 1000 / intervals.reduce((sum, value) => sum + value, 0) },
    };
    return summary;
  }, { sessionID, messageCount: MESSAGE_COUNT, selectionMode });
}

async function checkResizeAnchor(page) {
  return page.evaluate(async () => {
    const timeline = document.querySelector('#timeline');
    const settle = async () => {
      for (let i = 0; i < 5; i++) await new Promise(requestAnimationFrame);
    };
    timeline.scrollTop = 0;
    await settle();
    const first = [...timeline.querySelectorAll('.message p')].find(p => p.textContent === 'History item 1.');
    const card = first.closest('.message');
    const image = card.querySelector('img');
    if (!image) throw new Error('resize fixture image missing');
    await image.decode();
    const selection = getSelection();
    selection.setBaseAndExtent(first.firstChild, 0, first.firstChild, 7);
    timeline.scrollTop = (timeline.scrollHeight - timeline.clientHeight) / 2;
    await settle();
    const origin = timeline.getBoundingClientRect().top;
    const marker = [...timeline.querySelectorAll('.message p')].find(p => {
      const y = p.getBoundingClientRect().top - origin;
      return y > 0 && y < timeline.clientHeight;
    });
    if (!marker || card.getBoundingClientRect().bottom >= origin) throw new Error('offscreen anchor fixture unavailable');
    const markerY = () => marker.getBoundingClientRect().top - origin;
    const y = markerY();
    const h = card.getBoundingClientRect().height;
    const box = image.getBoundingClientRect();
    image.style.height = Math.max(8, box.height / 3) + 'px';
    await settle();
    const heightChange = card.getBoundingClientRect().height - h;
    const shift = markerY() - y;
    image.style.removeProperty('height');
    await settle();
    return {heightChange, shift, restoredShift: markerY() - y, markerConnected: marker.isConnected};
  });
}


// Resolve each IPC read before testing its value. A Promise is itself truthy
// in a renderer polling predicate, even when its eventual result is false.
async function waitForSession(page, sessionID, predicate, phase) {
  const end = Date.now() + 30_000;
  do {
    if (await page.evaluate(predicate, sessionID)) return;
    await new Promise(resolve => setTimeout(resolve, 100));
  } while (Date.now() < end);
  throw new Error(phase + ' timed out');
}

async function loadEarlierHistory(page) {
  for (let pageIndex = 0; pageIndex < 4; pageIndex += 1) {
    const button = page.locator('#load-earlier');
    await page.waitForFunction(() => {
      const control = document.querySelector('#load-earlier');
      return Boolean(control?.hidden || !control?.disabled);
    }, null, { timeout: 30_000 });
    if (await button.evaluate(node => node.hidden)) break;
    await button.click();
    await page.waitForFunction(() => {
      const control = document.querySelector('#load-earlier');
      return Boolean(control?.hidden || (!control?.disabled && control.textContent !== 'Loading…'));
    }, null, { timeout: 30_000 });
  }
  await page.evaluate(() => { document.querySelector('#timeline').scrollTop = 0; });
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  await page.waitForFunction(
    expected => document.querySelector('#timeline')?.textContent.includes(expected),
    'History item 1.', { timeout: 30_000 },
  );
}

async function runHeavy(input, verifyPanels) {
  const app = layout(input.app, input.cli);
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'yhc-heavy-workbench-'));
  fs.chmodSync(root, 0o700);
  const provider = await startProvider();
  const environment = activeTurnFixtureEnvironment(makeIsolatedEnvironment(root), provider.baseURL);
  environment.PROV_API_KEY = FIXTURE_KEY;
  environment.PROV_MODEL = FIXTURE_MODEL;
  let desktop;
  let receipt;
  let measurementError;
  let phase = 'create workspace';
  try {
    const workspace = makeWorkspace(root);
    phase = 'seed durable history';
    const sessionID = await seedHistory(app.backend, environment, workspace);
    phase = 'launch packaged Electron';
    desktop = await _electron.launch({
      executablePath: input.app,
      args: [`--user-data-dir=${path.join(root, 'profile')}`, '--use-mock-keychain'],
      env: environment,
      timeout: 45_000,
    });
    const page = await desktop.firstWindow();
    // Keep the native content size. Renderer emulation can draw below the window.
    phase = 'wait for workbench bootstrap';
    await page.waitForSelector('html[data-yhc-bootstrap=ready]', { timeout: 30_000 });
    phase = 'select durable session';
    await page.locator(`[data-session-id="${sessionID}"] .session-select`).click();
    phase = 'render latest durable history';
    await page.waitForFunction(expected => document.querySelector('#timeline')?.textContent.includes(expected), `History item ${MESSAGE_COUNT / 2}`);
    phase = 'load earlier durable history';
    await loadEarlierHistory(page);
    const prompt = page.locator('#prompt');
    phase = 'submit active streamed turn';
    await prompt.fill('HEAVY_WORKBENCH_ACTIVE_STREAM');
    await prompt.press('Meta+Enter');
    await deadline(provider.waitForActive(), 20_000, 'stream request');
    phase = 'project active streamed turn';
    await waitForSession(page, sessionID, async sessionID => {
      const snapshot = await window.yhcDesktop.api('snapshot', { sessionID });
      return Boolean(snapshot?.session?.active_turn_id) && snapshot.messages?.some(message => message.completed === false);
    }, phase);
    phase = 'check history coverage after active turn';
    const historyRetainedOnAttach = await page.locator('#load-earlier').evaluate(node => node.hidden);
    if (input.mode === 'virtualized') {
      assert.ok(historyRetainedOnAttach, 'active turn must retain all previously loaded history');
    } else {
      await loadEarlierHistory(page);
    }
    phase = 'measure timeline and Changes';
    let deltasAfterSampling;
    await page.exposeFunction('heavySamplingEnded', () => { deltasAfterSampling = provider.activeDeltas(); });
    let measureError;
    const measuring = measure(page, sessionID, input.selection).catch(error => { measureError = error; return null; });
    await page.waitForFunction(() => window.__heavySelectionReady === true, null, { timeout: 30_000 })
      .catch(error => { if (measureError) throw measureError; throw error; });
    if (measureError) throw measureError;
    const deltasBeforeSampling = provider.activeDeltas();
    provider.releaseStreaming();
    const report = await measuring;
    if (!report) throw measureError || new Error('measurement did not produce a report');
    report.streamDeltasDuringSample = deltasAfterSampling - deltasBeforeSampling;
    phase = 'finish active streamed turn';
    await waitForSession(page, sessionID, async sessionID => {
      const result = await window.yhcDesktop.api('listSessions');
      const current = result?.sessions?.find(session => session.id === sessionID);
      return current?.status === 'idle' && !current.active_turn_id;
    }, phase);
    report.turnIdleBeforeQuit = true;
    await page.evaluate(() => {
      const timeline = document.querySelector('#timeline');
      timeline.scrollTop = timeline.scrollHeight;
    });
    await page.waitForFunction(() => [...document.querySelectorAll('#timeline .message.assistant')]
      .at(-1)?.textContent.includes('streaming fixture '.repeat(120).trim()));
    report.streamTailComplete = true;
    report.resizeAnchor = await checkResizeAnchor(page);
    phase = 'check native workbench bounds';
    report.bounds = await checkWorkbenchBounds(desktop, page, report.viewport);
    // Same visible window, after the stream finished, without timeline scrolling.
    report.idleCadence = await page.evaluate(async () => {
      const times = [];
      for (let frame = 0; frame < 150; frame++) times.push(await new Promise(requestAnimationFrame));
      const gaps = times.slice(1).map((t, i) => t - times[i]).sort((a, b) => a - b);
      return {samples: gaps.length, p95: gaps[Math.floor(.95 * gaps.length)]};
    });
    assert.equal(report.logicalMessages >= MESSAGE_COUNT, true, 'durable conversation count');
    assert.ok(report.resizeAnchor.markerConnected && Math.abs(report.resizeAnchor.heightChange) > 50 &&
      Math.abs(report.resizeAnchor.shift) <= 1 && Math.abs(report.resizeAnchor.restoredShift) <= 1,
      'the visible reading position survives a resized offscreen image');
    assert.ok(report.selection.stableAway, 'selection survives while offscreen');
    assert.ok(report.selection.stableReturned, 'selection survives return to its messages');
    assert.equal(report.selection.anchorStable, true, 'selection survives streamed update');
    assert.equal(report.selection.focusStable, true, 'selection focus survives streamed update');
    assert.equal(report.streamDeltasDuringSample > 0, true, 'stream advanced during frame sampling');
    assert.equal(report.reachability.first, true, 'first history row is reachable');
    assert.equal(report.reachability.middle, true, 'middle history row is reachable');
    assert.equal(report.reachability.last, true, 'last history row is reachable');
    assert.ok(report.frames.scrolledFrames >= report.frames.samples * .9, 'timeline must scroll during measurement');
    if (input.mode === 'virtualized') assert.ok(report.mountedMessages < MESSAGE_COUNT / 2, 'long history must be windowed');
    if (verifyPanels) {
      phase = 'verify installed panels';
      Object.assign(report, await verifyPanels({desktop,page,sessionID,workspace,environment,root,viewport:report.viewport}));
    }
    receipt = {
      schema: 3,
      mode: input.mode,
      messages: MESSAGE_COUNT,
      historyRetainedOnAttach,
      providerCalls: provider.calls(),
      // Normalize subtraction noise, preserving microsecond resolution.
      frameBudget: { p95TargetMS: 16.7, passed: Math.round(report.frames.p95 * 1000) <= 16700,
        enforced: input.require60FPS },
      ...report,
    };
  } catch (error) {
    measurementError = new Error(`${phase}: ${error.message}`, { cause: error });
  } finally {
    provider.releaseStreaming();
    try { await closeDesktop(desktop); }
    catch (error) {
      if (!measurementError) throw error;
      throw new Error(measurementError.message + '; cleanup: ' + error.message);
    } finally {
      try { await provider.close(); }
      finally { fs.rmSync(root, { recursive: true, force: true }); }
    }
  }
  if (measurementError) throw measurementError;
  if (input.output) fs.writeFileSync(input.output, JSON.stringify(receipt, null, 2) + '\n');
  if (input.require60FPS) assert.ok(receipt.frameBudget.passed, `P95 ${receipt.frames.p95} ms exceeds 16.7 ms`);
  return receipt;
}

async function main() {
  await runHeavy(parseArguments(process.argv.slice(2)));
}

module.exports = {runHeavy};
if (require.main === module) main().catch(error => { process.stderr.write(`heavy workbench acceptance failed: ${error.message}\n`); process.exitCode = 1; });
