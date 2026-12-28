import assert from 'node:assert/strict';
import test from 'node:test';

import {
  replayTranscriptFenceMatches,
  shouldReconnectReplayGapImmediately,
  synchronizeReplayGap,
} from '../../internal/webui/assets/replay.mjs';
import { initialState, reducer } from '../../internal/webui/assets/state.mjs';

function deferred() {
  let resolve;
  const promise = new Promise((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

// The host turn ID intentionally differs from the engine's. The engine can
// reduce several chunks before the host publishes their individual SSE frames.
function liveSnapshot(cursor, content, through = 2) {
  return {
    session: { id: 's', thread_id: 'thread', live: true, status: 'running', active_turn_id: 'host-turn' },
    event_cursor: cursor,
    messages: [
      { id: 'question', role: 'user', content: 'hello', completed: true, source: 'durable' },
      { id: 'partial', turn_id: 'engine-turn', role: 'assistant', content,
        sequence: 1, through_sequence: through, completed: false, source: 'runtime' },
    ],
  };
}

function synchronize(state, snapshot) {
  return reducer(state, { type: 'SESSION_SNAPSHOT', id: 's', snapshot });
}

function deliver(state, id, sequence, content, extra = {}) {
  return reducer(state, {
    type: 'EVENT',
    event: {
      session_id: 's', thread_id: 'thread', turn_id: 'engine-turn', id,
      type: 'assistant', engine_sequence: sequence, data: { message: { content } }, ...extra,
    },
  });
}

test('snapshot covers reduced chunks without swallowing the next equal chunk or terminal', () => {
  let state = synchronize(initialState(), liveSnapshot(2, 'aa'));
  state = deliver(state, 3, 1, 'a');
  state = deliver(state, 4, 2, 'a', { type: 'stream_event' });
  assert.equal(state.sessions.s.cursor, 4);
  assert.equal(state.sessions.s.messages.at(-1).content, 'aa');
  state = deliver(state, 5, 3, 'a');
  state = deliver(state, 5, 3, 'a');
  state = deliver(state, 6, 4, '', { type: 'terminal', data: { reason: 'completed' } });
  state = deliver(state, 7, 0, '', { type: 'turn.finished', turn_id: 'host-turn' });
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['hello', 'aaa']);
  assert.equal(state.sessions.s.messages.at(-1).completed, true);
  assert.equal(state.sessions.s.status, 'idle');
});

test('a replay gap replaces the partial instead of retaining its older prefix or anonymous copy', () => {
  for (const start of [initialState(), synchronize(initialState(), liveSnapshot(1, 'a', 1))]) {
    let state = deliver(start, 2, 2, 'b');
    state = synchronize(state, liveSnapshot(5, 'abc', 3));
    state = synchronize(state, liveSnapshot(8, 'abcd', 4));
    state = deliver(state, 9, 5, 'e');
    assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['hello', 'abcde']);
  }
});

test('a late interaction snapshot cannot rewind a live subscription', () => {
  const snapshot = liveSnapshot(5, 'ab');
  let state = synchronize(initialState(), snapshot);
  state = deliver(state, 6, 3, 'c');
  assert.equal(synchronize(state, snapshot), state);
  state = deliver(state, 6, 3, 'c');
  assert.equal(state.sessions.s.messages.at(-1).content, 'abc');
});

test('a newer snapshot at the same event cursor owns the longest reduced prefix', () => {
  const state = synchronize(initialState(), liveSnapshot(5, 'abc', 3));
  assert.equal(synchronize(state, liveSnapshot(5, 'ab', 2)), state);
});

test('a new event log resets only the rejected cursor and its settled turns', () => {
  let state = synchronize(initialState(), liveSnapshot(80, 'previous'));
  state = deliver(state, 81, 3, '', { type: 'terminal', data: { reason: 'completed' } });
  const recover = gap => reducer(state, {
    type: 'SESSION_SNAPSHOT', id: 's', snapshot: liveSnapshot(4, 'new'), gap,
  });
  assert.equal(recover({ after: 80, latest: 4 }), state);
  assert.equal(recover({ after: 81, latest: 105 }), state);
  state = recover({ after: 81, latest: 4 });
  state = deliver(state, 5, 3, '!');
  assert.equal(state.sessions.s.cursor, 5);
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['hello', 'new!']);
});

