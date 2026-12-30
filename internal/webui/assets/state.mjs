import { replayTranscriptFenceMatches } from './replay.mjs';
import { canReadTaskExplorer, normalizeTaskExplorerSnapshot } from './task_explorer.mjs';

export const BACKEND_UNAVAILABLE_NOTICE =
  'Backend stopped unexpectedly. Restart YHC to reconnect.';

export const initialState = () => ({
  backendAvailable: true,
  sessions: {},
  activeID: null,
});

export const backendAvailable = (state) => state?.backendAvailable !== false;

const executionDefaults = (execution = {}) => ({
  confirmed: false,
  status: 'idle',
  requestID: 0,
  model: '',
  models: [],
  reasoningEffort: 'default',
  reasoningEffortSupported: false,
  reasoningEffortOptions: ['default'],
  permissionMode: 'default',
  permissionModeOptions: [],
  dispatchBlock: null,
  error: '',
  ...execution,
});

const privatePathKeys = new Set([
  'c' + 'wd',
  'transcript_' + 'dir',
  'repository_' + 'root',
  'workspace_' + 'path',
]);
const MAX_SETTLED_TURNS = 64;
const tasksDefaults = (tasks = {}) => ({
  status: tasks.status || 'idle', requestID: tasks.requestID || 0,
  snapshot: tasks.snapshot || null, error: tasks.error || '', stale: tasks.stale === true,
});

function withoutPrivatePaths(value) {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return value;
  return Object.fromEntries(Object.entries(value).filter(([key]) => !privatePathKeys.has(key)));
}

export function reducer(state, action) {
  if (!backendAvailable(state) && ![
    'SESSION_SELECT',
    'WORKBENCH_HOME',
    'SESSION_DRAFT',
  ].includes(action.type)) {
    return state;
  }
  switch (action.type) {
    case 'BACKEND_UNAVAILABLE':
      return containBackendFailure(state);
    case 'SESSION_UPSERT':
      return upsertSession(state, action.session);
    case 'SESSION_SELECT':
      return state.sessions[action.id] ? { ...state, activeID: action.id } : state;
    case 'WORKBENCH_HOME':
      // Empty string is an explicit presentation selection; null means no
      // selection yet. Neither closes, cancels or detaches a runtime session.
      return { ...state, activeID: '' };
    case 'SESSION_REMOVE':
      return removeSession(state, action.id);
    case 'SESSION_NOTICE':
      return updateSession(state, action.id, (session) => ({
        ...session,
        notice: action.notice || '',
        status: action.status || session.status,
      }));
    case 'SESSION_REPLAY_GAP':
      return updateSession(state, action.id, (session) => ({
        ...session,
        replaying: true,
        execution: isReopenedLog(session.cursor, action.gap)
          ? executionDefaults({ status: 'loading' }) : session.execution,
        notice: 'Event history expired; rebuilding from the runtime snapshot.',
      }));
    case 'SESSION_SNAPSHOT':
      return applySnapshot(state, action.id, action.snapshot, action.gap);
    case 'SESSION_TRANSCRIPT_PAGE':
      return applyTranscriptPage(
        state,
        action.id,
        action.page,
        action.replace,
        action.eventCursorFence,
      );
    case 'DURABLE_SESSION_PAGE':
      return applyDurableSessionPage(state, action.sessions);
    case 'SESSION_REVIEW_LOADING':
      return beginReview(state, action);
    case 'SESSION_REVIEW_SUCCESS':
      return settleReview(state, action, false);
    case 'SESSION_REVIEW_FAILED':
      return settleReview(state, action, true);
    case 'SESSION_TASKS_LOADING':
      return beginTasks(state, action);
    case 'SESSION_TASKS_SUCCESS':
      return settleTasks(state, action, false);
    case 'SESSION_TASKS_FAILED':
      return settleTasks(state, action, true);
    case 'EXECUTION_SETTINGS_LOADING':
      return beginExecutionSettings(state, action);
    case 'EXECUTION_SETTINGS_SUCCESS':
      return settleExecutionSettings(state, action, false);
    case 'EXECUTION_SETTINGS_FAILED':
      return settleExecutionSettings(state, action, true);
    case 'ATTACH_STARTED':
      return beginAttach(state, action);
    case 'ATTACH_ACCEPTED':
      return settleAttach(state, action, 'turn_accepted');
    case 'ATTACH_INTERACTION_REQUIRED':
      return settleAttach(state, action, 'interaction_required');
    case 'ATTACH_FAILED':
      return settleAttach(state, action, 'failed');
    case 'DURABLE_IMPORT_STARTED':
      return beginDurableImport(state, action);
    case 'DURABLE_IMPORT_COMPLETED':
      return settleDurableImport(state, action, false);
    case 'DURABLE_IMPORT_FAILED':
      return settleDurableImport(state, action, true);
    case 'SESSION_DRAFT':
      return updateSession(state, action.id, (session) => ({
        ...session,
        draft: action.draft,
      }));
    case 'SESSION_QUEUE_SYNC':
      return updateSession(state, action.id, (session) => {
        const revision = queueProjectionRevision(action.revision);
        if (revision < session.queuedPromptRevision) return session;
        return {
          ...session,
          queuedPromptRevision: revision,
          queuedPrompts: queuedPromptQueue(action.items),
        };
      });
    case 'INTERACTION_DRAFT_UPDATE':
      if (!hasPendingInteraction(state.sessions[action.id], action.requestID)) return state;
      return updateSession(state, action.id, (session) => ({
        ...session,
        interactionForms: { ...session.interactionForms, [action.requestID]: {
          ...interactionDraft(session, action.requestID), ...action.patch,
          answers: Object.fromEntries(Object.entries({
            ...interactionDraft(session, action.requestID).answers, ...(action.patch?.answers || {}),
          }).map(([questionID, answer]) => [questionID, {
            optionIDs: Array.isArray(answer?.optionIDs) ? answer.optionIDs : [],
            text: typeof answer?.text === 'string' ? answer.text : '',
          }])),
          planReview: { ...interactionDraft(session, action.requestID).planReview, ...(action.patch?.planReview || {}) },
        } },
      }));
    case 'INTERACTION_PLAN_LOADING':
      if (!hasPendingInteraction(state.sessions[action.id], action.requestID)) return state;
      return updateSession(state, action.id, (session) => ({
        ...session,
        interactionForms: { ...session.interactionForms, [action.requestID]: {
          ...interactionDraft(session, action.requestID), planReview: { ...interactionDraft(session, action.requestID).planReview, status: 'loading', error: '' },
        } },
      }));
    case 'INTERACTION_PLAN_SUCCESS':
    case 'INTERACTION_PLAN_FAILED':
      if (!hasPendingInteraction(state.sessions[action.id], action.requestID)) return state;
      return updateSession(state, action.id, (session) => {
        const draft = interactionDraft(session, action.requestID);
        const review = action.type === 'INTERACTION_PLAN_SUCCESS'
          ? validatedPlanReview(session, action.requestID, action.review)
          : null;
        return {
          ...session,
          interactionForms: { ...session.interactionForms, [action.requestID]: {
            ...draft,
            planReview: review
              ? { ...draft.planReview, ...review, status: 'ready', error: '' }
              : {
                ...draft.planReview,
                status: 'error',
                error: String(action.error || (
                  action.type === 'INTERACTION_PLAN_SUCCESS'
                    ? 'Plan review response was invalid.'
                    : 'Plan review failed.'
                )),
              },
          } },
        };
      });
    case 'INTERACTION_SUBMITTING':
      if (!hasPendingInteraction(state.sessions[action.id], action.requestID)) return state;
      return updateSession(state, action.id, (session) => ({
        ...session,
        resolvingRequestID: action.requestID,
        interactionForms: { ...session.interactionForms, [action.requestID]: { ...interactionDraft(session, action.requestID), submitting: true, error: '' } },
      }));
    case 'INTERACTION_SUBMIT_FAILED':
      if (!hasPendingInteraction(state.sessions[action.id], action.requestID)) return state;
      return updateSession(state, action.id, (session) => ({
        ...session,
        resolvingRequestID: '',
        interactionForms: { ...session.interactionForms, [action.requestID]: { ...interactionDraft(session, action.requestID), submitting: false, error: String(action.error || 'Interaction submission failed.') } },
      }));
    case 'EVENT':
      return applyEvent(state, action.event);
    default:
      return state;
  }
}

