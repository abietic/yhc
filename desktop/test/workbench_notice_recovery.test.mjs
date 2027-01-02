import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

import { createPendingWorkspaceRetry } from '../../internal/webui/assets/provider_setup.mjs';
import { activateCreatedSession, createSessionCreationGate } from '../../internal/webui/assets/session_creation.mjs';
import { createSessionStreams } from '../../internal/webui/assets/session_streams.mjs';
import { canEditDraft, canSubmitTurn, initialState, reducer } from '../../internal/webui/assets/state.mjs';

const source = await readFile(new URL('../../internal/webui/assets/app.mjs', import.meta.url), 'utf8');
function productionBetween(start, end) {
  const first = source.indexOf(start);
  const last = source.indexOf(end, first);
  assert.ok(first >= 0 && last > first, `production boundary: ${start}`);
  return source.slice(first, last);
}
const bind = new Function('$', 'state', 'activeSession', 'dispatch', 'api', 'activateCreatedSession',
  'backendAvailable', 'prepareSessionHydration', 'hydratePreparedSession', 'loadInspector', 'inspectorView',
  'sessionCreation', 'surface', 'providerSetupBusy', 'openSheetKind', 'closeSheet', 'pendingWorkspace', 'selectWorkspace', `
  let workbenchNoticeReceipt = null;
  let sessionCreationNoticeReceipt = null;
  ${productionBetween('function showError(error)', 'function handleBackendExit()')}
  ${productionBetween('async function createSessionForWorkspace(', 'async function loadExecutionSettings(')}
  ${productionBetween('function beginSessionCreation()', "$('new-session').onclick")}
  return { beginSessionCreation, createSession, createSessionForWorkspace, showError, dismissWorkbenchNotice };
`);
const failure = new Error('Fixture workspace could not start.');
const created = { id: 'created', workspace_label: 'Fixture' };

function sessionReads(api, loadTranscript = async () => {}) {
  const actions = [];
  const state = reducer(initialState(), {
    type: 'SESSION_UPSERT', session: { id: 's', live: true, status: 'restoring', draft: 'keep' },
  });
  function dispatch(action) {
    Object.assign(state, reducer(state, action));
    actions.push(action);
  }
  const loadExecutionSettings = new Function('api', 'state', 'dispatch', `
    const backendAvailable = () => true;
    let executionRequestID = 0;
    ${productionBetween('async function loadExecutionSettings(', 'async function selectSession(')}
    return loadExecutionSettings;
  `)(api, state, dispatch);
  let gap;
  const transport = {
    stopEvents: async () => {},
    async startEvents(id, after) {
      if (gap) {
        const result = { status: 'gap', gap };
        gap = null;
        return result;
      }
      dispatch({ type: 'open', after });
      return { status: 'open' };
    },
  };
  const streams = createSessionStreams({
    getState: () => state, getTransport: () => transport, dispatch,
    loadSnapshot: sessionID => api('snapshot', { sessionID }),
    loadTranscript, loadExecutionSettings,
  });
  function disconnectWithGap(t, latest) {
    gap = { latest };
    streams.receive({ sessionID: 's', kind: 'end' });
    return tick(t, 500);
  }
  return { streams, loadExecutionSettings, disconnectWithGap, actions, state };
}

async function tick(t, ms) {
  t.mock.timers.tick(ms);
  await new Promise(resolve => setImmediate(resolve));
}

test('a lost first settings read keeps the draft editable and requires a read before Send', async () => {
  const calls = [];
  const view = sessionReads(async op => {
    calls.push(op);
    if (op === 'snapshot') return { session: { id: 's', status: 'idle' }, event_cursor: 8 };
    if (calls.length <= 3) throw new TypeError('offline');
    return { model: 'current', permission_mode: 'plan' };
  });
  await view.streams.hydrate({ id: 's' }, { requireSnapshot: true });
  const current = () => view.state.sessions.s;
  assert.equal(canSubmitTurn(current()), false);
  assert.equal(canEditDraft(current()), true);
  assert.equal(current().execution.status, 'unverified');
  await view.loadExecutionSettings('s');
  assert.equal(canSubmitTurn(current()), false);
  const reading = view.loadExecutionSettings('s');
  assert.equal(canSubmitTurn(current()), false);
  await reading;
  assert.equal(canSubmitTurn(current()), true);
  assert.equal(current().draft, 'keep');
  assert.equal(current().execution.permissionMode, 'plan');
  assert.equal(current().execution.model, 'current');
  assert.deepEqual(calls, ['snapshot', ...Array(3).fill('getExecutionSettings')]);
});

