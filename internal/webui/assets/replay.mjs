export async function synchronizeReplayGap({
  loadTranscript,
  loadSnapshot,
  applySnapshot,
  isCurrent = () => true,
  reportTranscriptFailure = () => {},
}) {
  const snapshot = await loadSnapshot();
  if (!isCurrent()) return;
  applySnapshot(snapshot);
  const historyRefresh = Promise.resolve()
    .then(() => isCurrent() && loadTranscript(snapshot))
    .then((loaded) => ({ historyComplete: loaded !== false }))
    .catch((error) => {
      if (isCurrent()) reportTranscriptFailure(error);
      return { historyComplete: false };
    });
  return { historyRefresh };
}

export function shouldReconnectReplayGapImmediately(retries) {
  return retries === 0;
}

export function replayTranscriptFenceMatches(expectedCursor, currentCursor) {
  return Number.isSafeInteger(expectedCursor) &&
    expectedCursor >= 0 &&
    currentCursor === expectedCursor;
}