function containBackendFailure(state) {
  return {
    ...state,
    backendAvailable: false,
    sessions: Object.fromEntries(Object.entries(state.sessions).map(([id, session]) => [
      id,
      projectBackendUnavailableSession(session),
    ])),
  };
}

function projectBackendUnavailableSession(session) {
  return sessionDefaults({
    ...session,
    status: 'offline',
    active_turn_id: '',
    interactions: [],
    queuedPrompts: [],
    queuedPromptRevision: 0,
    interactionForms: {},
    attention: false,
    replaying: false,
    live: false,
    activation: 'detached',
    resolvingRequestID: '',
    notice: BACKEND_UNAVAILABLE_NOTICE,
    review: {
      ...session.review,
      status: 'idle',
      requestID: 0,
      error: '',
    },
    tasks: tasksDefaults(),
    execution: executionDefaults({
      ...session.execution,
      status: 'idle',
      requestID: 0,
      error: '',
    }),
  });
}

function sessionDefaults(session) {
  const publicSession = withoutPrivatePaths(session || {});
  const review = {
    status: 'idle',
    requestID: 0,
    ignoreWhitespace: false,
    generatedAt: '',
    sources: [],
    error: '',
    ...withoutPrivatePaths(publicSession.review || {}),
  };
  const normalized = {
    id: '',
    title: 'Untitled',
    workspace_label: '',
    status: 'idle',
    active_turn_id: '',
    settledTurnIDs: [],
    messages: [],
    interactions: [],
    queuedPrompts: [],
    queuedPromptRevision: 0,
    interactionForms: {},
    activity: [],
    cursor: 0,
    snapshotStream: null,
    snapshotRows: null,
    attention: false,
    replaying: false,
    transcriptNextCursor: '',
    transcriptHasMore: false,
    transcriptHistoryComplete: false,
    draft: '',
    durable: false,
    resumable: false,
    import_required: false,
    live: false,
    activation: 'detached',
    git_branch: '',
    resolvingRequestID: '',
    notice: '',
    ...publicSession,
    review,
    execution: executionDefaults(publicSession.execution),
  };
  const settledTurnIDs = [...new Set(
    (Array.isArray(normalized.settledTurnIDs) ? normalized.settledTurnIDs : [])
      .filter((id) => typeof id === 'string' && id.length > 0 && id.length <= 512),
  )].slice(-MAX_SETTLED_TURNS);
  return {
    ...normalized,
    savedQuestionAtEnd: !normalized.live && Boolean(normalized.savedQuestionAtEnd),
    tasks: canReadTaskExplorer(normalized) ? tasksDefaults(publicSession.tasks) : tasksDefaults(),
    import_required: Boolean(normalized.import_required),
    queuedPrompts: queuedPromptQueue(normalized.queuedPrompts),
    queuedPromptRevision: Math.max(0, queueProjectionRevision(normalized.queuedPromptRevision)),
    settledTurnIDs,
    activation: sessionActivation(normalized),
  };
}

function sessionActivation(session = {}) {
  if (session?.live) {
    return session.activation === 'interaction_required'
      ? 'interaction_required'
      : 'live';
  }
  if (['attaching', 'failed', 'importing'].includes(session?.activation)) {
    return session.activation;
  }
  return 'detached';
}

function beginExecutionSettings(state, action) {
  return updateSession(state, action.id, (session) => ({
    ...session,
    execution: executionDefaults({
      ...session.execution,
      status: action.mutation ? 'updating' : 'loading',
      requestID: action.requestID,
      error: '',
    }),
  }));
}

function settleExecutionSettings(state, action, failed) {
  const current = state.sessions[action.id];
  if (!current || current.execution?.requestID !== action.requestID) return state;
  if (failed) {
    return updateSession(state, action.id, (session) => ({
      ...session,
      execution: executionDefaults({
        ...session.execution,
        // A failed refresh or PATCH retains the last confirmed settings.
        // Some embedded hosts explicitly lack this optional controller.
        status: session.execution.status === 'loading' && !session.execution.confirmed && !action.unsupported
          ? 'unverified' : 'error',
        error: String(action.error || 'Execution settings failed.'),
      }),
    }));
  }
  const response = action.response || {};
  return updateSession(state, action.id, (session) => ({
    ...session,
    execution: executionDefaults({
      ...session.execution,
      status: 'ready',
      confirmed: true,
      model: typeof response.model === 'string' ? response.model : '',
      models: Array.isArray(response.models) ? response.models : [],
      reasoningEffort: typeof response.reasoning_effort === 'string'
        ? response.reasoning_effort
        : 'default',
      reasoningEffortSupported: Boolean(response.reasoning_effort_supported),
      reasoningEffortOptions: Array.isArray(response.reasoning_effort_options)
        ? response.reasoning_effort_options
        : ['default'],
      permissionMode: typeof response.permission_mode === 'string'
        ? response.permission_mode
        : 'default',
      permissionModeOptions: Array.isArray(response.permission_mode_options)
        ? response.permission_mode_options
        : [],
      dispatchBlock: response.dispatch_block || null,
      error: '',
    }),
  }));
}

function detachedAttachEligible(session) {
  return Boolean(
    session?.durable && session.resumable && !session.import_required && !session.live,
  ) &&
    ['detached', 'failed'].includes(sessionActivation(session)) &&
    !['offline', 'restoring', 'archived'].includes(session.status);
}

export function canImportDurableSession(session) {
  return Boolean(
    session?.durable && session.import_required && !session.live &&
    sessionActivation(session) === 'detached' &&
    !['offline', 'restoring'].includes(session.status),
  );
}

function beginDurableImport(state, action) {
  const current = state.sessions[action.id];
  if (!canImportDurableSession(current)) return state;
  return updateSession(state, action.id, (session) => ({
    ...session,
    activation: 'importing',
    status: 'importing',
    notice: 'Importing legacy session…',
  }));
}

function settleDurableImport(state, action, failed) {
  const current = state.sessions[action.id];
  if (!current || sessionActivation(current) !== 'importing') return state;
  if (failed) {
    return updateSession(state, action.id, (session) => ({
      ...session,
      activation: 'detached',
      status: 'import required',
      notice: String(action.error || 'Legacy session import failed.'),
    }));
  }
  return updateSession(state, action.id, (session) => ({
    ...session,
    activation: 'detached',
    status: 'archived',
    resumable: false,
    import_required: false,
    notice: 'Import completed. Refreshing canonical session metadata…',
  }));
}

