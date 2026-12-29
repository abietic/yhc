import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

import { canClearSubmittedDraft } from '../../internal/webui/assets/state.mjs';

const source = await readFile(new URL('../../internal/webui/assets/app.mjs', import.meta.url), 'utf8');

function productionBetween(start, end) {
  const first = source.indexOf(start);
  const last = source.indexOf(end, first);
  assert.ok(first >= 0 && last > first, `production boundary: ${start}`);
  return source.slice(first, last);
}

const bind = new Function('initialState', 'activeSession', 'reducer', 'canSubmitTurn', 'canQueuePrompt',
  'canClearSubmittedDraft', 'api', 'crypto', '$', 'commandCompletion', 'promptSuggestion', 'agentConversationView', `
  const attachAttempts = new Map();
  const queueAttempts = new Map();
  const turnDraftAttempts = new Map();
  let state = initialState;
  let nativeSpeech;
  let persistenceEnabled = false;
  function dispatch(action) { state = reducer(state, action); }
  ${productionBetween('function updateDraft(value)', 'async function send(event)')}
  ${productionBetween('async function send(event)', 'async function cancel()')}
  ${productionBetween('function sessionScopedError(error, sessionID)', 'function handleBackendExit()')}
  return { send, updateDraft, snapshot: value => settleSnapshotDraft(value), finish: event => settleTurnDraft(event), select: id => { state = { ...state, activeID: id }; }, state: () => state };
`);

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((nextResolve, nextReject) => { resolve = nextResolve; reject = nextReject; });
  return { promise, resolve, reject };
}

function fixture({ childConversationOpen = false } = {}) {
  const prompt = { value: '' };
  const calls = [];
  const requests = [];
  const initialState = {
    activeID: 'first',
    sessions: {
      first: { id: 'first', live: true, draft: '' },
      second: { id: 'second', live: true, draft: '' },
    },
  };
  const app = bind(
    initialState,
    state => state.sessions[state.activeID],
    (state, action) => action.type === 'SESSION_DRAFT'
      ? { ...state, sessions: { ...state.sessions, [action.id]: { ...state.sessions[action.id], draft: action.draft } } }
      : state,
    current => current.live,
    () => false,
    canClearSubmittedDraft,
    (op, input) => {
      assert.equal(op, 'startTurn');
      calls.push(input);
      const request = deferred();
      requests.push(request);
      return request.promise;
    },
    { randomUUID: () => `fixture-turn-${calls.length + 1}` },
    id => { assert.equal(id, 'prompt'); return prompt; },
    { dismiss() {} },
    { dismiss() {} },
    { isOpen: () => childConversationOpen },
  );
  const event = { preventDefault() {} };
  return {
    app,
    calls,
    requests,
    prompt,
    send: () => app.send(event),
    edit(value) { prompt.value = value; app.updateDraft(value); },
    select(id) { app.select(id); },
  };
}

test('a read-only child conversation cannot submit or clear the parent draft', async () => {
  const current = fixture({ childConversationOpen: true });
  current.edit('Draft X');
  await current.send();
  assert.equal(current.calls.length, 0);
  assert.equal(current.app.state().sessions.first.draft, 'Draft X');
});

test('ordinary Send admits one unchanged live-session draft until its request settles', async () => {
  const current = fixture();
  current.edit('Draft X');
  const first = current.send();
  const duplicate = current.send();
  assert.equal(current.calls.length, 1);
  current.requests[0].resolve({ accepted: true });
  await Promise.all([first, duplicate]);
  assert.equal(current.app.state().sessions.first.draft, '');
});

test('a failed ordinary Send retains its draft and releases it for an explicit retry', async () => {
  const current = fixture();
  current.edit('Draft X');
  const first = current.send();
  current.requests[0].reject(new Error('fixture failure'));
  await assert.rejects(first, /fixture failure/);
  assert.equal(current.app.state().sessions.first.draft, 'Draft X');
  const retry = current.send();
  assert.equal(current.calls.length, 2);
  current.requests[1].resolve({ accepted: true });
  await retry;
  assert.equal(current.app.state().sessions.first.draft, '');
});

test('editing revokes the old clear right and permits a distinct follow-up Send', async () => {
  const current = fixture();
  current.edit('Draft X');
  const first = current.send();
  current.edit('Draft Y');
  const second = current.send();
  assert.equal(current.calls.length, 2);
  current.requests[0].resolve({ accepted: true });
  await first;
  assert.equal(current.app.state().sessions.first.draft, 'Draft Y');
  current.requests[1].resolve({ accepted: true });
  await second;
  assert.equal(current.app.state().sessions.first.draft, '');
});