test('only an explicit unsupported controller permits Send without execution settings', async () => {
  for (const [status, code, allowed] of [
    [501, 'execution_settings_unavailable', true],
    [501, 'unknown', false],
    [503, 'execution_settings_unavailable', false],
  ]) {
    const view = sessionReads(async op => {
      if (op === 'snapshot') return { session: { id: 's', status: 'idle' }, event_cursor: 8 };
      throw Object.assign(new Error('unavailable'), { status, code });
    });
    await view.streams.hydrate({ id: 's' }, { requireSnapshot: true });
    assert.equal(canSubmitTurn(view.state.sessions.s), allowed, code);
  }
});

test('a shorter replacement event log invalidates an old read and requires fresh settings', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let reply, secondSnapshot;
  let reads = 0, snapshots = 0;
  const view = sessionReads(async op => {
    if (op === 'snapshot') {
      if (++snapshots === 1) return { session: { id: 's', status: 'idle' }, event_cursor: 81 };
      return new Promise(resolve => { secondSnapshot = resolve; });
    }
    assert.equal(op, 'getExecutionSettings');
    if (++reads === 1) return { model: 'old', permission_mode: 'default' };
    if (reads === 2) return new Promise(resolve => { reply = resolve; });
    throw new Error('new settings unavailable');
  });
  await view.streams.hydrate({ id: 's' }, { requireSnapshot: true });
  const oldRead = view.loadExecutionSettings('s');
  await view.disconnectWithGap(t, 4);
  reply({ model: 'late', permission_mode: 'default' });
  await oldRead;
  assert.equal(canSubmitTurn(view.state.sessions.s), false);
  secondSnapshot({ session: { id: 's', status: 'idle' }, event_cursor: 4 });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(view.actions.some(a => a.status === 'error'), false);
  assert.equal(reads, 3);
  const current = view.state.sessions.s;
  assert.equal(current.cursor, 4);
  assert.equal(current.execution.model, '');
  assert.equal(current.execution.status, 'unverified');
  assert.equal(canSubmitTurn(current), false);
  assert.equal(current.draft, 'keep');
});

test('a failed reopen snapshot is retried before resubscribing even if the new log catches up', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let snapshots = 0;
  const view = sessionReads(async op => {
    if (op !== 'snapshot') return { model: snapshots === 1 ? 'old' : 'new', permission_mode: 'default' };
    if (++snapshots === 2) throw new Error('interrupted');
    return { session: { id: 's', status: 'idle' }, event_cursor: snapshots === 1 ? 81 : 85 };
  });
  await view.streams.hydrate({ id: 's' }, { requireSnapshot: true });
  await view.disconnectWithGap(t, 4);
  assert.ok(view.actions.some(a => a.notice === 'Replay recovery failed: interrupted'));
  assert.equal(canSubmitTurn(view.state.sessions.s), false);
  await tick(t, 1000);
  assert.equal(view.state.sessions.s.execution.model, 'new');
  assert.equal(canSubmitTurn(view.state.sessions.s), true);
  assert.deepEqual(view.actions.filter(a => a.type === 'open').map(a => a.after), [81, 85]);
});

test('ordinary replay loss retains the current binding and its dispatch block', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let reads = 0;
  const view = sessionReads(async op => {
    if (op === 'snapshot') return { session: { id: 's', status: 'idle' }, event_cursor: reads ? 100 : 4 };
    reads++;
    return { model: 'known', permission_mode: 'default', dispatch_block: { context_only: false } };
  });
  await view.streams.hydrate({ id: 's' }, { requireSnapshot: true });
  await view.disconnectWithGap(t, 100);
  assert.equal(view.state.sessions.s.cursor, 100);
  assert.equal(reads, 1);
  assert.equal(view.state.sessions.s.execution.model, 'known');
  assert.equal(canSubmitTurn(view.state.sessions.s), false);
});

test('manual interaction refresh works before subscription and ignores a superseded request', async () => {
  const snapshot = { session: { id: 's' }, event_cursor: 5 };
  const view = sessionReads(async () => snapshot);
  await view.streams.reload('s');
  assert.equal(view.actions[0]?.snapshot, snapshot);
  view.streams.start('s');
  const pending = view.streams.reload('s');
  view.streams.stop('s');
  view.streams.start('s');
  await pending;
  assert.equal(view.actions.filter(action => action.type === 'SESSION_SNAPSHOT').length, 1);
});