function beginAttach(state, action) {
  const current = state.sessions[action.id];
  if (!detachedAttachEligible(current)) return state;
  return updateSession(state, action.id, (session) => ({
    ...session,
    live: false,
    activation: 'attaching',
    active_turn_id: '',
    notice: 'Attaching saved session…',
  }));
}

// Only a 409 for the current cursor proves that the same session ID
// now refers to a shorter event log. Invalidate outstanding reads at once.
export function isReopenedLog(cursor, gap) {
  return gap?.after === cursor && Number.isSafeInteger(gap?.latest) &&
    gap.latest >= 0 && gap.latest < cursor;
}

function resetEventLog(session) {
  return {
    ...session,
    cursor: 0,
    snapshotStream: null,
    snapshotRows: null,
    settledTurnIDs: [],
    queuedPrompts: [],
    queuedPromptRevision: 0,
  };
}

function settleAttach(state, action, outcome) {
  const current = state.sessions[action.id];
  if (!current || sessionActivation(current) !== 'attaching') return state;
  const response = action.response || {};
  if (outcome === 'failed') {
    return updateSession(state, action.id, (session) => ({
      ...session,
      live: false,
      activation: 'failed',
      active_turn_id: '',
      status: session.resumable ? 'saved' : 'archived',
      notice: String(action.error || 'Could not attach saved session.'),
    }));
  }
  if (response.status !== outcome || response.session?.id !== action.id) return state;
  if (action.clientTurnID && response.client_turn_id !== action.clientTurnID) return state;
  if (outcome === 'turn_accepted' && !response.turn_id) return state;
  if (outcome === 'interaction_required' &&
    (!response.interaction?.request_id || !response.interaction?.turn_id ||
      !response.interaction?.kind ||
      response.session?.active_turn_id !== response.interaction.turn_id)) {
    return state;
  }
  return updateSession(state, action.id, (session) => {
    const attached = {
      ...resetEventLog(session),
      ...response.session,
      execution: executionDefaults(),
      live: true,
      activation: outcome === 'turn_accepted' ? 'live' : 'interaction_required',
    };
    if (outcome === 'turn_accepted') {
      return {
        ...attached,
        draft: action.clearDraft === false ? session.draft : '',
        status: 'running',
        active_turn_id: response.turn_id,
        notice: 'Agent is working.',
      };
    }
    // Attach receipts are idempotent. Another client may already have answered
    // this request, so only the live snapshot can expose a decision or cancel.
    return {
      ...attached,
      status: 'restoring',
      active_turn_id: '',
      interactions: [],
      interactionForms: {},
      attention: false,
      notice: 'Checking pending decisions…',
    };
  });
}

export function savedHistoryNotice(session, fallback = 'Saved session. Send a message to continue.') {
  if (!session.resumable) return 'This durable session is available as read-only history.';
  // A catalog entry can still say running after a crash. Another process
  // might also own a live turn. Describe only the loaded transcript.
  if (session.savedQuestionAtEnd) {
    return 'No reply saved. This turn may be running or interrupted.';
  }
  return fallback;
}

function applyDurableSessionPage(state, rows) {
  const sessions = { ...state.sessions };
  let firstID = '';
  for (const incoming of Array.isArray(rows) ? rows : []) {
    if (!incoming?.id) continue;
    firstID ||= incoming.id;
    const existing = sessions[incoming.id];
    const current = sessionDefaults(existing || {
      id: incoming.id,
    });
    const importRequired = current.live ? false : Boolean(incoming.import_required);
    const resumable = current.live
      ? Boolean(current.resumable || incoming.resumable)
      : Boolean(incoming.resumable && !importRequired);
    const merged = sessionDefaults({
      ...current,
      ...incoming,
      durable: true,
      resumable,
      import_required: importRequired,
      live: current.live,
    });
    if (current.live) {
      for (const field of [
        'status',
        'active_turn_id',
        'last_error',
        'attention',
        'draft',
        'messages',
        'interactions',
        'interactionForms',
        'activity',
        'execution',
        'review',
        'live',
        'notice',
      ]) {
        merged[field] = current[field];
      }
    } else {
      merged.status = importRequired
        ? 'import required'
        : (resumable ? 'saved' : 'archived');
      merged.active_turn_id = '';
      merged.attention = false;
      merged.live = false;
      merged.activation = current.activation === 'importing' && importRequired
        ? 'importing'
        : 'detached';
      merged.execution = executionDefaults();
      merged.notice = merged.activation === 'importing'
        ? current.notice
        : (importRequired
          ? 'Import this legacy session before continuing.'
          : (resumable
            ? savedHistoryNotice(merged, 'Saved session. Select it to view history.')
            : 'This catalog entry is available as read-only history.'));
    }
    sessions[incoming.id] = merged;
  }
  return {
    ...state,
    activeID: state.activeID ?? (firstID || null),
    sessions,
  };
}

function upsertSession(state, incoming) {
  if (!incoming?.id) return state;
  const current = state.sessions[incoming.id];
  const session = sessionDefaults({
    ...current,
    ...incoming,
    tasks: current?.tasks,
    review: {
      ...(current?.review || {}),
      ...(incoming.review || {}),
    },
  });
  if (current?.live && !session.live) session.execution = executionDefaults();
  return {
    ...state,
    activeID: state.activeID ?? session.id,
    sessions: { ...state.sessions, [session.id]: session },
  };
}

function beginReview(state, action) {
  return updateSession(state, action.id, (session) => ({
    ...session,
    review: {
      ...session.review,
      status: 'loading',
      requestID: action.requestID,
      ignoreWhitespace: Boolean(action.ignoreWhitespace),
      error: '',
    },
  }));
}

function beginTasks(state, action) {
  if (!canReadTaskExplorer(state.sessions[action.id], backendAvailable(state)) ||
      !Number.isSafeInteger(action.requestID) || action.requestID <= 0) return state;
  return updateSession(state, action.id, (session) => ({
    ...session,
    tasks: tasksDefaults({ ...session.tasks, status: 'loading', requestID: action.requestID, error: '', stale: false }),
  }));
}

function settleTasks(state, action, failed) {
  const current = state.sessions[action.id];
  if (!canReadTaskExplorer(current, backendAvailable(state)) ||
      current.tasks.status !== 'loading' || current.tasks.requestID !== action.requestID) return state;
  let snapshot = current.tasks.snapshot;
  let error = failed ? String(action.error || 'Task overview failed.') : '';
  if (!failed) {
    try { snapshot = normalizeTaskExplorerSnapshot(action.response, action.id); }
    catch (failure) { error = failure.message; }
  }
  return updateSession(state, action.id, (session) => ({
    ...session,
    tasks: tasksDefaults({
      status: error ? 'error' : 'ready', requestID: 0, snapshot,
      error: [...error].slice(0, 512).join(''), stale: session.tasks.stale || Boolean(error && snapshot),
    }),
  }));
}

function settleReview(state, action, failed) {
  const current = state.sessions[action.id];
  if (!current || current.review?.requestID !== action.requestID) return state;
  const response = action.response || {};
  return updateSession(state, action.id, (session) => ({
    ...session,
    review: {
      ...session.review,
      status: failed ? 'error' : 'ready',
      generatedAt: failed
        ? session.review.generatedAt
        : (response.generated_at || ''),
      sources: failed
        ? session.review.sources
        : (Array.isArray(response.sources)
          ? response.sources.map((source) => withoutPrivatePaths(source))
          : []),
      error: failed ? String(action.error || 'Review failed.') : '',
    },
  }));
}

