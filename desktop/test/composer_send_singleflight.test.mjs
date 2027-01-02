import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

import { createDraftSubmissions } from '../../internal/webui/assets/draft_submission.mjs';
import { canQueuePrompt, canSubmitTurn, initialState, reducer } from '../../internal/webui/assets/state.mjs';

const source = await readFile(new URL('../../internal/webui/assets/app.mjs', import.meta.url), 'utf8');

function productionBetween(start, end) {
  const first = source.indexOf(start);
  const last = source.indexOf(end, first);
  assert.ok(first >= 0 && last > first, `production boundary: ${start}`);
  return source.slice(first, last);
}

const bind = new Function('initialState', 'activeSession', 'reducer', 'canSubmitTurn', 'canQueuePrompt',
  'createDraftSubmissions', 'api', 'crypto', '$', 'commandCompletion', 'promptSuggestion', 'agentConversationView', 'firstSnapshot', `
  ${productionBetween('const drafts = createDraftSubmissions(', 'const sessionCreation =')}
  let state = initialState;
  let nativeSpeech;
  let persistenceEnabled = false;
  function dispatch(action) { state = reducer(state, action); }
  ${productionBetween('function updateDraft(value)', 'async function cancelQueuedPrompt(')}
  ${productionBetween('function sessionScopedError(error, sessionID)', 'function handleBackendExit()')}
  ${productionBetween('function prepareSessionHydration(', 'async function hydratePreparedSession(')}
  async function hydratePreparedSession(summary) {
    if (firstSnapshot) dispatch({ type: 'SESSION_SNAPSHOT', id: summary.id, snapshot: firstSnapshot });
  }
  async function synchronizeSession(summary, draft, durable) {
    prepareSessionHydration(summary, draft, durable);
    if (firstSnapshot) drafts.snapshot(firstSnapshot);
  }
  return { send, updateDraft, snapshot: drafts.snapshot, finish: drafts.finish, select: id => { state = { ...state, activeID: id }; }, state: () => state };
`);

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((nextResolve, nextReject) => { resolve = nextResolve; reject = nextReject; });
  return { promise, resolve, reject };
}

