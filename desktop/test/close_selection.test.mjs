import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

import {
  backendAvailable, initialState, reducer, retainedClosedDescriptor,
} from '../../internal/webui/assets/state.mjs';

const source = await readFile(new URL('../../internal/webui/assets/app.mjs', import.meta.url), 'utf8');
const actions = source.slice(source.indexOf('async function selectSession(id)'), source.indexOf('function updateDraft(value)'));
const bind = new Function('state', 'reducer', 'backendAvailable', 'retainedClosedDescriptor', 'api', 'streams', 'loadTranscript', `
  const attachAttempts = new Map(), queueAttempts = new Map(), turnDraftAttempts = new Map();
  const closingSessions = new Map();
  const inspectorView = 'activity';
  const requestConfirmation = async () => true;
  function dispatch(action) { state = reducer(state, action); }
  function startStream(id) { streams.push(id); }
  function stopStream() {}
  ${actions}
  return { selectSession, closeSession, dispatch, getState: () => state };
`);

function fixture() {
  const loads = [];
  const pending = Promise.withResolvers();
  const started = Promise.withResolvers();
  const streams = [];
  let initial = initialState();
  for (const id of ['a', 'b']) {
    initial = reducer(initial, { type: 'SESSION_UPSERT', session: {
      id, live: true, status: 'idle', resumable: true, draft: id,
    } });
  }
  const app = bind(initial, reducer, backendAvailable, retainedClosedDescriptor, (op, input) => {
    assert.equal(op, 'closeSession');
    assert.deepEqual(input, { sessionID: 'a' });
    started.resolve();
    return pending.promise;
  }, streams, async (id, replace) => {
    assert.equal(app.getState().sessions[id].live, false);
    loads.push([id, replace]);
  });
  const closed = app.closeSession(initial.sessions.a);
  return { ...app, loads, streams, pending, closed, started: started.promise };
}

test('selection during close reads saved history once after detach and keeps the latest draft', async () => {
  const f = fixture();
  await f.started;
  await f.selectSession('a');
  await f.selectSession('a');
  f.dispatch({ type: 'SESSION_DRAFT', id: 'a', draft: 'edited during close' });
  assert.deepEqual(f.loads, []);
  f.pending.resolve();
  await f.closed;
  assert.deepEqual(f.loads, [['a', true]]);
  assert.equal(f.getState().sessions.a.draft, 'edited during close');
});

test('closing alone or switching away before close settles does not load history', async () => {
  for (const select of [false, true]) {
    const f = fixture();
    await f.started;
    if (select) {
      await f.selectSession('a');
      await f.selectSession('b');
    }
    f.pending.resolve();
    await f.closed;
    assert.deepEqual(f.loads, []);
    assert.equal(f.getState().activeID, select ? 'b' : 'a');
    await f.selectSession('a');
    assert.deepEqual(f.loads, [['a', true]]);
  }
});

test('a close error drops the deferred selection without touching the live session', async () => {
  const f = fixture();
  await f.started;
  await f.selectSession('a');
  f.pending.reject(new Error('close failed'));
  await assert.rejects(f.closed, /close failed/);
  assert.equal(f.getState().sessions.a.live, true);
  await f.selectSession('a');
  assert.deepEqual(f.streams, ['a']);
  assert.deepEqual(f.loads, []);
});