function updateSession(state, id, update) {
  const current = state.sessions[id];
  if (!current) return state;
  return {
    ...state,
    sessions: { ...state.sessions, [id]: sessionDefaults(update(current)) },
  };
}

function removeSession(state, id) {
  if (!state.sessions[id]) return state;
  const sessions = { ...state.sessions };
  delete sessions[id];
  const activeID = state.activeID === id
    ? Object.keys(sessions)[0] || null
    : state.activeID;
  return { ...state, sessions, activeID };
}

function snapshotMessage(message) {
  return {
    id: message.id || '',
    messageID: message.message_id || '',
    role: message.role || 'assistant',
    content: String(message.content || ''),
    reasoningContent: String(message.reasoning_content || ''),
    toolCalls: Array.isArray(message.tool_calls) ? message.tool_calls : [],
    toolCallID: message.tool_call_id || '',
    toolName: message.tool_name || '',
    turnID: message.turn_id || '',
    sequence: Number(message.sequence || 0),
    completed: Boolean(message.completed),
    source: String(message.source || 'runtime'),
  };
}

function retainLiveProjection(message, activeTurnID) {
  if (message.source === 'conversation-fallback') return false;
  if (message.source === 'durable') return true;
  if (message.role === 'user' && activeTurnID && message.turnID === activeTurnID) return true;
  return !message.completed;
}

const activityKinds = new Set(['turn', 'tool', 'task', 'agent', 'interaction']);
const activityStates = {
  turn: new Set(['started', 'waiting', 'completed', 'stopped', 'failed']),
  tool: new Set(['running', 'paused', 'completed', 'stopped', 'failed']),
  task: new Set(['running', 'paused', 'completed', 'stopped', 'failed']),
  agent: new Set(['running', 'paused', 'completed', 'stopped', 'failed']),
  interaction: new Set(['waiting', 'resolved']),
};
const activityCategories = {
  turn: new Set(['']),
  tool: new Set([
    'file_read', 'file_search', 'file_change', 'command', 'network',
    'task', 'agent', 'tool',
  ]),
  task: new Set(['task']),
  agent: new Set(['agent']),
  interaction: new Set(['', 'permission', 'question', 'plan_approval', 'repeated_tool']),
};

function activityIdentity(value, maxLength = 512) {
  if (typeof value !== 'string' || value.length < 1 || value.length > maxLength) return '';
  return /^[A-Za-z0-9._:-]+$/.test(value) ? value : '';
}

function normalizeActivityEntry(value) {
  if (!value || typeof value !== 'object') return null;
  const id = activityIdentity(value.id, 128);
  const turnID = activityIdentity(value.turn_id ?? value.turnID);
  const kind = typeof value.kind === 'string' ? value.kind : '';
  const state = typeof value.state === 'string' ? value.state : '';
  const category = typeof value.category === 'string' ? value.category : '';
  const timestamp = typeof value.timestamp === 'string' && value.timestamp.length <= 64 &&
    Number.isFinite(Date.parse(value.timestamp))
    ? value.timestamp
    : '';
  if (!id || !turnID || !activityKinds.has(kind) ||
    !activityStates[kind]?.has(state) || !activityCategories[kind]?.has(category) ||
    !timestamp) {
    return null;
  }
  return { id, turnID, kind, state, category, timestamp };
}

function activityStateIsTerminal(kind, state) {
  if (kind === 'interaction') return state === 'resolved';
  if (kind === 'turn' && state === 'waiting') return true;
  return ['completed', 'stopped', 'failed'].includes(state);
}

function mergeActivity(current, incoming) {
  const entry = normalizeActivityEntry(incoming);
  if (!entry) return current;
  const index = current.findIndex((item) => item.id === entry.id);
  if (index < 0) return [...current, entry].slice(-100);
  const existing = current[index];
  if (existing.kind !== entry.kind || existing.turnID !== entry.turnID) return current;
  if (activityStateIsTerminal(existing.kind, existing.state) && existing.state !== entry.state) {
    return current;
  }
  const merged = {
    ...entry,
    category: entry.category || existing.category,
  };
  return [
    ...current.slice(0, index),
    ...current.slice(index + 1),
    merged,
  ].slice(-100);
}

function activityQueue(items) {
  return (Array.isArray(items) ? items : []).reduce(
    (queue, item) => mergeActivity(queue, item),
    [],
  );
}

function capturedStream(snapshot) {
  if (!Array.isArray(snapshot.messages)) return null;
  const live = snapshot.messages.find(message => (
    message.role === 'assistant' && !message.completed && message.turn_id
  ));
  const threadID = live?.thread_id || snapshot.session.thread_id;
  if (!threadID || !live || !Number.isSafeInteger(live.sequence) || live.sequence <= 0 ||
      !Number.isSafeInteger(live.through_sequence) || live.through_sequence < live.sequence) {
    return null;
  }
  return {
    threadID, turnID: live.turn_id, first: live.sequence, through: live.through_sequence,
  };
}

function applySnapshot(state, id, snapshot, gap) {
  if (!snapshot?.session || snapshot.session.id !== id) return state;
  let current = sessionDefaults(state.sessions[id] || { id });
  if (isReopenedLog(current.cursor, gap)) current = resetEventLog(current);
  const cursor = Number(snapshot.event_cursor || 0);
  if (!Number.isSafeInteger(cursor) || cursor < current.cursor) return state;
  const snapshotStream = capturedStream(snapshot);
  if (cursor === current.cursor && snapshotStream &&
      snapshotStream.threadID === current.snapshotStream?.threadID &&
      snapshotStream.turnID === current.snapshotStream.turnID &&
      snapshotStream.through < current.snapshotStream.through) return state;
  const interactions = interactionQueue(snapshot.interactions);
  const activity = activityQueue(snapshot.activity);
  const queuedPromptRevision = queueProjectionRevision(snapshot.queued_prompts_revision);
  const acceptQueuedPrompts = queuedPromptRevision >= current.queuedPromptRevision;
  const queuedPrompts = acceptQueuedPrompts
    ? queuedPromptQueue(snapshot.queued_prompts)
    : current.queuedPrompts;
  const interactionForms = pruneInteractionForms(current.interactionForms, interactions);
  let snapshotMessages = Array.isArray(snapshot.messages)
    ? snapshot.messages.map(snapshotMessage)
    : [];
  const activeTurnID = String(snapshot.session.active_turn_id || '');
  // An engine turn can produce several completed messages and tools while
  // the host turn is still active. Only a terminal settles that turn.
  const settledTurnIDs = activeTurnID ? current.settledTurnIDs : [...new Set([
    ...current.settledTurnIDs,
    ...snapshotMessages
      .filter((message) => (
        message.completed && message.turnID && message.turnID !== snapshotStream?.turnID
      ))
      .map((message) => message.turnID),
  ])].slice(-MAX_SETTLED_TURNS);
  // The snapshot replaces the live tail, including unkeyed SSE fragments.
  // A transcript page, in contrast, only refreshes durable history.
  const rejected = snapshot.rejected_prompt_turn_ids;
  if (Array.isArray(rejected) && rejected.length) {
    const ids = new Set(rejected);
    snapshotMessages = snapshotMessages.filter(message =>
      message.role !== 'user' || message.source !== 'runtime' || !ids.has(message.turnID));
  }
  const snapshotRows = capturedRows(snapshotMessages);
  const retained = current.messages.filter(message => durableMessage(message) && message.completed &&
    !snapshotRows.has('entry:' + message.id));
  return {
    ...state,
    sessions: {
      ...state.sessions,
      [id]: sessionDefaults({
        ...current,
        ...snapshot.session,
        // SessionSummary omits active_turn_id once the host turn has ended.
        active_turn_id: activeTurnID,
        tasks: tasksDefaults({ ...current.tasks, stale: Boolean(current.tasks.snapshot) || current.tasks.status === 'loading' }),
        cursor,
        snapshotStream,
        snapshotRows,
        messages: mergeMessages(retained, snapshotMessages),
        interactions,
        interactionForms,
        activity,
        queuedPrompts,
        queuedPromptRevision: acceptQueuedPrompts
          ? queuedPromptRevision
          : current.queuedPromptRevision,
        settledTurnIDs,
        attention: interactions.length > 0,
        activation: interactions.length > 0 ? 'interaction_required' : 'live',
        replaying: false,
        resolvingRequestID: '',
        notice: snapshot.session.status === 'error' && snapshot.session.last_error
          ? snapshot.session.last_error : 'Session state synchronized.',
      }),
    },
  };
}