test('a failed history page still loads the snapshot before subscribing to live events', async () => {
  const view = sessionReads(async op => op === 'snapshot'
    ? { session: { id: 's', status: 'idle' }, event_cursor: 12 }
    : { model: 'current', permission_mode: 'default' },
    async () => { throw new Error('unavailable'); });
  await view.streams.hydrate({ id: 's' });
  assert.deepEqual(view.actions.map(action => action.type), [
    'SESSION_SNAPSHOT', 'SESSION_NOTICE', 'open', 'EXECUTION_SETTINGS_LOADING', 'EXECUTION_SETTINGS_SUCCESS',
  ]);
  assert.equal(view.actions[0].snapshot.event_cursor, 12);
});

for (const status of ['waiting', 'idle']) {
  test(`restoring from ${status} reloads settings and subscribes only after snapshot recovery`, async t => {
    t.mock.timers.enable({ apis: ['setTimeout'] });
    let attempts = 0;
    let finishSettings;
    const view = sessionReads(async op => {
      if (op === 'getExecutionSettings') {
        return new Promise(resolve => { finishSettings = resolve; });
      }
      assert.equal(op, 'snapshot');
      if (++attempts <= 2) throw new Error('snapshot offline');
      return { session: { id: 's', status: 'idle' }, event_cursor: 8 };
    });
    view.state.sessions.s.cursor = 0;
    await view.streams.hydrate({ id: 's', status }, { requireSnapshot: true });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(view.actions.some(action => action.type === 'open'), false);
    await tick(t, 499);
    assert.equal(attempts, 2);
    assert.equal(view.actions.some(action => action.status === 'waiting'), false);
    assert.equal(finishSettings, undefined);
    await tick(t, 1);
    assert.equal(attempts, 3);
    assert.deepEqual(view.actions.slice(-3).map(action => action.type), [
      'SESSION_SNAPSHOT', 'EXECUTION_SETTINGS_LOADING', 'open',
    ]);
    assert.equal(view.actions.at(-1).after, 8);
    assert.equal(canSubmitTurn(view.state.sessions.s), false);
    finishSettings({
      model: 'current', permission_mode: 'plan',
      dispatch_block: { code: 'model_binding_invalid', context_only: false },
    });
    await new Promise(resolve => setImmediate(resolve));
    const current = view.state.sessions.s;
    assert.equal(current.execution.model, 'current');
    assert.equal(current.execution.permissionMode, 'plan');
    assert.equal(current.draft, 'keep');
    assert.equal(canSubmitTurn(current), false);
    assert.equal(view.actions.filter(action => action.type === 'EXECUTION_SETTINGS_LOADING').length, 1);
  });
}

function fixture({ existing = false, hydrate = async () => {}, inspector = 'activity', readPanel = () => {} } = {}) {
  const nodes = {
    'workbench-notice': { hidden: true },
    'workbench-notice-copy': { textContent: '' },
    'turn-state': { textContent: '' },
  };
  const state = { sessions: existing ? { previous: { id: 'previous', notice: 'Keep previous notice' } } : {}, activeID: existing ? 'previous' : '' };
  const trace = [];
  let create = async () => { throw failure; };
  let select = async () => ({ workspace_handle: 'fixture-capability', workspace_label: 'Fixture' });
  let functions;
  let flight;
  let online = true;
  const retry = createPendingWorkspaceRetry(workspace => functions.createSessionForWorkspace(workspace));
  const gate = createSessionCreationGate(() => functions.createSession());
  functions = bind(id => nodes[id], state, () => state.sessions[state.activeID], action => {
    trace.push(action.type);
    if (action.type === 'SESSION_SELECT') state.activeID = action.id;
    if (action.type === 'SESSION_NOTICE') state.sessions[action.id].notice = action.notice;
  }, async (op) => { assert.equal(op, 'createSession'); return create(); }, activateCreatedSession,
  () => online, summary => { state.sessions[summary.id] = { ...summary, live: true }; }, hydrate, readPanel, inspector,
  { begin: () => { flight = gate.begin(); return flight; } }, 'desktop', false, '', () => {}, retry, () => select());
  return {
    nodes, state, trace, functions,
    create: callback => { create = callback; },
    select: callback => { select = callback; },
    offline: () => { online = false; },
    begin() { functions.beginSessionCreation(); return flight; },
  };
}