test('ordinary Send stays isolated by session', async () => {
  const current = fixture();
  current.edit('Draft X');
  const first = current.send();
  current.select('second');
  current.edit('Draft X');
  const second = current.send();
  assert.equal(current.calls.length, 2);
  current.requests[0].resolve({ accepted: true });
  current.requests[1].resolve({ accepted: true });
  await Promise.all([first, second]);
  assert.equal(current.app.state().sessions.first.draft, '');
  assert.equal(current.app.state().sessions.second.draft, '');
});

function finish(current, data, turnID = current.calls[0].clientTurnID) {
  current.app.finish({ type: 'turn.finished', session_id: 'first', turn_id: turnID, data });
}

const writerRejection = { reason: 'persistence_error', prompt_rejected: true };

test('a failed recovery restores only the prompt the engine never received', async () => {
  const current = fixture();
  current.edit('keep this draft');
  const sent = current.send();
  current.requests[0].resolve({ accepted: true });
  await sent;
  finish(current, { reason: 'hook_stopped', prompt_rejected: true });
  assert.equal(current.app.state().sessions.first.draft, 'keep this draft');
  assert.equal(current.calls.length, 1);
});

for (const early of [true, false]) {
  test('a writer rejection keeps the original local draft ' + (early ? 'before' : 'after') + ' admission reply', async () => {
    const current = fixture();
    const text = '  原文\n保留  ';
    current.edit(text);
    const sent = current.send();
    if (early) finish(current, writerRejection);
    current.requests[0].resolve({ accepted: true });
    await sent;
    current.select('second');
    current.edit('另一会话');
    if (!early) finish(current, writerRejection);
    assert.equal(current.app.state().sessions.first.draft, text);
    assert.equal(current.app.state().sessions.second.draft, '另一会话');
    assert.equal(current.calls.length, 1);
    current.select('first');
    current.edit('');
    finish(current, writerRejection);
    assert.equal(current.app.state().sessions.first.draft, '');
  });
}

test('late errors, other turns and edits never restore an old prompt', async () => {
  for (const variant of ['late', 'edit', 'erase', 'other', 'complete']) {
    const current = fixture();
    current.edit('old');
    const sent = current.send();
    current.requests[0].resolve({ accepted: true });
    await sent;
    if (variant === 'edit' || variant === 'erase') current.edit('new');
    if (variant === 'erase') current.edit('');
    if (variant === 'other') finish(current, writerRejection, 'unrelated');
    else if (variant === 'late') finish(current, { reason: 'persistence_error', error: 'Reopen the session' });
    else {
      if (variant === 'complete') finish(current, { reason: 'completed' });
      finish(current, writerRejection);
    }
    assert.equal(current.app.state().sessions.first.draft, variant === 'edit' ? 'new' : '', variant);
  }
});

test('snapshot after a replay gap restores only a confirmed untouched local submission', async () => {
  for (const variant of ['lost', 'early', 'other', 'missing', 'edit', 'erase', 'newer']) {
    const current = fixture();
    const text = '  重连后恢复\n原文  ';
    current.edit(text);
    const sent = current.send();
    const id = current.calls[0].clientTurnID;
    const snapshot = {
      session: { id: 'first', status: 'error', last_error: 'Reopen the session' },
      rejected_prompt_turn_ids: [id, 'later'],
    };
    if (variant === 'early') current.app.snapshot(snapshot);
    current.requests[0].resolve({ accepted: true });
    await sent;
    if (variant !== 'early') assert.equal(current.app.state().sessions.first.draft, '');
    if (variant === 'edit' || variant === 'erase') current.edit('replacement');
    if (variant === 'erase') current.edit('');
    if (variant === 'missing') delete snapshot.rejected_prompt_turn_ids;
    if (variant === 'other') snapshot.rejected_prompt_turn_ids = ['another'];
    if (variant === 'newer') {
      current.edit('next');
      const next = current.send();
      current.requests[1].resolve({ accepted: true });
      await next;
    }
    current.select('second');
    current.edit('另一项目');
    current.app.snapshot(snapshot);
    current.app.snapshot(snapshot);
    const expected = ['lost', 'early'].includes(variant) ? text : variant === 'edit' ? 'replacement' : '';
    assert.equal(current.app.state().sessions.first.draft, expected, variant);
    assert.equal(current.app.state().sessions.second.draft, '另一项目');
    assert.equal(current.calls.length, variant === 'newer' ? 2 : 1);
  }
});
