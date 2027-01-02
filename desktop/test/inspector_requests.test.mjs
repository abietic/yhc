import assert from 'node:assert/strict';
import test from 'node:test';

import { initialState, reducer } from '../../internal/webui/assets/state.mjs';
import { createInspectorRequests } from '../../internal/webui/assets/workbench_panels.mjs';

function fixture() {
  const calls = [];
  const closed = [];
  let state = initialState();
  const dispatch = action => { state = reducer(state, action); };
  for (const id of ['a', 'b']) dispatch({ type: 'SESSION_UPSERT', session: { id, live: true, status: 'idle' } });
  const select = id => dispatch({ type: 'SESSION_SELECT', id });
  select('a');
  let ignore = false;
  const load = createInspectorRequests({
    getState: () => state,
    dispatch,
    request(op, input) {
      const pending = Promise.withResolvers();
      calls.push({ op, input, ...pending });
      return pending.promise;
    },
    closeDetail: () => closed.push(state.activeID),
    ignoreWhitespace: () => ignore,
  });
  return { load, calls, closed, dispatch, select, session: id => state.sessions[id], ignore: () => { ignore = true; } };
}

test('Changes captures the option at dispatch and late failures cannot replace a newer diff', async () => {
  const f = fixture();
  const first = f.load('changes');
  f.ignore();
  const second = f.load('changes');
  f.select('b');
  const other = f.load('changes');
  assert.deepEqual(f.calls.map(c => [c.op, c.input]), [
    ['reviewDiff', { sessionID: 'a', ignoreWhitespace: false }],
    ['reviewDiff', { sessionID: 'a', ignoreWhitespace: true }],
    ['reviewDiff', { sessionID: 'b', ignoreWhitespace: true }],
  ]);
  f.calls[1].resolve({ generated_at: 'new' });
  await second;
  f.calls[0].reject(new Error('old'));
  f.calls[2].reject(new Error('offline'));
  await Promise.all([first, other]);
  assert.equal(f.session('a').review.generatedAt, 'new');
  assert.equal(f.session('a').review.status, 'ready');
  assert.equal(f.session('a').review.ignoreWhitespace, true);
  assert.equal(f.session('b').review.error, 'offline');
});

test('Tasks admits one read per session, closes detail once and permits an explicit retry', async () => {
  const f = fixture();
  const first = f.load('tasks');
  await f.load('tasks');
  f.select('b');
  const other = f.load('tasks');
  assert.deepEqual(f.closed, ['a', 'b']);
  assert.deepEqual(f.calls.map(c => [c.op, c.input]), [
    ['getTaskExplorer', { sessionID: 'a' }], ['getTaskExplorer', { sessionID: 'b' }],
  ]);
  f.calls[0].reject(new Error('unavailable'));
  f.calls[1].reject(new Error('offline'));
  await Promise.all([first, other]);
  assert.equal(f.session('a').tasks.error, 'unavailable');
  assert.equal(f.session('b').tasks.error, 'offline');
  f.select('a');
  const retry = f.load('tasks');
  f.calls[2].resolve({
    session_id: 'a', available: true, board_id: 'b1', revision: { board: '1', runtime: '2' },
    work_items: [], executions: [], links: [], attention: [], diagnostics: [], hidden: {},
  });
  await retry;
  assert.equal(f.session('a').tasks.status, 'ready');
  assert.deepEqual(f.closed, ['a', 'b', 'a']);
});

test('unavailable sessions and unrelated panels issue no reads, backend exit retires pending replies', async () => {
  const f = fixture();
  await f.load('activity');
  await f.load('');
  for (const status of ['restoring', 'saved', 'offline']) {
    f.dispatch({ type: 'SESSION_UPSERT', session: { id: 'a', live: true, status } });
    await f.load('changes');
    await f.load('tasks');
  }
  assert.equal(f.calls.length, 0);
  f.select('b');
  const tasks = f.load('tasks');
  const changes = f.load('changes');
  f.dispatch({ type: 'BACKEND_UNAVAILABLE' });
  const before = f.session('b');
  f.calls[0].reject(new Error('late'));
  f.calls[1].resolve({ generated_at: 'late' });
  await Promise.all([tasks, changes]);
  await f.load('changes');
  await f.load('tasks');
  assert.equal(f.calls.length, 2);
  assert.equal(f.session('b'), before);
});
