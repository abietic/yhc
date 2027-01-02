import { canClearSubmittedDraft, sameQueueAttempt } from './state.mjs';

// Each renderer owns its attempts. Editing (even back to the same text) or
// closing the session here revokes every outstanding claim on its draft.
export function createDraftSubmissions({ getSession, dispatch, request, newID }) {
  const attachments = new Map();
  const queues = new Map();
  const turns = new Map();

  function forget(id) {
    attachments.delete(id);
    queues.delete(id);
    turns.delete(id);
  }

  // The admission reply and turn.finished can arrive in either order. Only
  // restore a cleared draft when the server confirms non-dispatch.
  function settle(id, attempt, rejected) {
    attempt.finished = true;
    if (rejected || attempt.accepted) turns.delete(id);
    if (rejected && attempt.accepted && getSession(id)?.draft === '') {
      dispatch({ type: 'SESSION_DRAFT', id, draft: attempt.draft });
    }
  }

  function finish(event) {
    if (event.type !== 'turn.finished') return;
    const attempt = turns.get(event.session_id);
    if (attempt && attempt.clientTurnID === event.turn_id) {
      settle(event.session_id, attempt, event.data?.prompt_rejected === true);
    }
  }

  function snapshot({ session: { id }, rejected_prompt_turn_ids: rejected }) {
    const attempt = turns.get(id);
    if (attempt && Array.isArray(rejected) && rejected.includes(attempt.clientTurnID)) {
      settle(id, attempt, true);
    }
  }

  async function start({ id, draft }, prompt) {
    const pending = turns.get(id);
    if (pending && !pending.accepted) return;
    const attempt = { prompt, clientTurnID: newID(), draft };
    turns.set(id, attempt);
    try {
      await request('startTurn', { sessionID: id, prompt, clientTurnID: attempt.clientTurnID });
      if (canClearSubmittedDraft(turns.get(id), attempt, getSession(id)?.draft)) {
        attempt.accepted = true;
        dispatch({ type: 'SESSION_DRAFT', id, draft: '' });
      }
    } finally {
      if ((!attempt.accepted || attempt.finished) && turns.get(id) === attempt) turns.delete(id);
    }
  }

  // Queue and saved-session retries must reuse the original request identity.
  function retryable(attempts, id, prompt, idKey) {
    const previous = attempts.get(id);
    if (previous?.prompt === prompt) return previous;
    const attempt = { prompt, [idKey]: newID() };
    attempts.set(id, attempt);
    return attempt;
  }

  async function queue(id, prompt) {
    const attempt = retryable(queues, id, prompt, 'clientQueueID');
    const response = await request('queuePrompt', { sessionID: id, prompt, clientQueueID: attempt.clientQueueID });
    if (response?.session_id !== id ||
      response.accepted_id !== attempt.clientQueueID ||
      typeof response.pending !== 'boolean' ||
      !Number.isSafeInteger(response.revision) || response.revision < 0 ||
      !Array.isArray(response.items)) {
      throw new Error('Queue admission returned an invalid response.');
    }
    dispatch({ type: 'SESSION_QUEUE_SYNC', id, revision: response.revision, items: response.items });
    if (!sameQueueAttempt(queues.get(id), attempt)) return;
    if (getSession(id)?.draft.trim() === prompt) {
      dispatch({ type: 'SESSION_DRAFT', id, draft: '' });
    }
    queues.delete(id);
  }

  async function attach(id, prompt, hydrate) {
    const attempt = retryable(attachments, id, prompt, 'clientTurnID');
    const { clientTurnID } = attempt;
    dispatch({ type: 'ATTACH_STARTED', id });
    const response = await request('attachTurn', { sessionID: id, prompt, clientTurnID });
    if (response?.status === 'turn_accepted') {
      const pending = getSession(id);
      const clearDraft = canClearSubmittedDraft(attachments.get(id), attempt, pending?.draft);
      dispatch({ type: 'ATTACH_ACCEPTED', id, clientTurnID, clearDraft, response });
      // The first snapshot can already contain a rejection. Transfer the
      // original text only after the reducer has accepted the binding.
      if (clearDraft && pending.activation === 'attaching' && getSession(id)?.live) {
        turns.set(id, { clientTurnID: response.turn_id, draft: pending.draft, accepted: true });
      }
    } else if (response?.status === 'interaction_required') {
      dispatch({ type: 'ATTACH_INTERACTION_REQUIRED', id, clientTurnID, response });
    } else {
      throw new Error('Attach turn returned an invalid response.');
    }
    const attached = getSession(id);
    if (!attached?.live || attached.activation === 'attaching') {
      throw new Error('Attach turn returned a mismatched response.');
    }
    attachments.delete(id);
    // Prepare the binding before yielding. A later edit must win over this draft.
    return hydrate(response, attached.draft);
  }

  return { forget, finish, snapshot, start, queue, attach };
}