test('finishing session hydration refreshes the selected native panel only if the new session is still active', async () => {
  for (const inspector of ['tasks', 'changes']) {
    for (const switched of [false, true]) {
      const started = Promise.withResolvers();
      const waiting = Promise.withResolvers();
      const reads = [];
      const current = fixture({
        existing: true, inspector,
        hydrate() { started.resolve(); return waiting.promise; },
        readPanel: panel => reads.push(panel),
      });
      current.create(async () => created);
      const pending = current.begin();
      await started.promise;
      if (switched) current.state.activeID = 'previous';
      waiting.resolve();
      await pending;
      assert.deepEqual(reads, switched ? [] : [inspector]);
    }
  }
});

test('successful workspace activation retires the earlier creation banner', async () => {
  const current = fixture();
  await assert.rejects(current.begin(), /Fixture workspace/);
  assert.equal(current.nodes['workbench-notice'].hidden, false);
  current.create(async () => created);
  await current.begin();
  assert.equal(current.state.activeID, created.id);
  assert.equal(current.nodes['workbench-notice'].hidden, true);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, '');
});

test('a cancelled picker or repeated creation failure does not declare recovery', async () => {
  const current = fixture();
  await assert.rejects(current.begin(), /Fixture workspace/);
  current.select(async () => null);
  await current.begin();
  assert.equal(current.nodes['workbench-notice'].hidden, false);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, failure.message);
  current.select(async () => ({ workspace_handle: 'next-fixture', workspace_label: 'Fixture' }));
  await assert.rejects(current.begin(), /Fixture workspace/);
  assert.equal(current.nodes['workbench-notice'].hidden, false);
});

test('a later unrelated banner survives activation even when it reuses the same Error object', async () => {
  const current = fixture();
  await assert.rejects(current.begin(), /Fixture workspace/);
  let release;
  current.create(() => new Promise(resolve => { release = resolve; }));
  const next = current.begin();
  const settled = Promise.allSettled([next]);
  try {
    await Promise.resolve();
    current.functions.showError(failure);
    assert.equal(current.nodes['workbench-notice'].hidden, false);
  } finally {
    release(created);
    await settled;
  }
  assert.equal((await settled)[0].status, 'fulfilled');
  assert.equal(current.nodes['workbench-notice'].hidden, false);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, failure.message);
});

test('starting a new workspace must not assign its failure to the current conversation', async () => {
  const current = fixture({ existing: true });
  await assert.rejects(current.begin(), /Fixture workspace/);
  assert.equal(current.state.sessions.previous.notice, 'Keep previous notice');
  assert.equal(current.trace.includes('SESSION_NOTICE'), false);
});

test('activation clears only creation failure before hydration can report a distinct problem', async () => {
  let current;
  current = fixture({ hydrate: async () => {
    current.functions.showError(new Error('Fixture history warning'));
  } });
  await assert.rejects(current.begin(), /Fixture workspace/);
  current.create(async () => created);
  await current.begin();
  assert.equal(current.nodes['workbench-notice'].hidden, false);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, 'Fixture history warning');
});

test('a post-creation failure stays scoped to its created session, not a later workspace', async () => {
  let firstHydration = true;
  const current = fixture({ hydrate: async () => {
    if (firstHydration) { firstHydration = false; throw new Error('Fixture review failed'); }
  } });
  current.create(async () => created);
  await assert.rejects(current.begin(), /Fixture review/);
  assert.equal(current.state.sessions.created.notice, 'Fixture review failed');
  current.create(async () => ({ id: 'second-created', workspace_label: 'Fixture' }));
  await current.begin();
  assert.equal(current.nodes['workbench-notice'].hidden, false);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, 'Fixture review failed');
});

test('late success from an unavailable backend does not retire the creation failure', async () => {
  const current = fixture();
  await assert.rejects(current.begin(), /Fixture workspace/);
  let release;
  current.create(() => new Promise(resolve => { release = resolve; }));
  const next = current.begin();
  const settled = Promise.allSettled([next]);
  try {
    await Promise.resolve();
    current.offline();
  } finally {
    release(created);
    await settled;
  }
  assert.equal(current.nodes['workbench-notice'].hidden, false);
});

test('explicit dismissal does not erase the current conversation notice or own a later banner', async () => {
  const current = fixture({ existing: true });
  await assert.rejects(current.begin(), /Fixture workspace/);
  current.functions.dismissWorkbenchNotice();
  assert.equal(current.nodes['workbench-notice'].hidden, true);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, '');
  assert.equal(current.state.sessions.previous.notice, 'Keep previous notice');
  current.functions.showError(new Error('Fixture later warning'));
  current.create(async () => created);
  await current.begin();
  assert.equal(current.nodes['workbench-notice'].hidden, false);
  assert.equal(current.nodes['workbench-notice-copy'].textContent, 'Fixture later warning');
});