function transcriptMessage(entry) {
  const message = entry?.message || entry || {};
  return {
    id: entry?.id || entry?.transcript_entry_id || message.id || '',
    messageID: entry?.message_id || message.message_id || '',
    role: message.role || entry?.role || 'assistant',
    content: String(message.content || entry?.content || ''),
    reasoningContent: String(
      message.reasoning_content || entry?.reasoning_content || '',
    ),
    toolCalls: Array.isArray(message.tool_calls)
      ? message.tool_calls
      : (entry?.tool_calls || []),
    toolCallID: message.tool_call_id || entry?.tool_call_id || '',
    toolName: message.tool_name || entry?.tool_name || '',
    turnID: entry?.turn_id || message.turn_id || '',
    sequence: Number(entry?.sequence || message.sequence || 0),
    completed: true,
    source: String(entry?.source || message.source || 'durable'),
  };
}

// Only index rows supplied by a snapshot or its bounded history refresh.
// Appending a chunk must not scan the entire loaded transcript.
function capturedRows(messages) {
  const rows = new Set();
  for (const message of messages) {
    if (!message.completed) continue;
    if (durableMessage(message)) rows.add('entry:' + message.id);
    if (message.messageID) rows.add(message.role + ':' + message.messageID);
  }
  return rows;
}

function capturedRow(session, kind, id) {
  return Boolean(id && session.snapshotRows?.has(kind + ':' + id));
}

function mergeMessages(...groups) {
  const seen = new Set();
  const messages = groups.flat();
  const saved = new Set(messages.filter(message => durableMessage(message) && message.messageID)
    .map(message => message.role + ':' + message.messageID));
  return messages.filter((message) => {
    if (!durableMessage(message) && message.messageID &&
        saved.has(message.role + ':' + message.messageID)) return false;
    const identity = String(message?.id || '');
    if (!identity) return true;
    if (seen.has(identity)) return false;
    seen.add(identity);
    return true;
  });
}

function durableMessage(message) {
  return message?.source === 'durable' && Boolean(message.id);
}

// A snapshot can be wider than the newest history page. Keep the older
// prefix only when the entire overlap occurs consecutively in the same order.
// This alone cannot establish that all earlier pages have been loaded.
function reconcileReplacementPage(existing, incoming) {
  const durable = existing.filter(durableMessage);
  const pageDurable = incoming.filter(durableMessage);
  if (!durable.length || !pageDurable.length) return null;

  const overlap = durable.findIndex((message) => message.id === pageDurable[0].id);
  if (overlap < 0) return null;
  const suffix = durable.slice(overlap);
  if (suffix.length > pageDurable.length ||
      !suffix.every((message, index) => message.id === pageDurable[index]?.id)) {
    return null;
  }

  const prefix = durable.slice(0, overlap);
  const activeTail = existing.filter((message) => !durableMessage(message));
  return mergeMessages(prefix, incoming, activeTail);
}

function applyTranscriptPage(
  state,
  id,
  page,
  replace = false,
  eventCursorFence = null,
) {
  const current = sessionDefaults(state.sessions[id] || { id });
  const fencedReplacement = replace && eventCursorFence !== null;
  if (
    fencedReplacement &&
    (
      !state.sessions[id] ||
      !replayTranscriptFenceMatches(eventCursorFence, current.cursor)
    )
  ) {
    return state;
  }
  const entries = Array.isArray(page?.entries)
    ? page.entries
    : (page?.messages || []);
  const incoming = entries.map(transcriptMessage);
  // Only a replacement supplies the newest saved row, never a prepend.
  const last = incoming.at(-1);
  const savedQuestionAtEnd = replace
    ? last?.role === 'user' && durableMessage(last)
    : current.savedQuestionAtEnd;
  // A new cursor starts immediately before the incoming page. Reusing a
  // partial prefix would replay it on prepend, possibly with new legacy IDs.
  // Only a complete, continuously overlapping history can retire that cursor.
  const savedRefresh = replace && current.durable && !current.live;
  const existing = replace
    ? current.messages.filter(message => savedRefresh
      ? durableMessage(message)
      : retainLiveProjection(message, current.active_turn_id))
    : current.messages;
  const reusePrefix = !savedRefresh || (current.transcriptHistoryComplete && page?.has_more);
  const reconciled = replace && reusePrefix
    ? reconcileReplacementPage(existing, incoming)
    : null;
  const messages = reconciled || (savedRefresh
    ? mergeMessages(incoming)
    : mergeMessages(incoming, existing));
  // If the first snapshot fails we subscribe from zero. The page may already
  // contain rows whose original events are still in that replay.
  const initialPage = replace && current.live && current.cursor === 0;
  let snapshotRows = current.snapshotRows;
  if (fencedReplacement) {
    snapshotRows = new Set([...(snapshotRows || []), ...capturedRows(incoming)]);
  } else if (initialPage) {
    snapshotRows = capturedRows(incoming);
  }
  const complete = Boolean(reconciled) && current.transcriptHistoryComplete;
  const hasMore = !complete && Boolean(page?.has_more);
  const nextCursor = typeof page?.next_cursor === 'string' ? page.next_cursor : '';
  return {
    ...state,
    sessions: {
      ...state.sessions,
      [id]: sessionDefaults({
        ...current,
        messages,
        savedQuestionAtEnd,
        snapshotRows,
        transcriptNextCursor: complete ? '' : nextCursor,
        transcriptHasMore: hasMore,
        transcriptHistoryComplete: complete || (!hasMore && !nextCursor),
        replaying: false,
      }),
    },
  };
}

function wireMessage(data, role, turnID, sequence) {
  const message = data.message || {};
  return {
    id: data.transcript_entry_id || '',
    messageID: message.message_id || data.message_id || data.queued_item_id || '',
    role,
    content: String(message.content || data.content || ''),
    reasoningContent: String(message.reasoning_content || ''),
    toolCalls: Array.isArray(message.tool_calls) ? message.tool_calls : [],
    toolCallID: message.tool_call_id || '',
    toolName: message.tool_name || '',
    turnID: turnID || '',
    sequence: Number(sequence || 0),
    completed: role !== 'assistant',
    source: String(data.source || (data.transcript_entry_id ? 'durable' : 'runtime')),
  };
}

