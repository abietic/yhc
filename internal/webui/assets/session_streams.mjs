import { shouldReconnectReplayGapImmediately, synchronizeReplayGap } from './replay.mjs';
import { backendAvailable, isReopenedLog } from './state.mjs';

// A new binding invalidates outstanding reads and retries even when the
// session ID is reused. The renderer only needs a guard for its history page.
export function createSessionStreams({
  getState, getTransport, dispatch, loadSnapshot, loadTranscript, loadExecutionSettings, onEvent,
}) {
  const streams = new Map();

  function guard(sessionID) {
    const stream = streams.get(sessionID);
    return () => isCurrentStream(sessionID, stream);
  }

  function stopAll() {
    for (const id of streams.keys()) stop(id);
  }

  function registerStream(sessionID) {
    stop(sessionID);
    const stream = {
      opening: false,
      retries: 0,
      timer: null,
    };
    streams.set(sessionID, stream);
    return stream;
  }

  function isCurrentStream(sessionID, stream) {
    return Boolean(stream && streams.get(sessionID) === stream &&
      backendAvailable(getState()) && getState().sessions[sessionID]?.live);
  }

  function start(sessionID) {
    if (!backendAvailable(getState()) || streams.has(sessionID)) return;
    void openStream(sessionID, registerStream(sessionID));
  }

  async function openStream(sessionID, stream) {
    if (!isCurrentStream(sessionID, stream) || stream.opening) return;
    stream.opening = true;
    try {
      if (stream.reopenGap) {
        // The new log can catch up to the old cursor before the next attempt.
        if (!await recoverReplayGap(sessionID, stream, stream.reopenGap)) {
          throw new Error('event replay recovery failed');
        }
        if (!isCurrentStream(sessionID, stream)) return;
      }
      if (stream.needsSnapshot) {
        await reload(sessionID);
        if (!isCurrentStream(sessionID, stream)) return;
        stream.needsSnapshot = false;
        // Hydration deferred settings until a snapshot could leave restoring.
        // Block dispatch while loading without delaying the event subscription.
        void loadExecutionSettings(sessionID);
      }
      const after = getState().sessions[sessionID].cursor;
      const result = await getTransport().startEvents(sessionID, after);
      if (!isCurrentStream(sessionID, stream)) return;
      if (result.status === 'gap') {
        const recovered = await recoverReplayGap(sessionID, stream, { after, latest: result.gap?.latest });
        if (!recovered) throw new Error('event replay recovery failed');
        scheduleReconnect(
          sessionID,
          stream,
          shouldReconnectReplayGapImmediately(stream.retries),
        );
        return;
      }
      stream.retries = 0;
    } catch (error) {
      if (!isCurrentStream(sessionID, stream)) return;
      dispatch({
        type: 'SESSION_NOTICE',
        id: sessionID,
        notice: `Event stream disconnected: ${error.message}`,
      });
      scheduleReconnect(sessionID, stream);
    } finally {
      stream.opening = false;
    }
  }

  function scheduleReconnect(sessionID, stream, immediate = false) {
    if (!isCurrentStream(sessionID, stream) || stream.timer) return;
    const delay = immediate ? 0 : Math.min(500 * (2 ** stream.retries), 10_000);
    stream.retries = Math.min(stream.retries + 1, 6);
    stream.timer = setTimeout(() => {
      stream.timer = null;
      void openStream(sessionID, stream);
    }, delay);
  }

  function stop(sessionID) {
    const stream = streams.get(sessionID);
    if (!stream) return;
    clearTimeout(stream.timer);
    streams.delete(sessionID);
    void getTransport().stopEvents(sessionID).catch(() => {});
  }

  async function recoverReplayGap(sessionID, stream, gap) {
    if (isReopenedLog(getState().sessions[sessionID].cursor, gap)) stream.reopenGap = gap;
    dispatch({ type: 'SESSION_REPLAY_GAP', id: sessionID, gap });
    try {
      await synchronizeReplayGap({
        isCurrent: () => isCurrentStream(sessionID, stream),
        loadTranscript: (snapshot) => loadTranscript(
          sessionID,
          true,
          Number(snapshot.event_cursor || 0),
        ),
        loadSnapshot: () => loadSnapshot(sessionID),
        applySnapshot: (snapshot) => {
          const before = getState().sessions[sessionID];
          dispatch({ type: 'SESSION_SNAPSHOT', id: sessionID, snapshot, gap });
          if (stream.reopenGap) {
            if (getState().sessions[sessionID] === before) throw new Error('reopened session snapshot rejected');
            stream.reopenGap = null;
            void loadExecutionSettings(sessionID);
          }
        },
        reportTranscriptFailure: (error) => dispatch({
          type: 'SESSION_NOTICE',
          id: sessionID,
          notice: 'Live state synchronized, but saved history could not be ' +
            `refreshed: ${error.message}. Reload to retry history.`,
        }),
      });
      return true;
    } catch (error) {
      if (!isCurrentStream(sessionID, stream)) return false;
      dispatch({
        type: 'SESSION_NOTICE',
        id: sessionID,
        status: 'error',
        notice: `Replay recovery failed: ${error.message}`,
      });
      return false;
    }
  }

  async function reload(sessionID) {
    const stream = streams.get(sessionID);
    const snapshot = await loadSnapshot(sessionID);
    // Manual reload may precede the first subscription. Never transfer a
    // response across a close or a different binding for this session ID.
    if (!getState().sessions[sessionID]?.live || streams.get(sessionID) !== stream) return;
    dispatch({ type: 'SESSION_SNAPSHOT', id: sessionID, snapshot });
    if (!stream) start(sessionID);
  }

  async function hydrate(summary, { requireSnapshot = false } = {}) {
    // Reserve the stream before the first read. Closing or reattaching this
    // session invalidates all pending reads, even when its ID is reused.
    const stream = registerStream(summary.id);
    let failure;
    try {
      await loadTranscript(summary.id, true);
    } catch (error) {
      failure = error;
    }
    if (!isCurrentStream(summary.id, stream)) return;
    try {
      await reload(summary.id);
    } catch (error) {
      // Replaying from zero could briefly re-enable an already settled approval.
      // Retry the read through the existing reconnect loop, never the decision.
      stream.needsSnapshot = requireSnapshot;
      failure = error;
    }
    if (!isCurrentStream(summary.id, stream)) return;
    if (failure) {
      const current = getState().sessions[summary.id];
      dispatch({
        type: 'SESSION_NOTICE',
        id: summary.id,
        status: !stream.needsSnapshot && current?.status === 'restoring'
          ? (summary.status || 'idle')
          : '',
        notice: `Session restored without complete history: ${failure.message}`,
      });
    }
    void openStream(summary.id, stream);
    if (!stream.needsSnapshot) await loadExecutionSettings(summary.id);
  }

  function receive(payload) {
    const stream = streams.get(payload.sessionID);
    if (!isCurrentStream(payload.sessionID, stream)) return;
    if (payload.kind === 'event') {
      stream.retries = 0;
      onEvent(payload.event, payload.sessionID);
      if (payload.event.type === 'session.closed') stop(payload.sessionID);
      return;
    }
    if (payload.kind === 'error') {
      dispatch({
        type: 'SESSION_NOTICE',
        id: payload.sessionID,
        notice: `Event stream error: ${payload.error || 'unknown error'}`,
      });
    }
    scheduleReconnect(payload.sessionID, stream);
  }

  return { start, stop, stopAll, guard, hydrate, reload, receive };
}