function fixture({ childConversationOpen = false, saved = false, queued = false, firstSnapshot } = {}) {
  const prompt = { value: '' };
  const calls = [];
  const requests = [];
  const state = {
    ...initialState(),
    activeID: 'first',
    sessions: {
      first: { id: 'first', durable: true, resumable: true, live: !saved, draft: '', ...(queued && {active_turn_id:'active',status:'running',queuedPromptRevision:0}) },
      second: { id: 'second', live: true, draft: '' },
    },
  };
  const app = bind(
    state,
    state => state.sessions[state.activeID],
    reducer,
    canSubmitTurn,
    canQueuePrompt,
    createDraftSubmissions,
    (op, input) => {
      assert.equal(op, saved ? 'attachTurn' : queued ? 'queuePrompt' : 'startTurn');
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
    firstSnapshot,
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

function acceptAttach(current) {
  const id = current.calls[0].clientTurnID;
  current.requests[0].resolve({
    status: 'turn_accepted', session: { id: 'first' }, client_turn_id: id, turn_id: id,
  });
  return id;
}

test('the initial attach snapshot can be the only rejection receipt', async () => {
  const firstSnapshot = { session: { id: 'first' }, rejected_prompt_turn_ids: [] };
  const current = fixture({ saved: true, firstSnapshot });
  current.edit('keep original');
  const sent = current.send();
  firstSnapshot.rejected_prompt_turn_ids.push(acceptAttach(current));
  await sent;
  assert.equal(current.app.state().sessions.first.draft, 'keep original');
  assert.equal(current.calls.length, 1);
});

for (const delivery of ['event', 'snapshot']) {
  test('rejected first send on saved history restores only the submitting draft via ' + delivery, async () => {
    const current = fixture({ saved: true });
    const text = '  历史首发\n保留原文  ';
    current.edit(text);
    const sent = current.send();
    current.select('second');
    current.edit('另一会话');
    const id = acceptAttach(current);
    await sent;
    const draft = () => current.app.state().sessions.first.draft;
    assert.equal(draft(), '');
    const reject = turnID => delivery === 'event'
      ? finish(current, writerRejection, turnID)
      : current.app.snapshot({ session: { id: 'first' }, rejected_prompt_turn_ids: [turnID] });
    reject('another');
    assert.equal(draft(), '');
    reject(id);
    assert.equal(draft(), text);
    assert.equal(current.app.state().sessions.second.draft, '另一会话');
    current.select('first');
    current.edit('');
    reject(id);
    assert.equal(draft(), '');
    assert.equal(current.calls.length, 1);
  });
}

test('saved first send respects edits, explicit erasure and failures after dispatch', async () => {
  for (const variant of ['pending', 'edited', 'erased', 'late', 'no receipt']) {
    const current = fixture({ saved: true });
    current.edit('original');
    const sent = current.send();
    if (variant === 'pending') current.edit('new');
    const id = acceptAttach(current);
    await sent;
    if (variant === 'edited' || variant === 'erased') current.edit('new');
    if (variant === 'erased') current.edit('');
    if (variant === 'late') finish(current, { reason: 'persistence_error' });
    current.app.snapshot({ session: { id: 'first' }, rejected_prompt_turn_ids: variant === 'no receipt' ? [] : [id] });
    assert.equal(current.app.state().sessions.first.draft, ['pending', 'edited'].includes(variant) ? 'new' : '', variant);
    assert.equal(current.calls.length, 1);
  }
});

test('an attach failure or a recovered interaction never submits the draft to the old turn', async () => {
  const current = fixture({ saved: true, firstSnapshot: {
    session: { id: 'first', status: 'idle' }, event_cursor: 5,
  } });
  current.edit('keep me');
  const failed = current.send();
  current.requests[0].reject(new Error('busy'));
  await assert.rejects(failed, /busy/);
  assert.equal(current.app.state().sessions.first.draft, 'keep me');
  const retry = current.send();
  assert.equal(current.calls[1].clientTurnID, current.calls[0].clientTurnID);
  current.requests[1].resolve({
    status: 'interaction_required', session: { id: 'first', active_turn_id: 'prior' },
    client_turn_id: current.calls[1].clientTurnID,
    interaction: { request_id: 'permission', turn_id: 'prior', kind: 'permission' },
  });
  await retry;
  const recovered = current.app.state().sessions.first;
  assert.equal(recovered.draft, 'keep me');
  assert.equal(recovered.interactions.length, 0);
  assert.equal(canSubmitTurn(recovered), true);
  assert.equal(current.calls.length, 2);
});

function queueReceipt(call, revision = 1) {
  return { session_id: call.sessionID, accepted_id: call.clientQueueID, pending: false, revision, items: [] };
}

test('queue retries reuse one identity until an edit, including after a malformed receipt', async () => {
  const current = fixture({ queued: true });
  current.edit('  keep  ');
  const first = current.send();
  current.requests[0].reject(new TypeError('offline'));
  await assert.rejects(first, /offline/);
  const retry = current.send();
  assert.deepEqual(current.calls[1], current.calls[0]);
  current.requests[1].resolve({ ...queueReceipt(current.calls[1]), pending: 0 });
  await assert.rejects(retry, /invalid response/);
  assert.equal(current.app.state().sessions.first.draft, '  keep  ');
  const last = current.send();
  assert.deepEqual(current.calls[2], current.calls[0]);
  current.requests[2].resolve(queueReceipt(current.calls[2]));
  await last;
  assert.equal(current.app.state().sessions.first.draft, '');
});

test('a late queue reply updates the revision without clearing a retyped or newer draft', async () => {
  for (const replacement of ['old', 'new']) {
    const current = fixture({ queued: true });
    current.edit('old');
    const first = current.send();
    current.edit('');
    current.edit(replacement);
    const second = current.send();
    assert.notEqual(current.calls[0].clientQueueID, current.calls[1].clientQueueID);
    current.requests[0].resolve(queueReceipt(current.calls[0], 4));
    await first;
    const session = () => current.app.state().sessions.first;
    assert.equal(session().draft, replacement);
    assert.equal(session().queuedPromptRevision, 4);
    current.requests[1].resolve(queueReceipt(current.calls[1], 3));
    await second;
    assert.equal(session().queuedPromptRevision, 4);
    assert.equal(session().draft, '');
  }
});

test('completion before admission clears once and leaves no draft to restore', async () => {
  const current = fixture();
  current.edit('done');
  const sending = current.send();
  finish(current, { reason: 'completed' });
  current.requests[0].resolve({ accepted: true });
  await sending;
  finish(current, writerRejection);
  assert.equal(current.app.state().sessions.first.draft, '');
  assert.equal(current.calls.length, 1);
});

test('an edit scheduled immediately after attach admission survives initial hydration', async () => {
  const current = fixture({ saved: true });
  current.edit('submitted');
  const sent = current.send();
  acceptAttach(current);
  queueMicrotask(() => current.edit('next'));
  await sent;
  assert.equal(current.app.state().sessions.first.draft, 'next');
});