function mergeToolCalls(current, incoming) {
  const merged = [...current];
  for (const call of incoming) {
    const identity = call.id || call.name || call.function?.name;
    const index = identity
      ? merged.findIndex((candidate) => (
        candidate.id ||
        candidate.name ||
        candidate.function?.name
      ) === identity)
      : -1;
    if (index >= 0) merged[index] = { ...merged[index], ...call };
    else merged.push(call);
  }
  return merged;
}

function appendAssistant(messages, data, turnID, sequence) {
  const next = wireMessage(data, 'assistant', turnID, sequence);
  const last = messages.at(-1);
  if (last?.role === 'assistant' && !last.completed && last.turnID === turnID &&
      (!last.messageID || !next.messageID || last.messageID === next.messageID)) {
    return [
      ...messages.slice(0, -1),
      {
        ...last,
        id: next.id || last.id,
        messageID: next.messageID || last.messageID,
        content: last.content + next.content,
        reasoningContent: last.reasoningContent + next.reasoningContent,
        toolCalls: mergeToolCalls(last.toolCalls, next.toolCalls),
        sequence: next.sequence || last.sequence,
      },
    ];
  }
  return [...messages, next];
}

function markTurnSettled(next, turnID) {
  if (!turnID) return;
  next.settledTurnIDs = [...new Set([
    ...next.settledTurnIDs,
    turnID,
  ])].slice(-MAX_SETTLED_TURNS);
}

function applyTerminal(next, data, turnID) {
  const completedTurnID = turnID || next.active_turn_id;
  const waitingForInput = data.reason === 'waiting_input';
  if (completedTurnID) {
    next.messages = next.messages.map((message) => (
      message.role === 'assistant' && message.turnID === completedTurnID
        ? { ...message, completed: true }
        : message
    ));
    if (!waitingForInput) markTurnSettled(next, completedTurnID);
  }
  if (turnID && next.active_turn_id && turnID !== next.active_turn_id) {
    return;
  }
  next.active_turn_id = '';
  next.status = waitingForInput
    ? 'waiting'
    : (data.error ? 'error' : 'idle');
  next.last_error = data.error || '';
  next.notice = data.error || (waitingForInput
    ? 'Waiting for input.'
    : 'Ready');
}

// Classify the active workbench projections touched by applyEvent. A canonical
// projection still advances the replay cursor, but has no visible row of its own.
export function streamEventPaint(previous, current, event) {
  if (!previous?.live || current?.id !== previous.id || event?.session_id !== current.id ||
      previous.replaying !== current.replaying || previous.status !== 'running' ||
      current.status !== 'running') return 'full';
  if (event.type === 'canonical_projection') return 'cursor';
  if ((event.type === 'assistant' || event.type === 'stream_event') && previous.messages.length) {
    return 'transcript';
  }
  return 'full';
}

function applyEvent(state, event) {
  if (
    !event?.session_id ||
    !Number.isSafeInteger(event.id) ||
    event.id <= 0
  ) {
    return state;
  }
  const current = sessionDefaults(
    state.sessions[event.session_id] || { id: event.session_id },
  );
  if (event.id <= current.cursor) return state;

  const data = event.data || {};
  const next = { ...current, cursor: event.id, replaying: false };
  if (
    event.turn_id &&
    current.settledTurnIDs.includes(event.turn_id) &&
    !['terminal', 'turn.finished', 'activity'].includes(event.type)
  ) {
    return {
      ...state,
      activeID: state.activeID ?? event.session_id,
      sessions: { ...state.sessions, [event.session_id]: next },
    };
  }
  switch (event.type) {
    case 'session.created':
      next.workspace_label = data.workspace_label || next.workspace_label;
      next.title = data.title || next.title;
      break;
    case 'session.closed':
      next.status = 'closed';
      next.active_turn_id = '';
      next.live = false;
      next.activation = 'detached';
      next.execution = executionDefaults();
      next.queuedPrompts = [];
      next.queuedPromptRevision = 0;
      next.tasks = tasksDefaults();
      break;
    case 'user_message':
      if (capturedRow(current, 'user', data.message_id || data.queued_item_id)) break;
      next.messages = [
        ...current.messages,
        wireMessage(data, 'user', event.turn_id, event.engine_sequence),
      ];
      next.durable = true;
      next.resumable = true;
      break;
    case 'stream_event':
    case 'assistant':
      if (capturedRow(current, 'entry', data.transcript_entry_id) ||
          capturedRow(current, 'assistant', data.message?.message_id)) break;
      // Always advance the SSE cursor. Only the message bytes already present
      // in this thread and engine turn are redundant, never control events.
      if (current.snapshotStream && event.thread_id === current.snapshotStream.threadID &&
          event.turn_id === current.snapshotStream.turnID &&
          Number.isSafeInteger(event.engine_sequence) &&
          event.engine_sequence >= current.snapshotStream.first &&
          event.engine_sequence <= current.snapshotStream.through) break;
      next.messages = appendAssistant(
        current.messages,
        data,
        event.turn_id,
        event.engine_sequence,
      );
      if (next.active_turn_id) next.status = 'running';
      break;
    case 'tool_result':
      if (capturedRow(current, 'entry', data.transcript_entry_id)) break;
      next.messages = [
        ...current.messages,
        wireMessage(data, 'tool', event.turn_id, event.engine_sequence),
      ];
      break;
    case 'turn.accepted':
      next.status = 'running';
      next.active_turn_id = data.turn_id || event.turn_id;
      next.settledTurnIDs = current.settledTurnIDs.filter(
        (turnID) => turnID !== next.active_turn_id,
      );
      next.notice = 'Agent is working.';
      break;
    case 'turn.cancel.requested':
      next.status = 'stopping';
      next.notice = 'Stopping the active turn…';
      break;
    case 'terminal':
    case 'turn.finished':
      if (event.type === 'turn.finished' && event.turn_id &&
          data.prompt_rejected === true) {
        next.messages = next.messages.filter(message =>
          message.turnID !== event.turn_id || message.role !== 'user' || message.source !== 'runtime');
      }
      applyTerminal(next, data, event.turn_id);
      break;
    case 'command_lifecycle': {
      const phase = data.phase ?? data.Phase;
      const commandID = data.command_uuid ?? data.CommandUUID;
      const queued = phase === 'started' && typeof commandID === 'string'
        ? current.queuedPrompts.find((item) => item.id === commandID)
        : null;
      if (queued) {
        next.queuedPrompts = current.queuedPrompts.filter((item) => item.id !== commandID);
        if (!queued.unavailable && queued.display && !capturedRow(current, 'user', commandID)) {
          next.messages = [
            ...current.messages,
            wireMessage(
              { content: queued.display, source: 'runtime_queue', message_id: commandID },
              'user',
              event.turn_id,
              event.engine_sequence,
            ),
          ];
          next.durable = true;
          next.resumable = true;
        }
      }
      break;
    }
    case 'queue.updated':
      if (queueProjectionRevision(data.revision) >= current.queuedPromptRevision) {
        next.queuedPromptRevision = queueProjectionRevision(data.revision);
        next.queuedPrompts = queuedPromptQueue(data.items);
      }
      break;
    case 'queue.rewake_blocked':
      next.status = 'error';
      next.last_error = 'Queued work needs attention before it can continue.';
      next.notice = next.last_error;
      break;
    case 'queue.rewake_ready':
      if (current.status === 'error' &&
        current.last_error === 'Queued work needs attention before it can continue.') {
        next.status = 'idle';
        next.last_error = '';
        next.notice = 'Ready.';
      }
      break;
    case 'interaction_requested': {
      next.interactions = mergeInteractions(current.interactions, data.interaction || data);
      next.status = 'waiting';
      next.attention = next.interactions.length > 0;
      next.activation = next.live ? 'interaction_required' : next.activation;
      next.notice = 'A decision is required.';
      break;
    }
    case 'interaction_answered':
    case 'interaction_resolved':
      if (!hasPendingInteraction(current, data.request_id)) break;
      next.interactions = current.interactions.filter(
        (item) => item.request_id !== data.request_id,
      );
      next.interactionForms = pruneInteractionForms(
        current.interactionForms, next.interactions,
      );
      next.attention = next.interactions.length > 0;
      if (next.resolvingRequestID === data.request_id) next.resolvingRequestID = '';
      if (next.attention) next.status = 'waiting';
      else if (next.active_turn_id) next.status = 'running';
      if (!next.attention && next.live) next.activation = 'live';
      next.notice = next.attention ? 'Another decision is required.' : 'Decision received.';
      break;
    case 'activity':
      next.activity = mergeActivity(current.activity, data);
      break;
    default:
      break;
  }
  if (['tool_result', 'task_progress', 'agent_lifecycle', 'task_lifecycle', 'turn.accepted',
    'terminal', 'turn.finished'].includes(event.type) ||
    (event.type === 'activity' && ['task', 'agent', 'tool'].includes(data.kind))) {
    next.tasks = tasksDefaults({ ...next.tasks, stale: Boolean(next.tasks.snapshot) || next.tasks.status === 'loading' });
  }
  return {
    ...state,
    activeID: state.activeID ?? event.session_id,
    sessions: { ...state.sessions, [event.session_id]: next },
  };
}