test('a new attach to the same saved session accepts its low initial cursor', () => {
  let state = reducer(initialState(), { type: 'SESSION_UPSERT', session: {
    id: 's', cursor: 81, settledTurnIDs: ['engine-turn'], durable: true, resumable: true, draft: 'question',
  } });
  state = reducer(state, { type: 'ATTACH_STARTED', id: 's' });
  state = reducer(state, { type: 'ATTACH_ACCEPTED', id: 's', response: {
    status: 'turn_accepted', session: { id: 's' }, turn_id: 'host-turn',
  } });
  state = deliver(synchronize(state, liveSnapshot(4, 'new')), 5, 3, '!');
  assert.equal(state.sessions.s.messages.at(-1).content, 'new!');
});

test('a wider snapshot and narrower page keep older history before the live tail', () => {
  const rows = [1, 2, 3].map(n => ({
    id: 'row-' + n, content: String(n), role: 'assistant', completed: true, source: 'durable',
  }));
  const page = { messages: rows.slice(1), has_more: true, next_cursor: 'earlier' };
  const replace = { type: 'SESSION_TRANSCRIPT_PAGE', id: 's', replace: true, page };
  let state = reducer(initialState(), replace);
  const snapshot = liveSnapshot(5, 'stream');
  snapshot.messages = [...rows, snapshot.messages[1]];
  state = synchronize(state, snapshot);
  const expected = ['1', '2', '3', 'stream'];
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), expected);
  state = reducer(state, { ...replace, eventCursorFence: 5 });
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), expected);
  assert.equal(state.sessions.s.transcriptNextCursor, 'earlier');
  assert.equal(state.sessions.s.transcriptHistoryComplete, false);
});

test('history behind a just admitted prompt cannot erase its only copy', () => {
  const snapshot = liveSnapshot(3, 'a');
  snapshot.messages[0] = { id: 'pending', role: 'user', turn_id: 'host-turn', completed: true,
    source: 'runtime', message_id: 'prompt', content: 'hello' };
  let state = synchronize(initialState(), snapshot);
  state = reducer(state, { type: 'SESSION_TRANSCRIPT_PAGE', id: 's', replace: true,
    eventCursorFence: 3, page: { messages: [] } });
  state = deliver(state, 4, 0, '', { type: 'user_message', data: { message_id: 'prompt', content: 'hello' } });
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['hello', 'a']);
});

test('writer rejection after snapshot replay removes only the unsent copy of a repeated prompt', () => {
  const snapshot = liveSnapshot(3, '');
  snapshot.messages[1] = { id: 'pending', role: 'user', turn_id: 'host-turn', completed: true,
    source: 'runtime', message_id: 'pending-prompt', content: 'hello' };
  let state = synchronize(initialState(), snapshot);
  state = deliver(state, 4, 0, '', {
    type: 'user_message', turn_id: 'host-turn', data: { message_id: 'pending-prompt', content: 'hello' },
  });
  assert.deepEqual(state.sessions.s.messages.map(m => m.id), ['question', 'pending']);
  state = deliver(state, 5, 0, '', {
    type: 'turn.finished', turn_id: 'host-turn', data: { reason: 'persistence_error', prompt_rejected: true },
  });
  assert.deepEqual(state.sessions.s.messages.map(m => m.id), ['question']);
});

test('initial history absorbs its own replay from zero when the first snapshot fails', () => {
  let state = reducer(initialState(), {
    type: 'SESSION_UPSERT', session: { id: 's', live: true, status: 'restoring' },
  });
  state = reducer(state, {
    type: 'SESSION_TRANSCRIPT_PAGE', id: 's', replace: true,
    page: { messages: [
      { id: 'u', role: 'user', message_id: 'saved-prompt', content: 'again' },
      { id: 'a', role: 'assistant', message_id: 'saved-reply', content: 'same' },
    ] },
  });
  state = deliver(state, 1, 0, '', {
    type: 'user_message', data: { message_id: 'saved-prompt', content: 'again' },
  });
  state = deliver(state, 2, 1, '', {
    data: { message: { message_id: 'saved-reply', content: 'same' } },
  });
  state = deliver(state, 3, 0, '', {
    type: 'user_message', data: { message_id: 'new-prompt', content: 'again' },
  });
  state = deliver(state, 4, 2, 'same');
  assert.equal(state.sessions.s.cursor, 4);
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['again', 'same', 'again', 'same']);
});

