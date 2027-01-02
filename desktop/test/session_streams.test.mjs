import assert from 'node:assert/strict';
import { setImmediate } from 'node:timers/promises';
import test from 'node:test';

import { createSessionStreams } from '../../internal/webui/assets/session_streams.mjs';

function fixture(t, startEvents) {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls = [];
  const state = { sessions: { s: { live: true, cursor: 9 } } };
  const transport = {
    startEvents(id, cursor) {
      calls.push(['start', id, cursor]);
      return startEvents();
    },
    async stopEvents(id) { calls.push(['stop', id]); },
  };
  const streams = createSessionStreams({
    getState: () => state,
    getTransport: () => transport,
    dispatch(action) {
      calls.push([action.type, action.id]);
      if (action.snapshot) state.sessions.s.cursor = action.snapshot.event_cursor;
    },
    loadSnapshot: async () => ({ event_cursor: 12 }),
    loadTranscript: async () => {},
    loadExecutionSettings: async () => {},
    onEvent: event => calls.push(['event', event.type]),
  });
  return { streams, calls, tick: async ms => { t.mock.timers.tick(ms); await setImmediate(); } };
}

test('repeated gaps subscribe from the recovered cursor with bounded backoff, reset after open', async t => {
  let gaps = 7;
  const { streams, calls, tick } = fixture(t, async () =>
    gaps-- > 0 ? { status: 'gap', gap: { latest: 12 } } : { status: 'open' });
  const starts = () => calls.filter(([op]) => op === 'start').map(([, , cursor]) => cursor);
  streams.start('s');
  streams.start('s');
  await setImmediate();
  assert.deepEqual(starts(), [9]);
  await tick(0);
  assert.deepEqual(starts(), [9, 12]);
  for (const delay of [1000, 2000, 4000, 8000, 10000, 10000]) {
    const count = starts().length;
    await tick(delay - 1);
    assert.equal(starts().length, count);
    await tick(1);
    assert.equal(starts().length, count + 1);
    assert.equal(starts().at(-1), 12);
  }
  streams.receive({ sessionID: 's', kind: 'error', error: 'offline' });
  streams.receive({ sessionID: 's', kind: 'end' });
  await tick(499);
  assert.equal(starts().length, 8);
  await tick(1);
  assert.equal(starts().length, 9);
  assert.equal(calls.filter(([op]) => op === 'SESSION_NOTICE').length, 1);
});

test('replacing a stream fences a late open failure and closing cancels a scheduled retry', async t => {
  const pending = Promise.withResolvers();
  let first = true;
  const { streams, calls, tick } = fixture(t, () => {
    if (!first) return Promise.resolve({ status: 'open' });
    first = false;
    return pending.promise;
  });
  streams.start('s');
  streams.stop('s');
  streams.start('s');
  pending.reject(new Error('old stream'));
  await tick(1000);
  streams.receive({ sessionID: 's', kind: 'end' });
  streams.receive({ sessionID: 's', kind: 'event', event: { type: 'session.closed' } });
  streams.receive({ sessionID: 's', kind: 'error' });
  await tick(10000);
  assert.deepEqual(calls, [
    ['start', 's', 9], ['stop', 's'], ['start', 's', 9], ['event', 'session.closed'], ['stop', 's'],
  ]);
});

test('a gap on the first retry keeps the disconnect backoff', async t => {
  const results = [{ status: 'open' }, { status: 'gap', gap: { latest: 12 } }, { status: 'open' }];
  const { streams, calls, tick } = fixture(t, async () => results.shift());
  streams.start('s');
  await setImmediate();
  streams.receive({ sessionID: 's', kind: 'end' });
  await tick(500);
  await tick(999);
  assert.equal(results.length, 1);
  await tick(1);
  assert.deepEqual(calls.filter(([op]) => op === 'start'), [
    ['start', 's', 9], ['start', 's', 9], ['start', 's', 12],
  ]);
});