function normalizeQueuedPrompt(value) {
  if (!value || typeof value !== 'object') return null;
  const id = typeof value.id === 'string' &&
    /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/.test(value.id)
    ? value.id
    : '';
  const display = typeof value.display === 'string' && value.display.length <= 4096
    ? value.display
    : '';
  const unavailable = Boolean(value.unavailable);
  const state = value.state === 'pending' ? value.state : '';
  const timestamp = value.enqueued_at ?? value.enqueuedAt;
  const enqueuedAt = typeof timestamp === 'string' &&
    timestamp.length <= 64 && Number.isFinite(Date.parse(timestamp))
    ? timestamp
    : '';
  if (!id || (!display && !unavailable) || !state || !enqueuedAt) return null;
  return {
    id,
    display,
    state,
    enqueuedAt,
    unavailable,
  };
}

function queuedPromptQueue(items) {
  const seen = new Set();
  const queued = [];
  for (const item of Array.isArray(items) ? items : []) {
    const normalized = normalizeQueuedPrompt(item);
    if (!normalized || seen.has(normalized.id)) continue;
    seen.add(normalized.id);
    queued.push(normalized);
  }
  return queued.slice(0, 32);
}

function queueProjectionRevision(value) {
  return Number.isSafeInteger(value) && value >= 0 ? value : -1;
}

export function sameQueueAttempt(current, expected) {
  return Boolean(
    current && expected &&
    typeof current.clientQueueID === 'string' && current.clientQueueID &&
    current.clientQueueID === expected.clientQueueID &&
    current.prompt === expected.prompt,
  );
}

// An admission reply owns only the untouched draft captured for that attempt.
// Editing invalidates the caller's token, even if the text is later restored.
export function canClearSubmittedDraft(currentAttempt, submittedAttempt, draft) {
  return Boolean(
    submittedAttempt && currentAttempt === submittedAttempt &&
    typeof submittedAttempt.prompt === 'string' && submittedAttempt.prompt !== '' &&
    typeof draft === 'string' && draft.trim() === submittedAttempt.prompt,
  );
}

function interactionQueue(items) {
  return (Array.isArray(items) ? items : []).reduce(
    (queue, item) => mergeInteractions(queue, item),
    [],
  );
}

function mergeInteractions(current, incoming) {
  if (!incoming?.request_id) return current;
  const index = current.findIndex((item) => item.request_id === incoming.request_id);
  if (index < 0) return [...current, incoming];
  return current.map((item, itemIndex) => itemIndex === index ? incoming : item);
}

function pruneInteractionForms(forms, interactions) {
  const allowed = new Set(interactions.map((item) => item.request_id));
  return Object.fromEntries(Object.entries(forms || {}).filter(([id]) => allowed.has(id)));
}

export const activeInteraction = (session) => session?.interactions?.[0] || null;
function hasPendingInteraction(session, requestID) {
  return Boolean(
    requestID &&
    session?.interactions?.some((interaction) => interaction.request_id === requestID),
  );
}

function validatedPlanReview(session, requestID, review) {
  const interaction = session?.interactions?.find(
    (item) => item.request_id === requestID,
  );
  if (
    typeof review?.content !== 'string' ||
    new TextEncoder().encode(review.content).length > (1 << 20) ||
    !Number.isSafeInteger(review.revision) ||
    review.revision <= 0 ||
    review.revision !== interaction?.plan_approval?.revision ||
    !/^sha256:[a-f0-9]{64}$/.test(review.digest || '')
  ) {
    return null;
  }
  return {
    content: review.content,
    revision: review.revision,
    digest: review.digest,
  };
}

const emptyInteractionDraft = () => ({
  step: 0, answers: {}, planReview: { status: 'idle', content: '', revision: 0, digest: '', error: '' },
  targetMode: '', feedback: '', submitting: false, error: '',
});
export const interactionDraft = (session, requestID) => ({
  ...emptyInteractionDraft(), ...(session?.interactionForms?.[requestID] || {}),
  answers: { ...(session?.interactionForms?.[requestID]?.answers || {}) },
  planReview: { ...emptyInteractionDraft().planReview, ...(session?.interactionForms?.[requestID]?.planReview || {}) },
});

function invalidInteractionResult() { throw new TypeError('valid interaction result required'); }

export function buildPermissionResolution(interaction, input = {}) {
  const decision = input.decision;
  const grantScopes = interaction?.permission?.grant_scopes || [];
  if (!['deny', 'cancelled'].includes(decision) && !grantScopes.includes(decision)) invalidInteractionResult();
  if (!['allow_once', 'allow_session', 'allow_always', 'deny', 'cancelled'].includes(decision)) invalidInteractionResult();
  const permission = { decision };
  const message = typeof input.message === 'string' ? input.message : '';
  if (message && !['deny', 'cancelled'].includes(decision)) invalidInteractionResult();
  if (new TextEncoder().encode(message).length > 4 * 1024) invalidInteractionResult();
  if (message) permission.message = message;
  return { kind: 'permission', permission };
}