test('the captured stream belongs to the runtime thread selected by the server', () => {
  const snapshot = liveSnapshot(3, 'a');
  snapshot.messages[1].thread_id = 'active-thread';
  let state = synchronize(initialState(), snapshot);
  state = deliver(state, 4, 2, 'a', { thread_id: 'active-thread' });
  state = deliver(state, 5, 2, 'b');
  assert.equal(state.sessions.s.messages.map(message => message.content).join(''), 'helloab');
});

test('completed tool output between streams does not settle the engine turn', () => {
  const snapshot = liveSnapshot(5, '');
  snapshot.messages[1] = {
    id: 'tool', role: 'tool', turn_id: 'engine-turn', completed: true, content: 'result',
  };
  let state = synchronize(initialState(), snapshot);
  state = deliver(state, 6, 8, 'after tool');
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['hello', 'result', 'after tool']);
});

test('a pending replay snapshot cannot restore a closed or reattached session', async () => {
  const pending = deferred();
  let current = true;
  const calls = [];
  const recovery = synchronizeReplayGap({
    loadSnapshot: () => pending.promise,
    isCurrent: () => current,
    applySnapshot: () => calls.push('snapshot'),
    loadTranscript: () => calls.push('history'),
  });
  current = false;
  pending.resolve(liveSnapshot(42, 'old'));
  await recovery;
  assert.deepEqual(calls, []);
});

test('only sequenced assistant bytes from the captured thread and turn overlap', () => {
  for (const other of [{ thread_id: 'other' }, { turn_id: 'other' }, { engine_sequence: undefined }]) {
    let state = synchronize(initialState(), liveSnapshot(3, 'left'));
    state = deliver(state, 4, 2, 'right', other);
    assert.equal(state.sessions.s.messages.map(message => message.content).join(''), 'helloleftright');
  }
  const state = deliver(synchronize(initialState(), liveSnapshot(3, 'left')), 4, 2, '', {
    type: 'terminal', data: { reason: 'completed' },
  });
  assert.equal(state.sessions.s.messages.at(-1).completed, true);
});

test('durable rows written during snapshot I/O skip duplicate events and preserve repeated text', () => {
  const snapshot = liveSnapshot(3, '');
  snapshot.messages = [
    { id: 'old', role: 'user', content: 'repeat', completed: true, source: 'durable' },
    { id: 'new', role: 'user', message_id: 'prompt', content: 'repeat', completed: true, source: 'durable' },
    { id: 'answer', role: 'assistant', message_id: 'reply', content: 'ok', completed: true, source: 'durable' },
    { id: 'tool', role: 'tool', content: 'done', completed: true, source: 'durable' },
  ];
  let state = synchronize(initialState(), snapshot);
  state = deliver(state, 4, 0, '', { type: 'user_message', data: { message_id: 'prompt', content: 'repeat' } });
  state = deliver(state, 5, 2, '', { data: { message: { message_id: 'reply', content: 'ok' } } });
  state = deliver(state, 6, 3, '', { type: 'tool_result', data: { transcript_entry_id: 'tool', content: 'done' } });
  state = deliver(state, 7, 0, '', { type: 'user_message', data: { message_id: 'third', content: 'repeat' } });
  assert.equal(state.sessions.s.cursor, 7);
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['repeat', 'repeat', 'ok', 'done', 'repeat']);
});

test('a history refresh promotes a partial before the remaining SSE frames arrive', () => {
  const snapshot = liveSnapshot(3, 'ab');
  snapshot.messages[1].message_id = 'partial';
  const durable = { id: 'saved', message_id: 'partial', role: 'assistant', content: 'abc', source: 'durable' };
  let state = synchronize(initialState(), snapshot);
  state = reducer(state, {
    type: 'SESSION_TRANSCRIPT_PAGE', id: 's', replace: true, eventCursorFence: 3,
    page: { messages: [snapshot.messages[0], durable] },
  });
  state = deliver(state, 4, 3, '', { data: { message: { message_id: 'partial', content: 'c' } } });
  assert.deepEqual(state.sessions.s.messages.map(message => message.content), ['hello', 'abc']);
  assert.equal(state.sessions.s.messages.at(-1).id, 'saved');
});

test('replay gap applies the live snapshot when transcript refresh is temporarily unavailable', async () => {
  const calls = [];
  let transcriptError = '';
  let state = reducer(initialState(), {
    type: 'SESSION_UPSERT',
    session: {
      id: 'session-1',
      workspace_label: 'project',
      cursor: 3,
      draft: 'keep this draft',
      replaying: true,
    },
  });

  const result = await synchronizeReplayGap({
    async loadSnapshot() {
      calls.push('snapshot');
      return {
        session: {
          id: 'session-1',
          workspace_label: 'project',
          status: 'waiting',
        },
        event_cursor: 41,
        messages: [],
        interactions: [{ request_id: 'question-1', kind: 'question' }],
        activity: [],
      };
    },
    applySnapshot(snapshot) {
      calls.push('apply-snapshot');
      state = reducer(state, {
        type: 'SESSION_SNAPSHOT',
        id: 'session-1',
        snapshot,
      });
    },
    async loadTranscript(snapshot) {
      calls.push('transcript');
      assert.equal(snapshot.event_cursor, 41);
      throw new Error('temporary transcript failure');
    },
    reportTranscriptFailure(error) {
      transcriptError = error.message;
    },
  });

  assert.deepEqual(calls, ['snapshot', 'apply-snapshot', 'transcript']);
  assert.deepEqual(await result.historyRefresh, { historyComplete: false });
  assert.equal(state.sessions['session-1'].cursor, 41);
  assert.equal(state.sessions['session-1'].draft, 'keep this draft');
  assert.equal(state.sessions['session-1'].interactions[0].request_id, 'question-1');
  assert.equal(state.sessions['session-1'].replaying, false);
  assert.equal(transcriptError, 'temporary transcript failure');
});

test('replay gap keeps snapshot failure fatal without reading stale history first', async () => {
  let transcriptLoads = 0;
  let reportedFailures = 0;

  await assert.rejects(synchronizeReplayGap({
    async loadSnapshot() {
      throw new Error('snapshot unavailable');
    },
    applySnapshot() {
      assert.fail('failed snapshot must not be applied');
    },
    async loadTranscript() {
      transcriptLoads += 1;
    },
    reportTranscriptFailure() {
      reportedFailures += 1;
    },
  }), /snapshot unavailable/);

  assert.equal(transcriptLoads, 0);
  assert.equal(reportedFailures, 0);
});

test('replay gap releases stream recovery before the transcript refresh completes', async () => {
  const transcript = deferred();
  const transcriptStarted = deferred();
  let cursor = 0;

  const synchronization = synchronizeReplayGap({
    async loadSnapshot() {
      return { event_cursor: 73 };
    },
    applySnapshot(snapshot) {
      cursor = snapshot.event_cursor;
    },
    loadTranscript() {
      transcriptStarted.resolve();
      return transcript.promise;
    },
  });

  await transcriptStarted.promise;
  let settled = false;
  void synchronization.then(() => {
    settled = true;
  });
  await Promise.resolve();
  try {
    assert.equal(settled, true);
    assert.equal(cursor, 73);
  } finally {
    transcript.resolve();
  }

  const recovery = await synchronization;
  assert.deepEqual(await recovery.historyRefresh, { historyComplete: true });
});

test('replay gap reports an intentionally discarded transcript as incomplete', async () => {
  let failures = 0;
  const recovery = await synchronizeReplayGap({
    async loadSnapshot() {
      return { event_cursor: 41 };
    },
    applySnapshot() {},
    async loadTranscript(snapshot) {
      assert.equal(snapshot.event_cursor, 41);
      return false;
    },
    reportTranscriptFailure() {
      failures += 1;
    },
  });

  assert.deepEqual(await recovery.historyRefresh, { historyComplete: false });
  assert.equal(failures, 0);
});

test('only the first consecutive replay gap reconnects without backoff', () => {
  assert.equal(shouldReconnectReplayGapImmediately(0), true);
  assert.equal(shouldReconnectReplayGapImmediately(1), false);
  assert.equal(shouldReconnectReplayGapImmediately(6), false);
});

test('replay transcript replacement only matches its snapshot cursor', () => {
  assert.equal(replayTranscriptFenceMatches(41, 41), true);
  assert.equal(replayTranscriptFenceMatches(41, 42), false);
  assert.equal(replayTranscriptFenceMatches(41, 40), false);
  assert.equal(replayTranscriptFenceMatches(-1, -1), false);
  assert.equal(replayTranscriptFenceMatches(41.5, 41.5), false);
});