export function buildQuestionResolution(interaction, input = {}) {
  const outcome = input.outcome;
  if (!['submit', 'discuss', 'cancel'].includes(outcome)) invalidInteractionResult();
  if (outcome !== 'submit') {
    if (input.answers?.length) invalidInteractionResult();
    return { kind: 'question', question: { outcome } };
  }
  const questions = interaction?.question?.questions;
  const answers = input.answers;
  if (!Array.isArray(questions) || questions.length < 1 || questions.length > 4 || !Array.isArray(answers) || answers.length !== questions.length) invalidInteractionResult();
  let answerBytes = 0;
  const normalized = answers.map((answer, index) => {
    const question = questions[index];
    if (!question || answer?.question_id !== question.id || !answer.question_id) invalidInteractionResult();
    const optionIDs = Array.isArray(answer.option_ids) ? answer.option_ids : [];
    const known = new Set((question.options || []).map((option) => option.id));
    if (optionIDs.some((id) => !known.has(id)) || new Set(optionIDs).size !== optionIDs.length || (!question.multi_select && optionIDs.length > 1)) invalidInteractionResult();
    const text = typeof answer.text === 'string' ? answer.text : '';
    const textBytes = new TextEncoder().encode(text).length;
    answerBytes += textBytes;
    if (textBytes > 16 * 1024 || answerBytes > 32 * 1024) invalidInteractionResult();
    const textPresent = Boolean(text.trim());
    if ((question.options || []).length === 0) {
      if (optionIDs.length || !textPresent) invalidInteractionResult();
    } else if (question.multi_select) {
      if (!optionIDs.length && !textPresent) invalidInteractionResult();
    } else if ((optionIDs.length === 1) === textPresent) {
      invalidInteractionResult();
    }
    const result = { question_id: answer.question_id };
    if (optionIDs.length) result.option_ids = optionIDs;
    if (text) result.text = text;
    return result;
  });
  return { kind: 'question', question: { outcome, answers: normalized } };
}

export function buildPlanResolution(interaction, input = {}, review) {
  const plan = interaction?.plan_approval;
  const outcome = input.outcome;
  if (!plan || review?.status !== 'ready' || review.revision !== plan.revision || !/^sha256:[a-f0-9]{64}$/.test(review.digest || '') || !['approve', 'revise', 'cancel'].includes(outcome) || !plan.target_modes?.includes(input.target_mode)) invalidInteractionResult();
  const feedback = typeof input.feedback === 'string' ? input.feedback.trim() : '';
  if ((outcome === 'revise' && (!feedback || new TextEncoder().encode(feedback).length > 16 * 1024)) || (outcome === 'approve' && feedback) || (outcome !== 'approve' && input.confirmed)) invalidInteractionResult();
  if (outcome === 'approve' && Boolean(input.confirmed) !== (input.target_mode === 'bypassPermissions')) invalidInteractionResult();
  const planApproval = { outcome, revision: plan.revision, target_mode: input.target_mode, reviewed_digest: review.digest, confirmed: Boolean(input.confirmed) };
  if (feedback) planApproval.feedback = feedback;
  return { kind: 'plan_approval', plan_approval: planApproval };
}

export function buildRepeatedToolResolution(interaction, input = {}) {
  if (!interaction?.repeated_tool?.outcomes?.includes(input.outcome) || !['continue', 'stop'].includes(input.outcome)) invalidInteractionResult();
  return { kind: 'repeated_tool', repeated_tool: { outcome: input.outcome } };
}

export const activeSession = (state) => state.sessions[state.activeID] || null;

export function liveDescriptor(existing = {}, summary = {}) {
  const resumable = Boolean(existing.resumable || summary.resumable);
  const durable = Boolean(
    existing.durable ||
    resumable ||
    summary.durable ||
    summary.resumable,
  );
  return {
    ...existing,
    ...summary,
    draft: existing.draft || '',
    durable,
    resumable,
    import_required: false,
    live: true,
    activation: 'live',
  };
}

export function unverifiedPersistedDescriptor(descriptor = {}) {
  return {
    ...descriptor,
    status: 'offline',
    active_turn_id: '',
    resumable: false,
    import_required: false,
    live: false,
    activation: 'detached',
    notice: 'Checking durable session metadata…',
  };
}

export function retainedClosedDescriptor(session = {}) {
  const importRequired = Boolean(session.import_required && !session.live);
  const resumable = Boolean(session.resumable && !importRequired);
  const durable = Boolean(session.durable || resumable || importRequired);
  if (!durable) return null;
  return {
    ...session,
    status: importRequired ? 'import required' : (resumable ? 'saved' : 'archived'),
    active_turn_id: '',
    attention: false,
    resumable,
    import_required: importRequired,
    durable: true,
    live: false,
    activation: 'detached',
    notice: importRequired
      ? 'Import this legacy session before continuing.'
      : (resumable
        ? 'Saved session. Select it to view history.'
        : 'This durable session is available as read-only history.'),
  };
}

export function canSubmitTurn(session) {
  if (!session?.live) return detachedAttachEligible(session);
  if (sessionActivation(session) !== 'live' || session.active_turn_id) return false;
  if (session.interactions?.length) return false;
  if (['running', 'stopping', 'offline', 'restoring', 'saved'].includes(session.status)) {
    return false;
  }
  const execution = executionDefaults(session.execution);
  if (['loading', 'updating', 'unverified'].includes(execution.status)) return false;
  return Boolean(execution.dispatchBlock?.context_only) || !execution.dispatchBlock;
}

export function canQueuePrompt(session) {
  return Boolean(
    session?.live && session.active_turn_id &&
    ['running', 'waiting', 'stopping'].includes(session.status),
  );
}

export function canEditDraft(session) {
  if (!session?.live) {
    return detachedAttachEligible(session) || Boolean(
      session?.durable && session.import_required &&
      !['offline', 'restoring'].includes(session.status),
    );
  }
  return !['offline', 'restoring', 'saved'].includes(session.status);
}

export function modelRebindSelector(session) {
  if (!session?.live || session.active_turn_id) return '';
  if (['running', 'stopping', 'offline', 'restoring', 'saved'].includes(session.status)) {
    return '';
  }
  const execution = executionDefaults(session.execution);
  if (['loading', 'updating'].includes(execution.status)) return '';
  if (!execution.dispatchBlock || execution.dispatchBlock.context_only) return '';
  if (execution.dispatchBlock.code === 'model_binding_metadata_incompatible') return '';
  const selector = String(
    execution.dispatchBlock.selector || execution.model || '',
  ).trim();
  if (!selector) return '';
  return execution.models.some(
    (model) => String(model?.selector || '').trim() === selector,
  ) ? selector : '';
}

export function sessionMatchesQuery(session, query) {
  const normalized = String(query || '').trim().toLocaleLowerCase();
  if (!normalized) return true;
  return [
    session?.title,
    session?.workspace_label,
    session?.status,
    session?.git_branch,
  ].some((value) => String(value || '').toLocaleLowerCase().includes(normalized));
}

export const descriptors = (state) => Object.values(state.sessions).map(
  ({
    id,
    workspace_label: workspaceLabel,
    title,
    durable,
    resumable,
    import_required: importRequired,
    git_branch: gitBranch,
    created_at: createdAt,
    updated_at: updatedAt,
  }) => ({
    id,
    workspace_label: workspaceLabel,
    title,
    durable: Boolean(durable),
    resumable: Boolean(resumable),
    import_required: Boolean(importRequired),
    git_branch: gitBranch || '',
    created_at: createdAt || '',
    updated_at: updatedAt || '',
  }),
);
