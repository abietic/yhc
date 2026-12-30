import {
  BACKEND_UNAVAILABLE_NOTICE,
  activeInteraction,
  activeSession,
  backendAvailable,
  buildPermissionResolution,
  buildPlanResolution,
  buildQuestionResolution,
  buildRepeatedToolResolution,
  canImportDurableSession,
  canClearSubmittedDraft,
  canEditDraft,
  canQueuePrompt,
  canSubmitTurn,
  descriptors,
  initialState,
  interactionDraft,
  isReopenedLog,
  liveDescriptor,
  modelRebindSelector,
  reducer,
  streamEventPaint,
  retainedClosedDescriptor,
  sameQueueAttempt,
  savedHistoryNotice,
  sessionMatchesQuery,
  unverifiedPersistedDescriptor,
} from './state.mjs';
import { activityPresentation } from './activity.mjs';
import {
  createDurableCatalog,
  createDurableHistoryLoader,
} from './catalog.mjs';
import {
  normalizeOpenSheet,
  sheetProjection,
  shouldCloseSheetOnEscape,
} from './layout.mjs';
import { renderMessageContent } from './markdown.mjs';
import {
  createPendingWorkspaceRetry,
  executionForDisplay,
  prioritizeSessionRows,
  providerSetupProjection,
} from './provider_setup.mjs';
import {
  activateCreatedSession,
  createSessionCreationGate,
} from './session_creation.mjs';
import {
  replayTranscriptFenceMatches,
  shouldReconnectReplayGapImmediately,
  synchronizeReplayGap,
} from './replay.mjs';
import { createTransport } from './transport.mjs';
import { mountCommandCompletion, insertCompletionEdit } from './command_completion.mjs';
import { mountDraftSelection } from './draft_selection.mjs';
import { createPromptSuggestion } from './prompt_suggestion.mjs';
import { createGoalView } from './goal.mjs';
import { createFrameBatch, createTimelineRenderer } from './timeline_view.mjs';
import { createReviewDiffView } from './review_diff.mjs';
import { canReadTaskExplorer, createTaskExplorerView } from './task_explorer.mjs';
import { createAgentExecutionDetailView, executionDetailEligibility } from './agent_execution_detail.mjs';
import { createAgentConversationView } from './agent_conversation.mjs';
import { applyAppearance, createSettingsView } from './settings_view.mjs';
import { homeConfigurationSummary, recentWorkbenchSessions } from './workbench_home.mjs';
import { createWorkbenchPanelRefresh, createWorkbenchPanelRegistry } from './workbench_panels.mjs';
import {
  buildIdentityViewModel,
  interactionViewModel,
} from './view_models.mjs';

const DESCRIPTOR_KEY = 'yhc.desktop.sessions.v1';
const DRAFT_KEY = 'yhc.desktop.drafts.v1';
const TRANSCRIPT_LIMIT = 100;

const streams = new Map();
const transcriptLoads = new Set();
const attachAttempts = new Map();
const queueAttempts = new Map();
const turnDraftAttempts = new Map();
const closingSessions = new Map();
let state = initialState();
let transport;
let surface = '';
let nativeSpeech;
let nativeSpeechCapabilities;
let persistenceEnabled = false;
let confirmationResolve = null;
let inspectorView = 'activity';
const streamPaint = createFrameBatch();
let openSheetKind = null;
let navCollapsed = false;
let sheetTrigger = null;
let reviewRequestID = 0;
let taskRequestID = 0;
let executionRequestID = 0;
let catalog;
let catalogSearchTimer = null;
let historyExpanded = false;
let providerSetup = providerSetupProjection('', {});
let providerSetupBusy = false;
let workbenchNoticeReceipt = null;
let sessionCreationNoticeReceipt = null;
let sharedSettings = null;
let settingsProjectionRequest = 0;
let interactionSignature = '';
let chatBrowserView = null;
let chatComputerView = null;
let workbenchPanelRefresh;
const primaryModifier = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl+';

const $ = (id) => document.getElementById(id);
const workbenchPanels = createWorkbenchPanelRegistry({
  document,
  inspector: $('inspector'),
  tablist: document.querySelector('.inspector-tabs'),
  catalogStatus: $('panel-refresh-status'),
  onSelect: activateInspectorPanel,
});
workbenchPanels.registerNative({
  id: 'activity', button: $('activity-tab'), view: $('activity-view'),
});
workbenchPanels.registerNative({
  id: 'tasks', button: $('tasks-tab'), view: $('tasks-view'),
});
workbenchPanels.registerNative({
  id: 'changes', button: $('review-tab'), view: $('review-view'),
});
const syncDraftSelection = mountDraftSelection($('prompt'));
const timeline = $('timeline');
const timelineRenderer = createTimelineRenderer(timeline, renderMessage, updateMessage);
const reviewDiffView = createReviewDiffView({
  root: $('review-diff'), unified: $('review-unified'), split: $('review-split'),
});
const goalView = createGoalView({
  root: $('goal-panel'), api,
  context: () => {
    const session = activeSession(state);
    return { sessionID: session?.id, live: session?.live === true,
      backendReady: backendAvailable(state), activeTurnID: session?.active_turn_id || '',
      parentView: !agentConversationView.isOpen() };
  },
  confirm: (copy, operation) => requestConfirmation(
    operation === 'reload' ? '丢弃 Goal 草稿？' : '清除 Goal？', copy,
    operation === 'reload' ? '丢弃' : '清除'),
});
let parentReadingState = null;
const agentConversationView = createAgentConversationView({
  document, read: payload => api('getAgentTranscript', payload),
  onToggle: (open, target) => {
    if (open) {
      parentReadingState = { sessionID: target.sessionID, scrollTop: timeline.scrollTop,
        selectionStart: $('prompt').selectionStart, selectionEnd: $('prompt').selectionEnd,
        direction: $('prompt').selectionDirection };
      commandCompletion.dismiss(); promptSuggestion.dismiss(); closeSheet(false);
    } else if (parentReadingState?.sessionID === state.activeID) {
      const retained = parentReadingState;
      requestAnimationFrame(() => {
        if (state.activeID === retained.sessionID && !agentConversationView.isOpen()) timeline.scrollTop = retained.scrollTop;
      });
    }
    queueMicrotask(render);
  },
  returnFocus: target => {
    if (state.activeID !== target.sessionID) { $('navigation-toggle').focus(); return; }
    render();
    const input = $('prompt');
    input.focus({ preventScroll: true });
    if (parentReadingState?.sessionID === target.sessionID) {
      input.setSelectionRange(parentReadingState.selectionStart, parentReadingState.selectionEnd, parentReadingState.direction);
    }
  },
});
const taskExplorerView = createTaskExplorerView({
  document, list: $('task-list'), status: $('task-status'), summary: $('task-summary'),
  refresh: $('refresh-tasks'), search: $('task-search'), kind: $('task-kind'),
  onInspect: row => agentDetailView.select(row), inspectionReason: executionDetailEligibility,
});
const agentDetailView = createAgentExecutionDetailView({
  document, root: $('execution-detail'), overview: $('task-overview'),
  read: payload => api('getAgentExecutionDetail', payload), returnFocus: target => taskExplorerView.focusExecution(target),
  openConversation: target => agentConversationView.open(target),
});
const commandCompletion = mountCommandCompletion({
  input: $('prompt'), popup: $('command-completion'), status: $('command-completion-status'),
  request: payload => api('completeCommand', payload),
  onEdit: updateDraft,
  snapshot: () => {
    const current = activeSession(state);
    const input = $('prompt');
    return {
      sessionID: current?.id, input: input.value,
      cursor: [...input.value.slice(0, input.selectionStart)].length,
      selectionEnd: [...input.value.slice(0, input.selectionEnd)].length,
      enabled: !agentConversationView.isOpen() && backendAvailable(state) && current?.live && canSubmitTurn(current) && !document.querySelector('dialog[open]') && !openSheetKind,
      fence: JSON.stringify([current?.cursor, current?.execution, current?.active_turn_id]),
    };
  },
});
const settingsView = createSettingsView({
  api,
  context: () => ({
    sessionID: activeSession(state)?.live ? state.activeID : undefined,
    backendReady: backendAvailable(state),
    activeTurn: Boolean(activeSession(state)?.active_turn_id),
    workspace: activeSession(state)?.workspace_label,
    manageCredentials: providerSetup.setupAvailable,
    legacyProfile: providerSetup.configured,
  }),
  confirmDiscard: () => requestConfirmation('Discard unsaved settings?', 'Your saved configuration will stay unchanged.', 'Discard changes'),
  confirmModelSelection: ({ scope, selectedLabel, conflictLabels }) => requestConfirmation(
    'Replace model overrides?',
    'Save ' + selectedLabel + ' and remove ' + conflictLabels.join(', ') + ' overrides from ' + (scope === 'project' ? 'Workspace overrides' : 'User defaults') + '? Other scopes and current sessions will stay unchanged.',
    'Replace overrides and save',
  ),
  onSaved: (snapshot) => {
    settingsProjectionRequest++;
    sharedSettings = snapshot;
    applyWorkbenchAppearance(snapshot);
    render();
  },
  manageCredentials: () => openProviderDialog(),
});
function promptSuggestionSnapshot() {
  const current = activeSession(state);
  return {
    sessionID: current?.id,
    input: $('prompt').value,
    enabled: !agentConversationView.isOpen() && backendAvailable(state) && current?.live && canSubmitTurn(current) && current.status === 'idle' &&
      current.execution?.permissionMode !== 'plan' && sharedSettings?.fields?.prompt_suggestions?.effective_value === true &&
      !document.querySelector('dialog[open]') && !openSheetKind,
    fence: JSON.stringify([current?.cursor, current?.execution, current?.active_turn_id]),
  };
}
function paintPromptSuggestion(value) {
  $('prompt-suggestion').hidden = !promptSuggestionSnapshot().enabled || $('prompt').value !== '';
  $('suggest-prompt').disabled = value.busy;
  $('suggest-prompt').hidden = Boolean(value.text);
  $('accept-suggestion').hidden = !value.text;
  $('accept-suggestion').textContent = value.text ? `Use “${value.text}”` : '';
  $('dismiss-suggestion').hidden = value.busy || (!value.text && !value.status);
  $('suggestion-note').hidden = Boolean(value.text) || value.busy;
  $('suggestion-status').textContent = value.status;
}
const promptSuggestion = createPromptSuggestion({
  snapshot: promptSuggestionSnapshot, request: payload => api('promptSuggestion', payload), publish: paintPromptSuggestion,
});
const sessionList = $('session-list');
const activity = $('activity');
const pendingWorkspace = createPendingWorkspaceRetry(createSessionForWorkspace);
const durableHistoryLoader = createDurableHistoryLoader((input) => api(
  'durableTranscriptPage', input,
));
const sessionCreation = createSessionCreationGate(createSession, () => render());

function timelinePosition(activeID = state.activeID) {
  return {
    activeID,
    height: timeline.scrollHeight,
    top: timeline.scrollTop,
    nearBottom:
      timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 80,
  };
}

function dispatch(action, scrollMode = 'preserve') {
  const previous = activeSession(state);
  const previousLiveID = previous?.live ? previous.id : '';
  const previousID = state.activeID;
  const previousState = state;
  state = reducer(state, action);
  if (action.type === 'SESSION_SNAPSHOT' && state !== previousState) {
    settleSnapshotDraft(action.snapshot);
  }
  const current = activeSession(state);
  if (action.type === 'EVENT' && scrollMode === 'preserve' && !agentConversationView.isOpen()) {
    const paint = streamEventPaint(previous, current, action.event);
    if (paint === 'cursor') return;
    if (paint === 'transcript') {
      streamPaint.queue(() => {
        const session = activeSession(state);
        if (timelineRenderer.updateOffscreenTail(session.id, session.messages)) return;
        const follow = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 80;
        renderTimelineMessages(session);
        if (follow) timeline.scrollTop = timeline.scrollHeight;
      });
      return;
    }
  }
  // State reduction does not touch the DOM. Capture the pre-render viewport here.
  const before = timelinePosition(previousID);
  if (before.activeID !== state.activeID ||
      previousLiveID !== (activeSession(state)?.live ? state.activeID : '')) {
    void refreshSharedSettings();
  }
  if (persistenceEnabled) persist();
  streamPaint.cancel();
  render();
  if (before.activeID !== state.activeID) { void chatBrowserView?.refresh(); void chatComputerView?.refresh(); }
  if (before.activeID !== state.activeID || scrollMode === 'bottom') {
    timeline.scrollTop = activeSession(state) ? timeline.scrollHeight : 0;
    return;
  }
  if (scrollMode === 'prepend') {
    timeline.scrollTop = before.top + (timeline.scrollHeight - before.height);
    return;
  }
  timeline.scrollTop = before.nearBottom ? timeline.scrollHeight : before.top;
}

function rerenderPreservingTimeline() {
  const before = timelinePosition();
  render();
  if (before.activeID === state.activeID) {
    timeline.scrollTop = before.nearBottom ? timeline.scrollHeight : before.top;
  }
}

function persist() {
  localStorage.setItem(DESCRIPTOR_KEY, JSON.stringify({
    activeID: state.activeID,
    sessions: descriptors(state),
  }));
  localStorage.setItem(DRAFT_KEY, JSON.stringify(Object.fromEntries(
    Object.values(state.sessions)
      .filter((session) => session.draft)
      .map((session) => [session.id, session.draft]),
  )));
}

function api(operation, payload) {
  if (!backendAvailable(state)) {
    return Promise.reject(new Error(BACKEND_UNAVAILABLE_NOTICE));
  }
  return transport.api(operation, payload);
}

function applyWorkbenchAppearance(snapshot) {
  applyAppearance(snapshot);
  // The floating viewer and native controls only need the resolved polarity.
  if (surface === 'desktop' && window.yhcDesktop?.setColorScheme) {
    const scheme = getComputedStyle(document.documentElement).colorScheme;
    void window.yhcDesktop.setColorScheme(scheme).catch(() => {
      // An older host can still render the chosen workbench palette.
    });
  }
}

async function refreshSharedSettings() {
  if (!transport) return;
  const request = ++settingsProjectionRequest;
  const sessionID = activeSession(state)?.live ? state.activeID : undefined;
  try {
    const snapshot = await api('getSettings', { scope: 'user', sessionID });
    if (request !== settingsProjectionRequest) return;
    sharedSettings = snapshot;
    applyWorkbenchAppearance(snapshot);
    renderProviderSetup();
    if (!activeSession(state)) renderEmptyState();
  } catch { /* Do not interrupt conversation when preferences are unavailable. */ }
}

function element(tag, className, text) {
  const value = document.createElement(tag);
  if (className) value.className = className;
  if (text !== undefined) value.textContent = text;
  return value;
}

function projectSheetRegion(region, hidden, expanded, inert = hidden, modal = true) {
  region.classList.toggle('sheet-open', expanded);
  region.setAttribute('aria-hidden', String(hidden));
  region.inert = inert;
  if (expanded && modal) {
    region.setAttribute('role', 'dialog');
    region.setAttribute('aria-modal', 'true');
  } else {
    region.removeAttribute('role');
    region.removeAttribute('aria-modal');
  }
}

function renderSheets() {
  const projection = sheetProjection(window.innerWidth, openSheetKind);
  if (projection.openSheetKind !== openSheetKind) {
    openSheetKind = projection.openSheetKind;
    if (!openSheetKind) sheetTrigger = null;
  }
  // Animate explicit drawer opens and closes only within this compact layout.
  // Entering compact mode must not slide the old wide column over the draft.
  if (projection.mode !== 'compact') $('navigation').classList.remove('sheet-motion');
  else if (projection.navigationExpanded) $('navigation').classList.add('sheet-motion');
  const collapsed = projection.mode !== 'compact' && navCollapsed;
  document.querySelector('.workbench').classList.toggle('navigation-collapsed', collapsed);
  projectSheetRegion(
    $('navigation'),
    projection.navigationHidden || collapsed,
    projection.navigationExpanded,
    projection.navigationInert || collapsed,
  );
  projectSheetRegion(
    $('inspector'),
    projection.inspectorHidden,
    projection.inspectorExpanded,
    projection.inspectorInert,
    projection.backdropVisible,
  );
  $('conversation').inert = projection.conversationInert;
  $('navigation-toggle').setAttribute(
    'aria-expanded',
    String(projection.mode === 'compact' ? projection.navigationExpanded : !collapsed),
  );
  $('navigation-toggle').setAttribute('aria-label', projection.mode !== 'compact' && !collapsed ? 'Hide sessions' : 'Show sessions');
  $('inspector-toggle').setAttribute(
    'aria-expanded',
    String(projection.inspectorExpanded),
  );
  $('inspector-toggle').setAttribute('aria-label',
    projection.inspectorExpanded ? 'Hide activity, tasks and changes' : 'Show activity, tasks and changes');
  $('sheet-backdrop').hidden = !projection.backdropVisible;
  document.body.classList.toggle('sheet-open', projection.backdropVisible);
  document.querySelector('.workbench').classList.toggle('inspector-open', projection.inspectorExpanded);
  if (projection.inspectorHidden && agentDetailView.isOpen()) agentDetailView.close();
}

function openSheet(kind, trigger) {
  if (openSheetKind === kind) { closeSheet(); return; }
  const nextKind = normalizeOpenSheet(window.innerWidth, kind);
  if (!nextKind) return;
  openSheetKind = nextKind;
  sheetTrigger = trigger || document.activeElement;
  renderSheets();
  renderTasks(activeSession(state));
  const close = nextKind === 'navigation' ? $('navigation-close') : $('inspector-close');
  const initialFocus = document.activeElement;
  // Wait for visibility. A wide inspector leaves the conversation interactive,
  // so a newer focus choice there takes priority over deferred initial focus.
  requestAnimationFrame(() => requestAnimationFrame(() => {
    if (openSheetKind !== nextKind) return;
    if ($('conversation').inert || document.activeElement === initialFocus) close.focus();
  }));
}

function closeSheet(returnFocus = true) {
  if (!openSheetKind) return false;
  const trigger = sheetTrigger;
  openSheetKind = null;
  sheetTrigger = null;
  renderSheets();
  if (returnFocus && trigger?.focus) {
    requestAnimationFrame(() => trigger.focus());
  }
  return true;
}

function handleViewportResize() {
  const previousKind = openSheetKind;
  const nextKind = normalizeOpenSheet(window.innerWidth, previousKind);
  if (nextKind === previousKind) {
    renderSheets();
    return;
  }
  openSheetKind = nextKind;
  sheetTrigger = null;
  renderSheets();
  requestAnimationFrame(() => {
    if (previousKind === 'navigation') {
      $('new-session').focus();
    } else if (!workbenchPanels.focus()) {
      $('inspector-close').focus();
    }
  });
}

function render() {
  const current = activeSession(state);
  $('workbench-home').setAttribute('aria-current', current ? 'false' : 'page');
  $('settings-tools').hidden = toolsToggle.hidden = !current;
  if (!current && !capabilities.hidden) showTools(false);
  const backendReady = backendAvailable(state);
  const parentReady = backendReady && !agentConversationView.isOpen();
  const speechCanRead = parentReady && nativeSpeechCapabilities?.read_aloud === true;
  nativeSpeech?.sync({
    id: current?.id,
    record: parentReady && nativeSpeechCapabilities?.record_draft === true && canEditDraft(current),
    read: speechCanRead,
  });
  settingsView.updateContext();
  $('open-web').disabled = !backendReady;
  renderSheets();
  renderProviderSetup();
  renderSessionCreationControls();
  renderSessionList();
  renderActivity(current);
  renderTasks(current);
  workbenchPanels.render(current);
  agentConversationView.render(current, backendReady);
  renderReview(current);
  renderInteraction(current);
  renderLegacyImport(current);
  renderQueuedPrompts(current);
  goalView.updateContext();
  chatBrowserView?.show();
  chatComputerView?.show();

  $('prompt').disabled = agentConversationView.isOpen() || !backendReady || !canEditDraft(current);
  syncDraftSelection(state.sessions, current?.id, !$('prompt').disabled, parentReady ? transcriptLoads : null);

  const loadEarlier = $('load-earlier');
  loadEarlier.hidden = !current?.transcriptHasMore;
  loadEarlier.disabled = !backendReady || !current?.transcriptHasMore ||
    transcriptLoads.has(current?.id);
  loadEarlier.textContent = transcriptLoads.has(current?.id)
    ? 'Loading…'
    : 'Load earlier';

  if (!current) {
    if (!timeline.querySelector('.empty')) {
      timelineRenderer.reset();
      timeline.replaceChildren($('empty-state').content.cloneNode(true));
    }
    renderEmptyState();
    $('session-title').textContent = 'Home';
    $('session-path').textContent = surface === 'web' ? 'Browser companion' : '';
    $('status').textContent = !surface ? 'Connecting' : backendReady ? 'Connected' : 'Offline';
    $('status').className = surface && backendReady ? 'status connected' : 'status';
    $('turn-state').textContent = backendReady
      ? (surface === 'web' ? 'Choose a session from the sidebar.' : 'Open a workspace to begin.')
      : BACKEND_UNAVAILABLE_NOTICE;
    $('prompt').value = '';
    $('send').disabled = true;
    $('send').querySelector('span').textContent = 'Send';
    $('cancel').disabled = true;
    renderExecutionControls(null);
    $('composer').hidden = true;
    commandCompletion.dismiss();
    promptSuggestion.dismiss();
    return;
  }

  const busy = ['running', 'stopping'].includes(current.status);
  $('composer').hidden = false;
  $('session-title').textContent = current.title || 'Untitled';
  $('session-path').textContent = current.workspace_label || 'Workspace unavailable';
  $('status').textContent = backendReady ? (current.status || 'idle') : 'Offline';
  $('status').className = `status ${busy ? 'busy' : ''}`;
  const notice = !backendReady ? BACKEND_UNAVAILABLE_NOTICE : current.notice;
  $('turn-state').textContent = (notice === 'Session state synchronized.' ? '' : notice) ||
    (!current.live
      ? (current.resumable
        ? 'Send a message to continue this saved session.'
        : 'This catalog entry cannot be resumed in Desktop.')
      : (busy ? 'Agent is working.' : ''));
  if ($('prompt').value !== (current.draft || '')) {
    $('prompt').value = current.draft || '';
  }
  const queueAdmission = canQueuePrompt(current);
  $('send').disabled = agentConversationView.isOpen() || !backendReady || !(canSubmitTurn(current) || canQueuePrompt(current));
  $('send').querySelector('span').textContent = queueAdmission ? 'Queue' : 'Send';
  $('send').title = `${queueAdmission ? 'Queue' : 'Send'} (${primaryModifier}⏎)`;
  $('cancel').disabled = agentConversationView.isOpen() || !backendReady || !current.active_turn_id;
  renderExecutionControls(current);
  commandCompletion.refresh();
  paintPromptSuggestion(promptSuggestion.current());

  if (current.messages.length === 0) {
    timelineRenderer.reset();
    timeline.replaceChildren(element(
      'div',
      'session-empty',
      !backendReady
        ? BACKEND_UNAVAILABLE_NOTICE
        : current.live
        ? 'This session is ready. Describe the change you want to make.'
        : 'Read your saved history, then send a message to continue.',
    ));
  } else {
    renderTimelineMessages(current);
  }
}

function renderTimelineMessages(current) {
  const canRead = backendAvailable(state) && !agentConversationView.isOpen() &&
    nativeSpeechCapabilities?.read_aloud === true;
  const messages = nativeSpeech?.project(current.messages, current.activity, canRead) || current.messages;
  timelineRenderer.render(current.id, messages);
}

function renderQueuedPrompts(current) {
  const list = $('queued-prompts');
  const items = current?.live && Array.isArray(current.queuedPrompts)
    ? current.queuedPrompts
    : [];
  list.hidden = items.length === 0;
  list.replaceChildren(...items.map((item) => {
    const row = element('div', 'queued-prompt');
    row.setAttribute('role', 'listitem');
    row.dataset.queueId = item.id;
    row.append(element(
      'span',
      'queued-prompt-text',
      item.unavailable ? 'Queued prompt unavailable' : item.display,
    ));
    const remove = element('button', 'quiet', 'Remove');
    remove.type = 'button';
    remove.disabled = !backendAvailable(state);
    remove.setAttribute('aria-label', `Remove queued prompt ${item.id.slice(0, 8)}`);
    remove.onclick = () => cancelQueuedPrompt(current.id, item.id).catch(showError);
    row.append(remove);
    return row;
  }));
}

function renderLegacyImport(session) {
  const panel = $('legacy-import-remediation');
  const button = $('legacy-import');
  const visible = Boolean(
    session?.import_required && !session.live &&
    !['offline', 'restoring'].includes(session.status),
  );
  const importing = session?.activation === 'importing';
  panel.hidden = !visible;
  button.disabled = !canImportDurableSession(session);
  button.textContent = importing ? 'Importing…' : 'Import and continue';
  $('legacy-import-copy').textContent = importing
    ? 'Copying the legacy history into canonical YHC storage.'
    : 'This legacy history is read-only until you confirm its previous producer is stopped.';
}

function renderSessionCreationControls() {
  const creating = sessionCreation.busy();
  const button = $('new-session');
  const label = button.querySelector('span');
  button.hidden = surface === 'web';
  button.disabled = creating || providerSetupBusy || !backendAvailable(state);
  button.setAttribute('aria-busy', String(creating));
  if (label) label.textContent = creating ? 'Creating session…' : 'New session';
}

function option(value, label, selected = false, disabled = false) {
  const item = document.createElement('option');
  item.value = value;
  item.textContent = label;
  item.selected = selected;
  item.disabled = disabled;
  return item;
}

function modelLabel(model) {
  const display = model?.display_name || model?.selector || 'Unnamed model';
  return display;
}

function renderExecutionControls(session) {
  const model = $('model-select');
  const reasoning = $('reasoning-select');
  const permission = $('permission-mode-select');
  const block = $('model-block');
  const remediation = $('model-remediation');
  const rebind = $('model-rebind');
  const execution = executionForDisplay(session);
  const unverified = execution?.status === 'unverified';
  $('execution-controls').hidden = !session || unverified ||
    (execution?.status === 'loading' && !execution.confirmed);
  $('execution-retry').hidden = !unverified;
  const scopeHint = $('execution-scope');
  scopeHint.hidden = !session?.active_turn_id;
  scopeHint.textContent = session?.active_turn_id
    ? 'Session controls unlock when the agent finishes. You can queue your next message now.'
    : '';
  const controlled = backendAvailable(state) && !unverified && Boolean(session?.live) &&
    !session.active_turn_id &&
    !['running', 'stopping', 'offline', 'restoring', 'saved'].includes(session.status) &&
    !['loading', 'updating'].includes(execution?.status);
  model.disabled = !controlled;
  reasoning.disabled = !controlled || !execution?.reasoningEffortSupported;
  permission.disabled = !controlled;
  model.replaceChildren(...(execution?.models || []).map((entry) => option(
    entry.selector || '', modelLabel(entry), entry.selector === execution.model,
  )));
  reasoning.replaceChildren(...(execution?.reasoningEffortOptions || ['default']).map(
    (value) => option(value, value, value === execution?.reasoningEffort),
  ));
  const safeModes = execution?.permissionModeOptions || [];
  const permissionOptions = safeModes.map((value) => option(
    value, ({default:'Ask before actions',plan:'Plan only',acceptEdits:'Allow edits',dontAsk:'No prompts',auto:'Auto review'})[value] || value, value === execution?.permissionMode,
  ));
  if (execution?.permissionMode && !safeModes.includes(execution.permissionMode)) {
    permissionOptions.unshift(option(
      execution.permissionMode,
      `Externally enabled: ${execution.permissionMode}`,
      true,
      true,
    ));
  }
  permission.replaceChildren(...permissionOptions);
  const remediationCopy = unverified
    ? 'Could not load the model and permissions. Retry before sending.'
    : execution?.dispatchBlock?.remediation || execution?.error || '';
  const rebindSelector = modelRebindSelector(session);
  block.textContent = remediationCopy;
  block.hidden = !remediationCopy;
  rebind.hidden = !rebindSelector;
  rebind.disabled = !rebindSelector;
  remediation.hidden = !remediationCopy && !rebindSelector;
}

function providerDisplayName(provider) {
  return {
    anthropic: 'Anthropic',
    openai: 'OpenAI',
    google: 'Google Gemini',
    deepseek: 'DeepSeek',
    qwen: 'Qwen',
    ark: 'Volcengine Ark',
  }[provider] || provider || 'Not configured';
}

function renderProviderSetup() {
  const settings = $('provider-settings');
  const hostGuidance = $('provider-host-guidance');
  const backendReady = backendAvailable(state);
  settings.hidden = !providerSetup.setupAvailable;
  settings.disabled = providerSetupBusy || sessionCreation.busy() || !backendReady;
  const settingsLabel = providerSetup.configured
    ? 'Change provider'
    : 'Configure provider';
  settings.setAttribute('aria-label', settingsLabel);
  settings.title = settingsLabel;
  hostGuidance.hidden = !providerSetup.hostGuidance;
  $('provider-card').classList.toggle(
    'is-configured',
    Boolean(providerSetup.configured || providerSetup.launchReady),
  );

  if (!backendReady) {
    $('provider-status').textContent = 'Backend offline';
    $('provider-detail').textContent = BACKEND_UNAVAILABLE_NOTICE;
    if ($('provider-dialog').open) {
      $('provider-dialog-status').textContent = BACKEND_UNAVAILABLE_NOTICE;
      $('provider-dialog-status').classList.add('error');
    }
  } else if (providerSetup.hostGuidance) {
    $('provider-status').textContent = 'Host managed';
    $('provider-detail').textContent =
      'Use the Desktop App or host process to change credentials.';
  } else if (!surface) {
    $('provider-status').textContent = 'Starting…';
    $('provider-detail').textContent = 'Checking local provider setup.';
  } else if (sharedSettings?.fields?.provider?.effective_value || sharedSettings?.fields?.model_profile?.effective_value) {
    $('provider-status').textContent = sharedSettings.fields.model_profile?.effective_value ||
      providerDisplayName(sharedSettings.fields.provider.effective_value);
    $('provider-detail').textContent = 'Shared defaults · runtime validates credentials on session creation.';
  } else if (providerSetup.configured) {
    $('provider-status').textContent = 'Desktop credentials saved';
    $('provider-detail').textContent = [
      providerDisplayName(providerSetup.provider),
      'Fallback only',
    ].filter(Boolean).join(' · ');
  } else if (providerSetup.errorCode === 'stored_profile_unavailable') {
    $('provider-status').textContent = 'Profile unavailable';
    $('provider-detail').textContent = 'Replace the saved provider setup to continue.';
  } else if (providerSetup.launchReady) {
    $('provider-status').textContent = 'Environment ready';
    $('provider-detail').textContent = 'Using the provider environment from launch.';
  } else {
    $('provider-status').textContent = 'Not configured';
    $('provider-detail').textContent = providerSetup.secureStorageAvailable
      ? 'Add an API key before your first prompt.'
      : 'Secure operating-system storage is unavailable.';
  }

  $('provider-save').disabled = !backendReady || providerSetupBusy || sessionCreation.busy() ||
    providerSetup.submitDisabled || Object.values(state.sessions).some((session) => session.live);
  $('provider-live-warning').hidden = !Object.values(state.sessions).some((session) => session.live);
  $('provider-cancel').disabled = providerSetupBusy;
  for (const control of $('provider-form').elements) {
    if (!['provider-save', 'provider-cancel'].includes(control.id)) {
      control.disabled = !backendReady || providerSetupBusy || sessionCreation.busy() ||
        providerSetup.submitDisabled;
    }
  }
}

function renderEmptyState() {
  const providerButton = timeline.querySelector('[data-empty-action="provider"]');
  const workspaceButton = timeline.querySelector('[data-empty-action="workspace"]');
  const copy = timeline.querySelector('#empty-copy');
  if (!providerButton || !workspaceButton || !copy) return;

  const backendReady = backendAvailable(state);
  timeline.querySelector('#empty-title').textContent = 'Your workbench';
  providerButton.hidden = !providerSetup.setupAvailable;
  providerButton.disabled = !backendReady || providerSetupBusy || sessionCreation.busy();
  providerButton.textContent = providerSetup.configured ? 'Manage credentials' : 'Add credentials';
  providerButton.className = 'quiet';
  workspaceButton.hidden = surface === 'web';
  workspaceButton.disabled = !backendReady || providerSetupBusy || sessionCreation.busy();
  workspaceButton.setAttribute('aria-busy', String(sessionCreation.busy()));
  workspaceButton.textContent = sessionCreation.busy()
    ? 'Creating session…'
    : 'Open workspace';
  workspaceButton.className = 'primary';
  copy.textContent = !backendReady ? BACKEND_UNAVAILABLE_NOTICE
    : surface === 'web'
      ? 'Browse sessions on this host. Open new folders in the Desktop App.'
      : 'Open a local folder or pick up a recent session.';
  providerButton.onclick = () => openProviderDialog();
  workspaceButton.onclick = () => beginSessionCreation();

  const summary = homeConfigurationSummary(surface, sharedSettings?.fields, providerSetup);
  $('home-model-title').textContent = summary.title;
  $('home-model-detail').textContent = summary.detail;
  $('home-model-selection').replaceChildren(...summary.entries.map(entry => {
    const row = element('div', 'home-model-entry');
    const value = element('dd', '', entry.value);
    value.append(element('small', 'home-source', entry.source));
    row.append(element('dt', '', entry.label), value);
    return row;
  }));
  const defaults = timeline.querySelector('[data-home-action="settings"]');
  defaults.disabled = !backendReady || providerSetupBusy || sessionCreation.busy();
  defaults.onclick = () => void settingsView.open(defaults);
  const browse = trigger => {
    if (window.innerWidth < 760) openSheet('navigation', trigger);
    else $('session-filter').focus();
  };
  const browseButton = timeline.querySelector('[data-home-action="browse"]');
  browseButton.hidden = surface !== 'web';
  browseButton.onclick = () => browse(browseButton);
  const all = timeline.querySelector('[data-home-action="all-sessions"]');
  all.onclick = () => browse(all);
  const catalogState = catalog?.snapshot();
  const recent = recentWorkbenchSessions(Object.values(state.sessions));
  $('home-session-status').textContent = catalogState?.error ||
    (catalogState?.loading ? 'Loading saved sessions…' : recent.length ? '' : 'No saved sessions yet. Your recent work will appear here.');
  const focused = document.activeElement?.dataset.homeSessionId;
  $('home-sessions').replaceChildren(...recent.map(session => {
    const row = element('button', 'home-session');
    row.type = 'button';
    row.dataset.homeSessionId = session.id;
    row.append(element('strong', '', session.title || 'Untitled'));
    row.append(element('span', 'home-session-project', session.workspace_label || 'Workspace unavailable'));
    row.append(element('small', 'home-session-state', session.attention ? 'Needs attention'
      : session.live ? ({running: 'Working', stopping: 'Stopping', restoring: 'Opening'})[session.status] || 'Live session'
      : 'Saved history'));
    row.onclick = () => { selectSession(session.id).catch(showError); };
    return row;
  }));
  if (focused) {
    const row = [...$('home-sessions').children].find(item => item.dataset.homeSessionId === focused);
    (row || all).focus({ preventScroll: true });
  }
}

function sessionDotClass(session) {
  if (session.attention) return 'is-attention';
  if (['running', 'stopping'].includes(session.status)) return 'is-busy';
  if (session.live) return 'is-live';
  return 'is-saved';
}

function renderSessionList() {
  const focusedRow = document.activeElement?.closest?.('[data-session-id]');
  const focusedSessionID = focusedRow?.dataset.sessionId;
  const focusedRole = document.activeElement?.classList.contains('session-close') ? '.session-close' : '.session-select';
  const query = $('session-filter').value;
  const matching = Object.values(state.sessions)
    .filter((session) => sessionMatchesQuery(
      session,
      query,
    ));
  const compact = prioritizeSessionRows(matching, { query, limit: 12 });
  const projection = prioritizeSessionRows(matching, {
    query,
    historyExpanded,
    limit: 12,
  });
  const groups = new Map();
  for (const session of projection.visible) {
    const row = element(
      'div',
      `session-row ${session.id === state.activeID ? 'active' : ''}`,
    );
    row.dataset.sessionId = session.id;
    const select = element('button', 'session-select');
    select.type = 'button';
    select.setAttribute('aria-current', session.id === state.activeID ? 'page' : 'false');
    select.append(element('strong', '', session.title || 'Untitled'));
    select.append(element(
      'small',
      '',
      [({idle:'Ready',saved:'Saved',running:'Working',stopping:'Stopping',restoring:'Opening'})[session.status] || session.status].filter(Boolean).join(' · ') || 'Unavailable',
    ));
    if (session.attention) {
      select.append(element('span', 'attention', 'Needs attention'));
    }
    select.onclick = () => {
      const selection = selectSession(session.id);
      if (openSheetKind === 'navigation') closeSheet();
      selection.catch(showError);
    };

    row.append(element('span', `session-dot ${sessionDotClass(session)}`));
    row.append(select);
    if (session.live) {
      const close = element('button', 'session-close', '×');
      close.type = 'button';
      close.title = 'Close session';
      close.setAttribute('aria-label', `Close ${session.title || 'session'}`);
      close.onclick = () => closeSession(session).catch(showError);
      row.append(close);
    }
    const workspace = session.workspace_label || 'Workspace unavailable';
    if (!groups.has(workspace)) groups.set(workspace, []);
    groups.get(workspace).push(row);
  }
  sessionList.replaceChildren(...Array.from(groups, ([workspace, rows]) => {
    const group = element('section', 'session-workspace');
    group.append(element('h2', 'workspace-group-title', workspace), ...rows);
    return group;
  }));
  if (!projection.visible.length) sessionList.append(element('p', 'session-list-empty', query ? 'No matching sessions.' : 'Your sessions will appear here.'));
  if (focusedSessionID) {
    const replacement = [...sessionList.querySelectorAll('[data-session-id]')].find((row) => row.dataset.sessionId === focusedSessionID);
    const focusTarget = replacement?.querySelector(focusedRole) ||
      replacement?.querySelector('.session-select') || $('session-filter');
    focusTarget.focus({ preventScroll: true });
  }

  const history = $('toggle-session-history');
  history.hidden = Boolean(query) || compact.hiddenCount === 0;
  history.textContent = historyExpanded
    ? 'Show recent sessions'
    : `Show ${compact.hiddenCount} older session${compact.hiddenCount === 1 ? '' : 's'}`;

  const catalogState = catalog?.snapshot();
  const loadMore = $('load-more-sessions');
  loadMore.hidden = !catalogState?.hasMore;
  loadMore.disabled = !backendAvailable(state) || !catalogState?.hasMore ||
    Boolean(catalogState?.loading);
  loadMore.textContent = catalogState?.loading ? 'Loading…' : 'Load more sessions';
  const catalogStatus = $('session-catalog-status');
  catalogStatus.textContent = !backendAvailable(state)
    ? BACKEND_UNAVAILABLE_NOTICE
    : (catalogState?.error ||
      (catalogState?.loading ? 'Loading saved sessions…' : ''));
}

function toolCallName(call) {
  return call.name || call.function?.name || 'Tool';
}

function renderMessage(message) {
  const card = element('article', `message ${message.role}`);
  card.append(element('span', 'label', message.role));
  if (message.toolCalls.length > 0) {
    card.append(element(
      'div',
      'tool-calls',
      message.toolCalls.map(toolCallName).join(', '),
    ));
  }
  if (message.reasoningContent) {
    const details = element('details', 'reasoning');
    details.append(element('summary', '', 'Reasoning'));
    details.append(element('div', '', message.reasoningContent));
    card.append(details);
  }
  const body = message.content ||
    (message.toolCalls.length > 0 ? 'Tool call requested.' : '');
  const content = renderMessageContent(document, message.role, body);
  card.append(content);
  if (message.readAloud) {
    const id = state.activeID;
    const button = element('button', 'quiet', 'Read aloud');
    button.type = 'button';
    button.title = 'Send this answer to DeepSeek for speech synthesis';
    button.onclick = () => nativeSpeech?.readAloud(id, content.innerText.trim());
    card.append(button);
  }
  return card;
}

function updateMessage(card, message) {
  const current = card.querySelector('.message-content');
  if (!current) return renderMessage(message);
  const body = message.content ||
    (message.toolCalls.length > 0 ? 'Tool call requested.' : '');
  renderMessageContent(document, message.role, body, current);
  return card;
}

function renderActivity(current) {
  if (!workbenchPanels.hasNative('activity')) return;
  const items = current?.activity || [];
  if (inspectorView === 'activity') {
    $('activity-count').textContent = String(items.length);
  }
  const entries = items.slice(-25).reverse().flatMap((item) => {
    const presentation = activityPresentation(item);
    return presentation ? [{ item, presentation }] : [];
  });
  if (entries.length === 0) {
    const empty = element('div', 'activity-empty');
    empty.append(element('strong', '', 'No activity yet'));
    empty.append(element('span', '', 'Work progress will appear here.'));
    activity.replaceChildren(empty);
    return;
  }
  const groups = new Map();
  const open = new Set(Array.from(activity.querySelectorAll('details[open]'), group => group.dataset.turnId));
  const previous = new Set(Array.from(activity.querySelectorAll('details'), group => group.dataset.turnId));
  for (const {item, presentation} of entries) {
    let group = groups.get(item.turnID);
    if (!group) {
      group = element('details', 'activity-turn');
      group.dataset.turnId = item.turnID;
      group.open = open.has(item.turnID) || (!groups.size && !previous.has(item.turnID));
      const when = new Date(item.timestamp).toLocaleTimeString([], {hour:'2-digit', minute:'2-digit'});
      group.append(element('summary', '', 'Turn · ' + when));
      groups.set(item.turnID, group);
    }
    const row = element('div', 'activity-item');
    row.dataset.kind = item.kind;
    row.dataset.state = item.state;
    row.append(element('span', 'activity-dot'));
    const body = element('div', 'activity-body');
    body.append(element('span', 'activity-type', presentation.title));
    body.append(element('span', 'activity-text', presentation.detail));
    row.append(body);
    group.append(row);
  }
  activity.replaceChildren(...groups.values());
}

function renderReview(current) {
  if (!workbenchPanels.hasNative('changes')) return;
  const review = current?.review || {};
  const inactive = !backendAvailable(state) || !current?.live ||
    ['offline', 'restoring', 'saved'].includes(current.status);
  $('refresh-review').disabled = inactive || review.status === 'loading';
  $('ignore-whitespace').disabled = inactive || review.status === 'loading';
  if ($('ignore-whitespace').checked !== Boolean(review.ignoreWhitespace)) {
    $('ignore-whitespace').checked = Boolean(review.ignoreWhitespace);
  }
  if (inspectorView === 'changes') {
    $('activity-count').textContent = String(review.sources?.length || 0);
  }

  if (!current) {
    $('review-status').textContent =
      'Open a live session to inspect tracked worktree changes.';
    reviewDiffView.clear();
    return;
  }
  if (!backendAvailable(state)) {
    $('review-status').textContent = BACKEND_UNAVAILABLE_NOTICE;
    reviewDiffView.clear();
    return;
  }
  if (inactive) {
    $('review-status').textContent =
      'Resume this saved session before inspecting its worktree.';
    reviewDiffView.clear();
    return;
  }
  if (review.status === 'loading') {
    $('review-status').textContent = 'Reading tracked changes against HEAD…';
    reviewDiffView.clear();
    return;
  }
  if (review.status === 'error') {
    $('review-status').textContent = review.error || 'Review failed.';
    reviewDiffView.clear();
    return;
  }
  if (review.status !== 'ready') {
    $('review-status').textContent =
      'Inspect the current tracked worktree changes without running a shell.';
    reviewDiffView.clear();
    return;
  }
  const sources = Array.isArray(review.sources) ? review.sources : [];
  if (sources.length === 0) {
    $('review-status').textContent =
      'No Git worktree with a committed HEAD was found for this session.';
    reviewDiffView.clear();
    return;
  }
  const truncated = sources.some((source) => source.truncated);
  $('review-status').textContent = truncated
    ? 'Large diff: Git stopped at the output cap; the digest covers this prefix.'
    : `Tracked changes against HEAD · ${formatReviewTime(review.generatedAt)}`;
  reviewDiffView.render(sources);
}

function renderTasks(current) {
  if (!workbenchPanels.hasNative('tasks')) {
    agentDetailView.render(current, backendAvailable(state), false);
    return;
  }
  taskExplorerView.render(current, backendAvailable(state));
  agentDetailView.render(current, backendAvailable(state), inspectorView === 'tasks' &&
    !sheetProjection(window.innerWidth, openSheetKind).inspectorHidden);
  if (inspectorView === 'tasks') {
    const snapshot = canReadTaskExplorer(current, backendAvailable(state)) ? current?.tasks?.snapshot : null;
    $('activity-count').textContent = String(snapshot ? snapshot.work_items.length + snapshot.executions.length : 0);
  }
}

function formatReviewTime(value) {
  const timestamp = Date.parse(value || '');
  if (!Number.isFinite(timestamp)) return 'just now';
  return new Date(timestamp).toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function activateInspectorPanel(panel, { focusRemoved = false } = {}) {
  inspectorView = panel?.kind === 'native' ? panel.id : '';
  $('activity-count').hidden = panel?.kind !== 'native';
  render();
  if (!panel) {
    if (focusRemoved) {
      if (!sheetProjection(window.innerWidth, openSheetKind).inspectorHidden) $('inspector-close').focus();
      else $('prompt').focus();
    }
    return;
  }
  const current = activeSession(state);
  if (
    inspectorView === 'changes' &&
    backendAvailable(state) &&
    current?.live &&
    !['offline', 'restoring', 'saved'].includes(current.status)
  ) {
    void loadReview();
  }
  if (inspectorView === 'tasks') void loadTasks();
}

function bootstrapWorkbenchPanels() {
  workbenchPanelRefresh = createWorkbenchPanelRefresh({
    request: () => api('listWorkbenchPanels'),
    unavailable: workbenchPanels.setUnavailable,
    apply: (catalog) => {
      if (workbenchPanels.replaceCatalog({
        nativePanels: catalog.native_panels,
        stale: catalog.stale,
        panels: catalog.panels,
      })) {
        workbenchPanels.render(activeSession(state));
      }
    },
    document,
    window,
    active: () => backendAvailable(state),
  });
  workbenchPanelRefresh.start();
}

async function loadTasks() {
  const current = activeSession(state);
  if (!canReadTaskExplorer(current, backendAvailable(state)) || current.tasks.status === 'loading') return;
  agentDetailView.close();
  const requestID = ++taskRequestID;
  dispatch({ type: 'SESSION_TASKS_LOADING', id: current.id, requestID });
  try {
    const response = await api('getTaskExplorer', { sessionID: current.id });
    dispatch({ type: 'SESSION_TASKS_SUCCESS', id: current.id, requestID, response });
  } catch (error) {
    dispatch({ type: 'SESSION_TASKS_FAILED', id: current.id, requestID, error: error.message });
  }
}

async function loadReview() {
  const current = activeSession(state);
  if (
    !backendAvailable(state) ||
    !current?.live ||
    ['offline', 'restoring', 'saved'].includes(current.status)
  ) {
    return;
  }
  const requestID = ++reviewRequestID;
  const ignoreWhitespace = $('ignore-whitespace').checked;
  dispatch({
    type: 'SESSION_REVIEW_LOADING',
    id: current.id,
    requestID,
    ignoreWhitespace,
  });
  try {
    const response = await api('reviewDiff', {
      sessionID: current.id,
      ignoreWhitespace,
    });
    dispatch({
      type: 'SESSION_REVIEW_SUCCESS',
      id: current.id,
      requestID,
      response,
    });
  } catch (error) {
    dispatch({
      type: 'SESSION_REVIEW_FAILED',
      id: current.id,
      requestID,
      error: error.message,
    });
  }
}

const permissionScopeLabels = Object.freeze({
  allow_once: 'Allow once',
  allow_session: 'Allow for this session',
  allow_always: 'Always allow',
});

function interactionButton(label, className, onClick, disabled = false) {
  const button = element('button', className, label);
  button.type = 'button';
  button.disabled = disabled;
  button.onclick = onClick;
  return button;
}

function interactionDetails(interaction, review) {
  const details = element('details', 'interaction-details');
  details.append(element('summary', '', 'Technical details'));
  const rows = [['Request ID', interaction.requestID]];
  if (interaction.kind === 'plan_approval') {
    rows.push(['Plan revision', interaction.planApproval?.revision]);
    if (/^sha256:[a-f0-9]{64}$/.test(review?.digest || '')) {
      rows.push(['Reviewed digest', review.digest]);
    }
  }
  const list = element('dl');
  for (const [label, value] of rows) {
    if (value === '' || value === null || value === undefined) continue;
    list.append(element('dt', '', label), element('dd', '', String(value)));
  }
  details.append(list);
  return details;
}

function setInteractionDraft(sessionID, requestID, patch, rerender = false) {
  const action = {
    type: 'INTERACTION_DRAFT_UPDATE',
    id: sessionID,
    requestID,
    patch,
  };
  if (rerender) {
    dispatch(action);
    return;
  }
  state = reducer(state, action);
  if (sessionID === state.activeID && Object.hasOwn(patch, 'error')) {
    $('interaction-error').hidden = !patch.error;
    $('interaction-error').textContent = patch.error || '';
  }
  interactionSignature = currentInteractionSignature(activeSession(state));
}

function currentInteractionSignature(session) {
  const pending = activeInteraction(session);
  const activeDraft = pending ? interactionDraft(session, pending.request_id || pending.requestID) : null;
  return JSON.stringify([session?.id, pending, activeDraft, backendAvailable(state)]);
}

function renderInteraction(session) {
  const queueSize = Math.max(0, (session?.interactions?.length || 0) - 1);
  $('interaction-queue').hidden = queueSize === 0;
  $('interaction-queue').textContent = `${queueSize} more waiting`;
  const signature = currentInteractionSignature(session);
  if (signature === interactionSignature) return;
  interactionSignature = signature;
  const pending = activeInteraction(session);
  const panel = $('interaction-panel');
  if (pending && panel.hidden) makeRoomForInteraction();
  panel.hidden = !pending;
  if (!pending) {
    $('interaction-body').replaceChildren();
    $('interaction-actions').replaceChildren();
    $('interaction-error').hidden = true;
    return;
  }

  const interaction = interactionViewModel(pending);
  const draft = interactionDraft(session, interaction.requestID);
  $('interaction-kind').textContent = interaction.kind.replaceAll('_', ' ');
  $('interaction-queue').hidden = queueSize === 0;
  $('interaction-queue').textContent = `${queueSize} more waiting`;
  $('interaction-body').replaceChildren();
  $('interaction-actions').replaceChildren();
  $('interaction-error').hidden = !draft.error;
  $('interaction-error').textContent = draft.error || '';

  if (!interaction.actionable) {
    renderUnknownInteraction(session, interaction);
    return;
  }
  switch (interaction.kind) {
    case 'permission':
      renderPermissionInteraction(session, interaction, draft, pending);
      break;
    case 'question':
      renderQuestionInteraction(session, interaction, draft, pending);
      break;
    case 'plan_approval':
      renderPlanInteraction(session, interaction, draft, pending);
      break;
    case 'repeated_tool':
      renderRepeatedToolInteraction(session, interaction, draft, pending);
      break;
    default:
      renderUnknownInteraction(session, interaction);
  }
}

function renderUnknownInteraction(session, interaction) {
  $('interaction-title').textContent = 'Interaction unavailable';
  $('interaction-body').replaceChildren(
    element('p', 'interaction-copy', 'This interaction type is not supported by this client. Reload session state before continuing.'),
    interactionDetails(interaction),
  );
  $('interaction-actions').replaceChildren(interactionButton(
    'Reload session',
    'primary',
    () => reloadInteractionSnapshot(session.id).catch(showError),
  ));
}

function renderPermissionInteraction(session, interaction, draft, pending) {
  const permission = interaction.permission;
  const resolving = draft.submitting;
  $('interaction-title').textContent = permission.toolLabel || 'Permission required';
  const body = [
    element(
      'p',
      'interaction-copy',
      permission.available
        ? permission.summary
        : 'Only a one-time approval is available because safe action details could not be projected.',
    ),
  ];
  if (permission.evidence.length > 0) {
    const evidence = element('dl', 'interaction-evidence');
    for (const item of permission.evidence) {
      evidence.append(
        element('dt', '', item.label),
        element('dd', '', item.value),
      );
    }
    body.push(evidence);
  }
  body.push(interactionDetails(interaction));
  $('interaction-body').replaceChildren(...body);

  const actions = [];
  for (const scope of permission.grantScopes) {
    const label = permissionScopeLabels[scope];
    if (!label) continue;
    actions.push(interactionButton(
      label,
      actions.length === 0 ? 'primary' : 'quiet',
      () => submitInteraction(
        session.id,
        interaction,
        buildPermissionResolution(pending, { decision: scope }),
      ).catch(showError),
      resolving,
    ));
  }
  actions.push(
    interactionButton(
      'Deny',
      'quiet',
      () => submitInteraction(
        session.id,
        interaction,
        buildPermissionResolution(pending, { decision: 'deny' }),
      ).catch(showError),
      resolving,
    ),
    interactionButton(
      'Cancel',
      'quiet',
      () => submitInteraction(
        session.id,
        interaction,
        buildPermissionResolution(pending, { decision: 'cancelled' }),
      ).catch(showError),
      resolving,
    ),
  );
  $('interaction-actions').replaceChildren(...actions);
}

function questionAnswer(draft, questionID) {
  const answer = draft.answers?.[questionID] || {};
  return {
    optionIDs: Array.isArray(answer.optionIDs) ? answer.optionIDs : [],
    text: String(answer.text || ''),
  };
}

function questionStepReady(question, answer) {
  const text = answer.text.trim();
  if (question.options.length === 0) return text.length > 0;
  if (question.multiSelect) return answer.optionIDs.length > 0 || text.length > 0;
  return (answer.optionIDs.length === 1) !== (text.length > 0);
}

function updateQuestionAnswer(session, interaction, question, answer) {
  const currentDraft = interactionDraft(
    state.sessions[session.id],
    interaction.requestID,
  );
  setInteractionDraft(session.id, interaction.requestID, {
    answers: { ...currentDraft.answers, [question.id]: answer },
    error: '',
  });
  const next = $('interaction-next');
  if (next) next.disabled = !questionStepReady(question, answer);
}

function renderQuestionInteraction(session, interaction, draft, pending) {
  const questions = interaction.question.questions;
  const step = Math.max(0, Math.min(Number(draft.step || 0), questions.length));
  const resolving = draft.submitting;
  $('interaction-title').textContent = step === questions.length
    ? 'Review answers'
    : (questions[step].header || 'Question');

  if (step === questions.length) {
    renderQuestionReview(session, interaction, draft);
  } else {
    renderQuestionStep(session, interaction, draft, questions[step], step);
  }

  const actions = [];
  if (step > 0) {
    actions.push(interactionButton('Back', 'quiet', () => {
      setInteractionDraft(session.id, interaction.requestID, { step: step - 1, error: '' }, true);
    }, resolving));
  }
  if (step < questions.length) {
    const answer = questionAnswer(draft, questions[step].id);
    const next = interactionButton(
      step === questions.length - 1 ? 'Review answers' : 'Next',
      'primary',
      () => setInteractionDraft(
        session.id,
        interaction.requestID,
        { step: step + 1, error: '' },
        true,
      ),
      resolving || !questionStepReady(questions[step], answer),
    );
    next.id = 'interaction-next';
    actions.push(next);
  } else {
    actions.push(interactionButton(
      'Submit answers',
      'primary',
      () => submitInteraction(
        session.id,
        interaction,
        buildQuestionResolution(pending, {
          outcome: 'submit',
          answers: questionResolutionAnswers(interaction, draft),
        }),
      ).catch(showError),
      resolving,
    ));
  }
  actions.push(
    interactionButton(
      'Discuss instead',
      'quiet',
      () => submitInteraction(
        session.id,
        interaction,
        buildQuestionResolution(pending, { outcome: 'discuss' }),
        true,
      ).catch(showError),
      resolving,
    ),
    interactionButton(
      'Cancel',
      'quiet',
      () => submitInteraction(
        session.id,
        interaction,
        buildQuestionResolution(pending, { outcome: 'cancel' }),
      ).catch(showError),
      resolving,
    ),
  );
  $('interaction-actions').replaceChildren(...actions);
}

function questionResolutionAnswers(interaction, draft) {
  return interaction.question.questions.map((question) => {
    const answer = questionAnswer(draft, question.id);
    return {
      question_id: question.id,
      ...(answer.optionIDs.length > 0 ? { option_ids: answer.optionIDs } : {}),
      ...(answer.text ? { text: answer.text } : {}),
    };
  });
}

function renderQuestionStep(session, interaction, draft, question, step) {
  const answer = questionAnswer(draft, question.id);
  const promptID = `interaction-question-${step}-prompt`;
  const helpID = `interaction-question-${step}-help`;
  const progress = element(
    'p',
    'question-progress',
    `Question ${step + 1} of ${interaction.question.questions.length}`,
  );
  const text = element('p', 'question-text', question.text);
  text.id = promptID;
  const help = element(
    'p',
    'question-help',
    question.options.length === 0
      ? 'Enter an answer to continue.'
      : (question.multiSelect
        ? 'Choose one or more options, type Other, or use both.'
        : 'Choose one option or type Other.'),
  );
  help.id = helpID;
  const options = element('div', 'question-options');
  options.setAttribute('role', 'group');
  options.setAttribute('aria-labelledby', promptID);
  options.setAttribute('aria-describedby', helpID);
  const optionControls = [];
  for (const optionModel of question.options) {
    const control = document.createElement('input');
    control.type = question.multiSelect ? 'checkbox' : 'radio';
    control.name = `question-${interaction.requestID}-${question.id}`;
    control.value = optionModel.id;
    control.checked = answer.optionIDs.includes(optionModel.id);
    control.onchange = () => {
      const latest = questionAnswer(
        interactionDraft(state.sessions[session.id], interaction.requestID),
        question.id,
      );
      let optionIDs;
      if (question.multiSelect) {
        optionIDs = control.checked
          ? [...new Set([...latest.optionIDs, optionModel.id])]
          : latest.optionIDs.filter((id) => id !== optionModel.id);
      } else {
        optionIDs = [optionModel.id];
        editor.value = '';
      }
      updateQuestionAnswer(session, interaction, question, {
        optionIDs,
        text: question.multiSelect ? latest.text : '',
      });
    };
    const copy = element('span', 'question-option-copy');
    copy.append(element('strong', '', optionModel.label));
    if (optionModel.description) {
      copy.append(element('span', 'question-option-description', optionModel.description));
    }
    const label = element('label', 'question-option');
    label.append(control, copy);
    options.append(label);
    optionControls.push(control);
  }

  const other = element('label', 'question-other');
  other.append(element(
    'span',
    '',
    question.options.length === 0 ? 'Your answer' : 'Other',
  ));
  const editor = document.createElement('textarea');
  editor.rows = 2;
  editor.value = answer.text;
  editor.setAttribute('aria-describedby', helpID);
  editor.placeholder = question.options.length === 0
    ? 'Type your answer…'
    : 'Type another answer…';
  editor.oninput = () => {
    const latest = questionAnswer(
      interactionDraft(state.sessions[session.id], interaction.requestID),
      question.id,
    );
    if (!question.multiSelect) {
      for (const control of optionControls) control.checked = false;
    }
    updateQuestionAnswer(session, interaction, question, {
      optionIDs: question.multiSelect ? latest.optionIDs : [],
      text: editor.value,
    });
  };
  other.append(editor);
  $('interaction-body').replaceChildren(
    progress,
    text,
    help,
    options,
    other,
    interactionDetails(interaction),
  );
}

function renderQuestionReview(session, interaction, draft) {
  const list = element('ol', 'question-review');
  interaction.question.questions.forEach((question, index) => {
    const answer = questionAnswer(draft, question.id);
    const selected = question.options
      .filter((optionModel) => answer.optionIDs.includes(optionModel.id))
      .map((optionModel) => optionModel.label);
    if (answer.text.trim()) selected.push(answer.text.trim());
    const copy = element('div');
    copy.append(
      element('strong', '', question.header || `Question ${index + 1}`),
      element('p', '', selected.join(', ') || 'No answer'),
    );
    const edit = interactionButton('Edit', 'quiet', () => {
      setInteractionDraft(session.id, interaction.requestID, { step: index, error: '' }, true);
    });
    const row = element('li');
    row.append(copy, edit);
    list.append(row);
  });
  $('interaction-body').replaceChildren(list, interactionDetails(interaction));
}

function renderPlanInteraction(session, interaction, draft, pending) {
  const planApproval = interaction.planApproval;
  const review = draft.planReview;
  const resolving = draft.submitting;
  const targetMode = planApproval.targetModes.includes(draft.targetMode)
    ? draft.targetMode
    : (planApproval.targetModes[0] || '');
  $('interaction-title').textContent = `Review plan revision ${planApproval.revision}`;
  const body = [];
  if (!planApproval.reviewAvailable) {
    body.push(element('p', 'plan-review-status', 'Plan review is unavailable. Reload the session before continuing.'));
  } else if (review.status === 'loading') {
    body.push(element('p', 'plan-review-status', 'Loading the exact plan revision…'));
  } else if (review.status === 'error') {
    body.push(element('p', 'plan-review-status', review.error || 'Plan review could not be loaded.'));
  } else if (review.status === 'ready') {
    const reviewPanel = element('div', 'plan-review');
    reviewPanel.append(renderMessageContent(document, 'assistant', review.content));
    body.push(reviewPanel);
    if (!targetMode) {
      body.push(element(
        'p',
        'plan-review-status',
        'No valid post-approval mode was provided. Reload the session before continuing.',
      ));
    } else {
      const target = element('label', 'plan-target');
      target.append(element('span', '', 'After approval'));
      const selector = document.createElement('select');
      selector.replaceChildren(...planApproval.targetModes.map((mode) => option(
        mode,
        mode === 'bypassPermissions' ? 'Continue without permission prompts' : `Return to ${mode} mode`,
        mode === targetMode,
      )));
      selector.onchange = () => setInteractionDraft(
        session.id,
        interaction.requestID,
        { targetMode: selector.value, error: '' },
        true,
      );
      target.append(selector);
      body.push(target);
      const feedback = element('label', 'plan-feedback');
      feedback.append(element('span', '', 'Revision feedback'));
      const editor = document.createElement('textarea');
      editor.rows = 3;
      editor.value = draft.feedback || '';
      editor.placeholder = 'Describe what should change in the plan…';
      editor.oninput = () => {
        setInteractionDraft(
          session.id,
          interaction.requestID,
          { feedback: editor.value, error: '' },
        );
        const revise = $('interaction-revise');
        if (revise) revise.disabled = !editor.value.trim();
      };
      feedback.append(editor);
      body.push(feedback);
    }
    body.push(interactionDetails(interaction, review));
  }
  $('interaction-body').replaceChildren(...body);

  const actions = [];
  if (!planApproval.reviewAvailable || (review.status === 'ready' && !targetMode)) {
    actions.push(interactionButton(
      'Reload session',
      'primary',
      () => reloadInteractionSnapshot(session.id).catch(showError),
      resolving,
    ));
  } else if (review.status === 'error') {
    actions.push(interactionButton(
      'Retry review',
      'primary',
      () => loadInteractionPlan(session.id, interaction.requestID).catch(showError),
      resolving,
    ));
  }
  if (review.status === 'ready' && targetMode) {
    const revise = interactionButton(
      'Request changes',
      'quiet',
      () => {
        const currentDraft = interactionDraft(
          state.sessions[session.id],
          interaction.requestID,
        );
        return submitInteraction(
          session.id,
          interaction,
          buildPlanResolution(pending, {
            outcome: 'revise',
            target_mode: targetMode,
            feedback: currentDraft.feedback,
            confirmed: false,
          }, currentDraft.planReview),
        ).catch(showError);
      },
      resolving || !String(draft.feedback || '').trim(),
    );
    revise.id = 'interaction-revise';
    actions.push(
      interactionButton(
        targetMode === 'bypassPermissions' ? 'Approve and bypass prompts' : 'Approve plan',
        'primary',
        () => approvePlanInteraction(
          session,
          interaction,
          draft,
          pending,
          targetMode,
        ).catch(showError),
        resolving,
      ),
      revise,
      interactionButton(
        'Cancel plan',
        'quiet',
        () => submitInteraction(
          session.id,
          interaction,
          buildPlanResolution(pending, {
            outcome: 'cancel',
            target_mode: targetMode,
            confirmed: false,
          }, draft.planReview),
        ).catch(showError),
        resolving,
      ),
    );
  }
  $('interaction-actions').replaceChildren(...actions);
  if (planApproval.reviewAvailable && review.status === 'idle') {
    void loadInteractionPlan(session.id, interaction.requestID).catch(showError);
  }
}

async function approvePlanInteraction(
  session,
  interaction,
  draft,
  pending,
  targetMode,
) {
  let confirmed = false;
  if (targetMode === 'bypassPermissions') {
    confirmed = await requestConfirmation(
      'Continue without permission prompts?',
      'This plan requests bypassPermissions mode. Future tool actions in this run may proceed without individual approval prompts.',
    );
    if (!confirmed) return;
  }
  await submitInteraction(
    session.id,
    interaction,
    buildPlanResolution(pending, {
      outcome: 'approve',
      target_mode: targetMode,
      confirmed,
    }, draft.planReview),
  );
}

function renderRepeatedToolInteraction(session, interaction, draft, pending) {
  const repeatedTool = interaction.repeatedTool;
  const resolving = draft.submitting;
  $('interaction-title').textContent = 'Repeated tool call detected';
  $('interaction-body').replaceChildren(
    element('p', 'repeated-warning', repeatedTool.explanation),
    element('p', 'interaction-copy', `Attempt ${repeatedTool.attempt}. Continue only if repeating this exact call is intentional.`),
    interactionDetails(interaction),
  );
  const actions = repeatedTool.outcomes.flatMap((outcome) => {
    const label = outcome === 'continue'
      ? 'Continue once'
      : (outcome === 'stop' ? 'Stop and change strategy' : '');
    if (!label) return [];
    return [interactionButton(
      label,
      outcome === 'continue' ? 'primary' : 'quiet',
      () => submitInteraction(
        session.id,
        interaction,
        buildRepeatedToolResolution(pending, { outcome }),
      ).catch(showError),
      resolving,
    )];
  });
  $('interaction-actions').replaceChildren(...actions);
}

function selectWorkspace() {
  if (surface === 'web' || !backendAvailable(state)) return Promise.resolve(null);
  return transport.selectWorkspace();
}

function providerSetupMessage(reason = '') {
  if (reason) return reason;
  if (!providerSetup.secureStorageAvailable) {
    return 'Secure operating-system credential storage is unavailable on this machine.';
  }
  if (providerSetup.errorCode === 'stored_profile_unavailable') {
    return 'The saved provider profile could not be opened. Replace it to continue.';
  }
  return providerSetup.configured
    ? 'Enter an API key to replace the current provider launch profile.'
    : 'Choose a provider and save an API key to start your first session.';
}

function openProviderDialog(reason = '') {
  if (sessionCreation.busy()) return;
  if (!backendAvailable(state)) {
    $('turn-state').textContent = BACKEND_UNAVAILABLE_NOTICE;
    return;
  }
  if (!providerSetup.setupAvailable) {
    $('turn-state').textContent =
      'Provider setup is managed by the Desktop App or host process.';
    return;
  }
  const providerSelect = $('provider-select');
  providerSelect.value = [...providerSelect.options].some(option => option.value === providerSetup.provider)
    ? providerSetup.provider
    : 'openai';
  $('provider-model').value = providerSetup.model || 'default';
  $('provider-base-url').value = providerSetup.baseURL || '';
  $('provider-api-key').value = '';
  const status = $('provider-dialog-status');
  status.textContent = providerSetupMessage(reason);
  status.classList.toggle('error', Boolean(reason || providerSetup.errorCode));
  renderProviderSetup();
  if (!$('provider-dialog').open) $('provider-dialog').showModal();
  requestAnimationFrame(() => (
    providerSetup.configured ? $('provider-api-key') : $('provider-select')
  ).focus());
}

function closeProviderDialog() {
  if (providerSetupBusy) return;
  $('provider-api-key').value = '';
  if ($('provider-dialog').open) $('provider-dialog').close();
}

function providerConfigurationFailure(error) {
  const message = String(error?.message || 'Provider setup failed.');
  if (/close all live sessions/i.test(message)) {
    return 'Close every live session before changing the provider.';
  }
  if (/encryption|secure storage|safe storage/i.test(message)) {
    return 'Secure operating-system credential storage is unavailable.';
  }
  if (/valid base url/i.test(message)) return 'Enter a valid HTTP(S) base URL.';
  if (/valid model/i.test(message)) return 'Enter a valid model name.';
  if (/provider key/i.test(message)) return 'Enter a valid API key.';
  return message;
}

async function retryAfterProviderSetup() {
  if (backendAvailable(state) && pendingWorkspace.pending()) {
    // Successful provider setup replaced the backend. Its predecessor's
    // process-local workspace capability cannot be retried in this process.
    // Re-enter normal native selection; never retain a renderer path or
    // silently register the previous folder against the replacement backend.
    pendingWorkspace.clear();
    await sessionCreation.begin();
  }
}

async function configureProvider(event) {
  event.preventDefault();
  if (!backendAvailable(state) || providerSetupBusy || sessionCreation.busy() ||
    !providerSetup.setupAvailable) return;
  const apiKeyInput = $('provider-api-key');
  let apiKey = apiKeyInput.value;
  const submission = {
    provider: $('provider-select').value,
    model: $('provider-model').value,
    baseURL: $('provider-base-url').value,
    apiKey,
  };
  providerSetupBusy = true;
  $('provider-dialog-status').textContent = 'Encrypting provider profile and restarting backend…';
  $('provider-dialog-status').classList.remove('error');
  render();
  let configured = false;
  try {
    const status = await transport.configureProvider(submission);
    providerSetup = providerSetupProjection(surface, status);
    configured = true;
  } catch (error) {
    const status = $('provider-dialog-status');
    status.textContent = providerConfigurationFailure(error);
    status.classList.add('error');
  } finally {
    submission.apiKey = '';
    apiKey = '';
    apiKeyInput.value = '';
    providerSetupBusy = false;
    render();
  }
  if (!configured) return;
  closeProviderDialog();
  try {
    await retryAfterProviderSetup();
  } catch (error) {
    showSessionCreationError(sessionScopedError(
      new Error(`Provider saved. Session could not start: ${error.message}`),
      error?.yhcSessionID,
    ));
  }
}

async function createSessionForWorkspace(workspace) {
  if (!backendAvailable(state)) {
    throw new Error(BACKEND_UNAVAILABLE_NOTICE);
  }
  if (!workspace?.workspace_handle || !workspace?.workspace_label) {
    throw new Error('Workspace selection is required.');
  }
  const summary = await api('createSession', {
    workspaceHandle: workspace.workspace_handle,
  });
  return activateCreatedSession(summary, {
    activate(created) {
      prepareSessionHydration(created, '', false);
      dispatch({ type: 'SESSION_SELECT', id: created.id }, 'bottom');
      clearSessionCreationNotice();
    },
    async hydrate(created) {
      await hydratePreparedSession(created);
      if (inspectorView === 'changes' && state.activeID === created.id) {
        await loadReview();
      }
      if (inspectorView === 'tasks' && state.activeID === created.id) await loadTasks();
    },
  }).catch(error => { throw sessionScopedError(error, summary.id); });
}

async function createSession() {
  if (!backendAvailable(state)) return null;
  const workspace = await selectWorkspace();
  if (!workspace) return;
  // Only the runtime can resolve project settings and host credentials.
  // Missing Desktop vault metadata must never block a valid shared setup.
  return pendingWorkspace.attempt(workspace);
}

async function loadExecutionSettings(sessionID, mutation = null) {
  const session = state.sessions[sessionID];
  if (!backendAvailable(state) || !session?.live ||
    session.status === 'restoring') return;
  const requestID = ++executionRequestID;
  dispatch({
    type: 'EXECUTION_SETTINGS_LOADING',
    id: sessionID,
    requestID,
    mutation: Boolean(mutation),
  });
  try {
    const response = mutation
      ? await api('updateExecutionSetting', { sessionID, ...mutation })
      : await api('getExecutionSettings', { sessionID });
    dispatch({
      type: 'EXECUTION_SETTINGS_SUCCESS',
      id: sessionID,
      requestID,
      response,
    });
  } catch (error) {
    dispatch({
      type: 'EXECUTION_SETTINGS_FAILED',
      unsupported: error.status === 501 && error.code === 'execution_settings_unavailable',
      id: sessionID,
      requestID,
      error: error.message,
    });
  }
}

async function selectSession(id) {
  dispatch({ type: 'SESSION_SELECT', id }, 'bottom');
  const session = state.sessions[id];
  if (!session) return;
  if (!backendAvailable(state)) return;
  // Closing can outlast the confirmation dialog while desktop targets detach.
  // Only an explicit selection requests a history read after that close.
  const closing = closingSessions.get(id);
  if (closing) {
    closing.readHistory = true;
    return;
  }
  if (!session.live) {
    await loadTranscript(id, true);
    return;
  }
  if (session.status !== 'restoring') {
    startStream(id);
  }
  if (inspectorView === 'changes') await loadReview();
  if (inspectorView === 'tasks') await loadTasks();
}

async function closeSession(session) {
  const confirmed = await requestConfirmation(
    'Close session?',
    `Close "${session.title || 'this session'}"? ` +
      (session.resumable
        ? 'The durable transcript will remain available to resume later.'
        : (session.durable
          ? 'The durable transcript will remain read-only in Desktop.'
          : 'This empty session has no durable transcript yet.')),
    'Close',
  );
  if (!confirmed || closingSessions.has(session.id)) return;
  const closing = { readHistory: false };
  if (session.live) {
    closingSessions.set(session.id, closing);
    try {
      await api('closeSession', { sessionID: session.id });
    } finally {
      closingSessions.delete(session.id);
    }
  }
  attachAttempts.delete(session.id);
  queueAttempts.delete(session.id);
  turnDraftAttempts.delete(session.id);
  stopStream(session.id);
  const latest = state.sessions[session.id];
  if (!latest) return;
  const retained = retainedClosedDescriptor(latest);
  if (retained) {
    dispatch({
      type: 'SESSION_UPSERT',
      session: retained,
    });
    if (closing.readHistory && state.activeID === session.id && backendAvailable(state)) {
      await loadTranscript(session.id, true);
    }
    return;
  }
  dispatch({ type: 'SESSION_REMOVE', id: session.id }, 'bottom');
}

function updateDraft(value) {
  const current = activeSession(state);
  if (!current) return;
  attachAttempts.delete(current.id);
  queueAttempts.delete(current.id);
  turnDraftAttempts.delete(current.id);
  state = reducer(state, {
    type: 'SESSION_DRAFT',
    id: current.id,
    draft: value,
  });
  if (persistenceEnabled) persist();
  promptSuggestion.dismiss();
}

// The renderer may receive turn.finished before or after the HTTP reply.
// Only the submitting tab has the local, unedited text for this client turn.
function settleTurnDraft(event) {
  if (event.type !== 'turn.finished') return;
  const id = event.session_id;
  const attempt = turnDraftAttempts.get(id);
  if (!attempt || attempt.clientTurnID !== event.turn_id) return;
  const rejected = event.data?.prompt_rejected === true;
  settleDraftAttempt(id, attempt, rejected);
}

function settleSnapshotDraft(snapshot) {
  const id = snapshot.session.id;
  const attempt = turnDraftAttempts.get(id);
  // Only the submitting renderer holds the original text. An absent receipt
  // (older server, eviction, or execution failure) cannot prove non-dispatch.
  if (attempt && Array.isArray(snapshot.rejected_prompt_turn_ids) &&
      snapshot.rejected_prompt_turn_ids.includes(attempt.clientTurnID)) {
    settleDraftAttempt(id, attempt, true);
  }
}

function settleDraftAttempt(id, attempt, rejected) {
  attempt.finished = true;
  if (rejected || attempt.accepted) turnDraftAttempts.delete(id);
  if (rejected && attempt.accepted && state.sessions[id]?.draft === '') {
    dispatch({ type: 'SESSION_DRAFT', id, draft: attempt.draft });
  }
}

async function send(event) {
  event.preventDefault();
  if (agentConversationView.isOpen()) return;
  commandCompletion.dismiss();
  promptSuggestion.dismiss();
  const current = activeSession(state);
  const prompt = $('prompt').value.trim();
  if (!current || !prompt ||
    !(canSubmitTurn(current) || canQueuePrompt(current))) return;
  nativeSpeech?.cancelRecording();
  if (current.live) {
    if (canQueuePrompt(current)) {
      let attempt = queueAttempts.get(current.id);
      if (!attempt || attempt.prompt !== prompt) {
        attempt = { prompt, clientQueueID: crypto.randomUUID() };
        queueAttempts.set(current.id, attempt);
      }
      try {
        const response = await api('queuePrompt', {
          sessionID: current.id,
          prompt: attempt.prompt,
          clientQueueID: attempt.clientQueueID,
        });
        if (response?.session_id !== current.id ||
          response.accepted_id !== attempt.clientQueueID ||
          typeof response.pending !== 'boolean' ||
          !Number.isSafeInteger(response.revision) || response.revision < 0 ||
          !Array.isArray(response.items)) {
          throw new Error('Queue admission returned an invalid response.');
        }
        dispatch({
          type: 'SESSION_QUEUE_SYNC', id: current.id,
          revision: response.revision, items: response.items,
        });
        if (sameQueueAttempt(queueAttempts.get(current.id), attempt)) {
          if (state.sessions[current.id]?.draft.trim() === attempt.prompt) {
            dispatch({ type: 'SESSION_DRAFT', id: current.id, draft: '' });
          }
          queueAttempts.delete(current.id);
        }
      } catch (error) {
        throw sessionScopedError(error, current.id);
      }
      return;
    }
    const pending = turnDraftAttempts.get(current.id);
    if (pending && !pending.accepted) return;
    const attempt = { prompt, clientTurnID: crypto.randomUUID(), draft: current.draft };
    turnDraftAttempts.set(current.id, attempt);
    try {
      await api('startTurn', {
        sessionID: current.id,
        prompt: attempt.prompt,
        clientTurnID: attempt.clientTurnID,
      });
      if (canClearSubmittedDraft(turnDraftAttempts.get(current.id), attempt, state.sessions[current.id]?.draft)) {
        attempt.accepted = true;
        dispatch({ type: 'SESSION_DRAFT', id: current.id, draft: '' });
      }
    } catch (error) {
      throw sessionScopedError(error, current.id);
    } finally {
      if ((!attempt.accepted || attempt.finished) && turnDraftAttempts.get(current.id) === attempt) {
        turnDraftAttempts.delete(current.id);
      }
    }
    return;
  }

  let attempt = attachAttempts.get(current.id);
  if (!attempt || attempt.prompt !== prompt) {
    attempt = { prompt, clientTurnID: crypto.randomUUID() };
    attachAttempts.set(current.id, attempt);
  }
  dispatch({ type: 'ATTACH_STARTED', id: current.id });
  try {
    const response = await api('attachTurn', {
      sessionID: current.id,
      prompt: attempt.prompt,
      clientTurnID: attempt.clientTurnID,
    });
    if (response?.status === 'turn_accepted') {
      const pending = state.sessions[current.id];
      const clearDraft = canClearSubmittedDraft(attachAttempts.get(current.id), attempt, pending?.draft);
      dispatch({
        type: 'ATTACH_ACCEPTED',
        id: current.id,
        clientTurnID: attempt.clientTurnID,
        clearDraft,
        response,
      });
      // The first snapshot can already contain a pre-dispatch rejection.
      // Only transfer the original text after the reducer accepts this attach.
      if (clearDraft && pending.activation === 'attaching' && state.sessions[current.id]?.live) {
        turnDraftAttempts.set(current.id, {
          clientTurnID: response.turn_id, draft: pending.draft, accepted: true,
        });
      }
    } else if (response?.status === 'interaction_required') {
      dispatch({
        type: 'ATTACH_INTERACTION_REQUIRED',
        id: current.id,
        clientTurnID: attempt.clientTurnID,
        response,
      });
    } else {
      throw new Error('Attach turn returned an invalid response.');
    }
    const attached = state.sessions[current.id];
    if (!attached?.live || attached.activation === 'attaching') {
      throw new Error('Attach turn returned a mismatched response.');
    }
    attachAttempts.delete(current.id);
    if (response.status === 'interaction_required') {
      // The reducer has already prepared the session without stale controls.
      await hydratePreparedSession(response.session, { requireSnapshot: true });
    } else {
      await synchronizeSession(response.session, attached.draft, true);
    }
  } catch (error) {
    dispatch({ type: 'ATTACH_FAILED', id: current.id, error: error.message });
    throw sessionScopedError(error, current.id);
  }
}

async function cancelQueuedPrompt(sessionID, queueID) {
  const response = await api('cancelQueuedPrompt', { sessionID, queueID });
  if (!Number.isSafeInteger(response?.revision) || response.revision < 0 ||
    !Array.isArray(response?.items)) {
    throw new Error('Queue cancellation returned an invalid response.');
  }
  dispatch({
    type: 'SESSION_QUEUE_SYNC', id: sessionID,
    revision: response.revision, items: response.items,
  });
}

async function refreshImportedDurableSession(sessionID) {
  const catalogRefresh = catalog.reset(catalog.snapshot().search);
  const page = await api('listDurableSessions', {
    search: sessionID,
    limit: 100,
  });
  const rows = Array.isArray(page?.sessions)
    ? page.sessions.filter((row) => row?.id === sessionID)
    : [];
  if (rows.length !== 1 || rows[0].import_required || !rows[0].resumable) {
    throw new Error('Imported session did not pass canonical catalog admission.');
  }
  dispatch({ type: 'DURABLE_IMPORT_COMPLETED', id: sessionID });
  dispatch({ type: 'DURABLE_SESSION_PAGE', sessions: rows });
  await catalogRefresh;
}

async function importDurableSession() {
  const current = activeSession(state);
  if (!canImportDurableSession(current)) return;
  const sessionID = current.id;
  const confirmed = await requestConfirmation(
    'Import legacy session?',
    'Continue only after every older agent process that could write this session has stopped. Import copies the history into canonical YHC storage and leaves the legacy bytes unchanged.',
    'Import and continue',
  );
  if (!confirmed) return;

  dispatch({ type: 'DURABLE_IMPORT_STARTED', id: sessionID });
  try {
    try {
      await api('importDurableSession', {
        sessionID,
        confirmLegacyStopped: true,
      });
    } catch (error) {
      if (error.code !== 'legacy_import_not_required') throw error;
    }
    await refreshImportedDurableSession(sessionID);
    if (state.activeID === sessionID) await loadTranscript(sessionID, true);
  } catch (error) {
    const session = state.sessions[sessionID];
    if (session?.activation === 'importing') {
      dispatch({
        type: 'DURABLE_IMPORT_FAILED',
        id: sessionID,
        error: error.message,
      });
    } else {
      dispatch({
        type: 'SESSION_NOTICE',
        id: sessionID,
        status: 'archived',
        notice: `${error.message} Reload Desktop to refresh imported history.`,
      });
    }
    throw sessionScopedError(error, sessionID);
  }
}

async function cancel() {
  const current = activeSession(state);
  if (!current?.active_turn_id) return;
  await api('cancelTurn', {
    sessionID: current.id,
    turnID: current.active_turn_id,
    mode: 'immediate',
    reason: 'User cancelled from client',
  });
}

async function reloadInteractionSnapshot(sessionID) {
  const stream = streams.get(sessionID);
  const snapshot = await api('snapshot', { sessionID });
  // Manual reload may precede the first subscription. Never transfer a
  // response across a close or a different binding for this session ID.
  if (!state.sessions[sessionID]?.live || streams.get(sessionID) !== stream) return;
  dispatch({ type: 'SESSION_SNAPSHOT', id: sessionID, snapshot });
  if (!stream) startStream(sessionID);
}

async function loadInteractionPlan(sessionID, requestID) {
  dispatch({ type: 'INTERACTION_PLAN_LOADING', id: sessionID, requestID });
  try {
    const review = await api('getInteractionPlan', { sessionID, requestID });
    const session = state.sessions[sessionID];
    if (!session?.interactions.some((item) => item.request_id === requestID)) return;
    dispatch({
      type: 'INTERACTION_PLAN_SUCCESS',
      id: sessionID,
      requestID,
      review,
    });
  } catch (error) {
    const session = state.sessions[sessionID];
    if (!session?.interactions.some((item) => item.request_id === requestID)) return;
    dispatch({
      type: 'INTERACTION_PLAN_FAILED',
      id: sessionID,
      requestID,
      error: error.message,
    });
    throw error;
  }
}

async function submitInteraction(
  sessionID,
  interaction,
  result,
  focusComposer = false,
) {
  const requestID = interaction.requestID;
  dispatch({ type: 'INTERACTION_SUBMITTING', id: sessionID, requestID });
  try {
    const response = await api('resolveInteraction', {
      sessionID,
      requestID,
      result,
    });
    if (!response?.accepted) throw new Error('Interaction was not accepted.');
    if (focusComposer) requestAnimationFrame(() => $('prompt').focus());
  } catch (error) {
    const session = state.sessions[sessionID];
    if (!session?.interactions.some((item) => item.request_id === requestID)) return;
    dispatch({
      type: 'INTERACTION_SUBMIT_FAILED',
      id: sessionID,
      requestID,
      error: error.message,
    });
    throw error;
  }
}

function readPersisted() {
  try {
    const saved = JSON.parse(
      localStorage.getItem(DESCRIPTOR_KEY) || '{"sessions":[]}',
    );
    const drafts = JSON.parse(localStorage.getItem(DRAFT_KEY) || '{}');
    return {
      activeID: typeof saved.activeID === 'string' ? saved.activeID : null,
      sessions: Array.isArray(saved.sessions)
        ? saved.sessions
          .filter((item) => item?.id && item?.workspace_label)
          .map((item) => ({
            ...item,
            draft: typeof drafts[item.id] === 'string' ? drafts[item.id] : '',
          }))
        : [],
    };
  } catch {
    return { activeID: null, sessions: [] };
  }
}

async function loadTranscript(
  sessionID,
  replace = false,
  eventCursorFence = null,
) {
  if (!backendAvailable(state)) return;
  const current = state.sessions[sessionID];
  if (!current) return;
  if (!current.live) {
    if (durableHistoryLoader.pending(sessionID)) return;
    transcriptLoads.add(sessionID);
    dispatch({
      type: 'SESSION_NOTICE',
      id: sessionID,
      status: 'restoring',
      notice: 'Loading saved history…',
    });
    try {
      const result = await durableHistoryLoader.load({
        sessionID,
        cursor: replace ? '' : current.transcriptNextCursor,
        limit: TRANSCRIPT_LIMIT,
      });
      if (!state.sessions[result.sessionID] || state.sessions[result.sessionID].live) return;
      dispatch(
        {
          type: 'SESSION_TRANSCRIPT_PAGE',
          id: result.sessionID,
          page: result.page,
          replace,
        },
        result.sessionID === state.activeID
          ? (replace ? 'bottom' : 'prepend')
          : 'preserve',
      );
      const loaded = state.sessions[result.sessionID];
      if (loaded && !loaded.live) {
        dispatch({
          type: 'SESSION_NOTICE',
          id: result.sessionID,
          status: loaded.resumable ? 'saved' : 'archived',
          notice: savedHistoryNotice(loaded),
        });
      }
    } catch (error) {
      const loaded = state.sessions[sessionID];
      if (loaded && !loaded.live) {
        dispatch({
          type: 'SESSION_NOTICE',
          id: sessionID,
          status: loaded.resumable ? 'saved' : 'archived',
          notice: `Saved history could not be loaded: ${error.message}`,
        });
      }
      return;
    } finally {
      transcriptLoads.delete(sessionID);
      if (state.activeID === sessionID) rerenderPreservingTimeline();
    }
    return;
  }
  if (transcriptLoads.has(sessionID)) return;
  const stream = streams.get(sessionID);
  transcriptLoads.add(sessionID);
  render();
  try {
    const page = await api('transcriptPage', {
      sessionID,
      cursor: replace ? '' : current?.transcriptNextCursor,
      limit: TRANSCRIPT_LIMIT,
    });
    if (!isCurrentStream(sessionID, stream)) return false;
    if (
      replace &&
      eventCursorFence !== null &&
      !replayTranscriptFenceMatches(
        eventCursorFence,
        state.sessions[sessionID]?.cursor,
      )
    ) {
      dispatch({
        type: 'SESSION_NOTICE',
        id: sessionID,
        notice: 'Live events advanced while saved history was refreshing. ' +
          'The stale history response was ignored; reload to retry history.',
      });
      return false;
    }
    dispatch(
      {
        type: 'SESSION_TRANSCRIPT_PAGE',
        id: sessionID,
        page,
        replace,
        eventCursorFence,
      },
      sessionID === state.activeID
        ? (replace ? 'bottom' : 'prepend')
        : 'preserve',
    );
    return true;
  } finally {
    transcriptLoads.delete(sessionID);
    if (state.activeID === sessionID) rerenderPreservingTimeline();
  }
}

function prepareSessionHydration(summary, draft = '', durable = true) {
  dispatch({
    type: 'SESSION_UPSERT',
    session: {
      ...summary,
      status: 'restoring',
      draft,
      durable,
      resumable: durable,
      live: true,
    },
  });
}

async function hydratePreparedSession(summary, { requireSnapshot = false } = {}) {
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
    await reloadInteractionSnapshot(summary.id);
  } catch (error) {
    // Replaying from zero could briefly re-enable an already settled approval.
    // Retry the read through the existing reconnect loop, never the decision.
    stream.needsSnapshot = requireSnapshot;
    failure = error;
  }
  if (!isCurrentStream(summary.id, stream)) return;
  if (failure) {
    const current = state.sessions[summary.id];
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

async function synchronizeSession(summary, draft = '', durable = true) {
  prepareSessionHydration(summary, draft, durable);
  await hydratePreparedSession(summary);
}

async function restore() {
  const saved = readPersisted();
  if (saved.activeID === '') dispatch({ type: 'WORKBENCH_HOME' });
  const descriptorsByID = new Map(
    saved.sessions.map((descriptor) => [descriptor.id, descriptor]),
  );
  for (const descriptor of saved.sessions) {
    dispatch({
      type: 'SESSION_UPSERT',
      session: unverifiedPersistedDescriptor(descriptor),
    });
  }
  if (saved.activeID && state.sessions[saved.activeID]) {
    dispatch({ type: 'SESSION_SELECT', id: saved.activeID }, 'bottom');
  }
  let liveByID = new Map();
  try {
    const response = await api('listSessions');
    const liveSessions = Array.isArray(response?.sessions)
      ? response.sessions
      : [];
    liveByID = new Map(liveSessions.map((session) => [session.id, session]));
    for (const session of liveSessions) {
      if (!descriptorsByID.has(session.id)) {
        descriptorsByID.set(session.id, { ...session, draft: '' });
      }
    }
  } catch (error) {
    $('turn-state').textContent =
      `Could not inspect live sessions: ${error.message}`;
  }
  for (const session of liveByID.values()) {
    const existing = descriptorsByID.get(session.id) || {};
    const descriptor = liveDescriptor(existing, session);
    descriptorsByID.set(session.id, descriptor);
    dispatch({
      type: 'SESSION_UPSERT',
      session: { ...descriptor, active_turn_id: '', status: 'restoring' },
    });
  }
  const restored = [...descriptorsByID.values()];
  if (backendAvailable(state)) {
    await Promise.all(restored
      .filter((descriptor) => liveByID.has(descriptor.id))
      .map((descriptor) => hydratePreparedSession(
        liveByID.get(descriptor.id), { requireSnapshot: true },
      )));
  }
  const catalogReady = backendAvailable(state)
    ? await catalog.reset('')
    : false;
  const current = activeSession(state);
  if (catalogReady && current?.durable && !current.live) {
    await loadTranscript(current.id, true);
  }
}

function completeConfirmation(value) {
  const resolve = confirmationResolve;
  confirmationResolve = null;
  if ($('confirm-dialog').open) $('confirm-dialog').close();
  resolve?.(value);
}

function requestConfirmation(title, copy, actionLabel = 'Continue') {
  if (confirmationResolve) {
    return Promise.reject(new Error('A confirmation is already open.'));
  }
  $('confirm-title').textContent = title;
  $('confirm-copy').textContent = copy;
  $('confirm-accept').textContent = actionLabel;
  return new Promise((resolve) => {
    confirmationResolve = resolve;
    $('confirm-dialog').showModal();
    $('confirm-accept').focus();
  });
}

function registerStream(sessionID) {
  stopStream(sessionID);
  const stream = {
    opening: false,
    retries: 0,
    stopped: false,
    timer: null,
  };
  streams.set(sessionID, stream);
  return stream;
}

function isCurrentStream(sessionID, stream) {
  return Boolean(stream && !stream.stopped && streams.get(sessionID) === stream &&
    backendAvailable(state) && state.sessions[sessionID]?.live);
}

function startStream(sessionID) {
  if (!backendAvailable(state) || streams.has(sessionID)) return;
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
      await reloadInteractionSnapshot(sessionID);
      if (!isCurrentStream(sessionID, stream)) return;
      stream.needsSnapshot = false;
      // Hydration deferred settings until a snapshot could leave restoring.
      // Block dispatch while loading without delaying the event subscription.
      void loadExecutionSettings(sessionID);
    }
    const after = state.sessions[sessionID].cursor;
    const result = await transport.startEvents(sessionID, after);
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

function stopStream(sessionID) {
  const stream = streams.get(sessionID);
  if (!stream) return;
  stream.stopped = true;
  clearTimeout(stream.timer);
  streams.delete(sessionID);
  void transport.stopEvents(sessionID).catch(() => {});
}

async function recoverReplayGap(sessionID, stream, gap) {
  if (isReopenedLog(state.sessions[sessionID].cursor, gap)) stream.reopenGap = gap;
  dispatch({ type: 'SESSION_REPLAY_GAP', id: sessionID, gap });
  try {
    await synchronizeReplayGap({
      isCurrent: () => isCurrentStream(sessionID, stream),
      loadTranscript: (snapshot) => loadTranscript(
        sessionID,
        true,
        Number(snapshot.event_cursor || 0),
      ),
      loadSnapshot: () => api('snapshot', { sessionID }),
      applySnapshot: (snapshot) => {
        const before = state.sessions[sessionID];
        dispatch({ type: 'SESSION_SNAPSHOT', id: sessionID, snapshot, gap });
        if (stream.reopenGap) {
          if (state.sessions[sessionID] === before) throw new Error('reopened session snapshot rejected');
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

function handleEventStream(payload) {
  const stream = streams.get(payload.sessionID);
  if (!isCurrentStream(payload.sessionID, stream)) return;
  if (payload.kind === 'event') {
    stream.retries = 0;
    dispatch({ type: 'EVENT', event: payload.event });
    settleTurnDraft(payload.event);
    if (payload.event.type === 'session.closed') stopStream(payload.sessionID);
    if (['terminal', 'turn.finished'].includes(payload.event.type)) {
      void loadExecutionSettings(payload.sessionID);
    }
    if (payload.sessionID === state.activeID &&
      ['goal.updated', 'terminal', 'turn.finished'].includes(payload.event.type)) {
      void goalView.refresh();
    }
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

function showError(error) {
  const scopedID = typeof error?.yhcSessionID === 'string'
    ? error.yhcSessionID
    : '';
  if (scopedID && !state.sessions[scopedID]) return;
  if (!scopedID || scopedID === state.activeID) {
    publishWorkbenchNotice(error.message);
  }
  const current = scopedID
    ? state.sessions[scopedID]
    : activeSession(state);
  if (current) {
    dispatch({
      type: 'SESSION_NOTICE',
      id: current.id,
      notice: error.message,
    });
  } else {
    $('turn-state').textContent = error.message;
  }
}

function publishWorkbenchNotice(message) {
  // A new publication owns a new receipt, even for the same Error or text.
  workbenchNoticeReceipt = {};
  $('workbench-notice-copy').textContent = message;
  $('workbench-notice').hidden = false;
  return workbenchNoticeReceipt;
}

function showSessionCreationError(error) {
  if (typeof error?.yhcSessionID === 'string' && error.yhcSessionID) {
    showError(error);
    return;
  }
  sessionCreationNoticeReceipt = publishWorkbenchNotice(error.message);
}

function dismissWorkbenchNotice() {
  workbenchNoticeReceipt = null;
  sessionCreationNoticeReceipt = null;
  $('workbench-notice').hidden = true;
  $('workbench-notice-copy').textContent = '';
}

function clearSessionCreationNotice() {
  if (backendAvailable(state) && sessionCreationNoticeReceipt &&
    workbenchNoticeReceipt === sessionCreationNoticeReceipt) {
    dismissWorkbenchNotice();
  }
  sessionCreationNoticeReceipt = null;
}

function sessionScopedError(error, sessionID) {
  const scoped = error instanceof Error
    ? error
    : new Error(String(error || 'Session request failed.'));
  scoped.yhcSessionID = sessionID;
  return scoped;
}

function handleBackendExit() {
  workbenchPanelRefresh?.stop();
  workbenchPanels.setUnavailable(false);
  nativeSpeech?.stop();
  for (const id of [...streams.keys()]) stopStream(id);
  completeConfirmation(false);
  dispatch({ type: 'BACKEND_UNAVAILABLE' });
}

async function mountNativeSpeech() {
  const bridge = window.yhcDesktop;
  try {
    const capabilities = await bridge.speech('capabilities');
    if (typeof capabilities?.diagnostic === 'string' && capabilities.diagnostic) {
      const status = $('native-speech-config-status');
      status.textContent = 'Desktop speech unavailable. ' + capabilities.diagnostic + '.';
      status.hidden = false;
    }
    if (!capabilities?.record_draft && !capabilities?.read_aloud) return;
    const { createNativeSpeech } = await import('./native_speech.mjs');
    nativeSpeechCapabilities = capabilities;
    nativeSpeech = createNativeSpeech({
      bridge,
      controls: {
        recordGroup: $('record-draft-controls'),
        record: $('record-draft'),
        cancelRecord: $('cancel-record-draft'),
        recordStatus: $('record-draft-status'),
        playbackGroup: $('read-aloud-controls'),
        stop: $('stop-read-aloud'),
        playbackStatus: $('read-aloud-status'),
      },
      appendDraft(id, text) {
        const current = activeSession(state);
        if (current?.id !== id || !canEditDraft(current)) return;
        const existing = current.draft || '';
        const separator = existing && !existing.endsWith('\n') ? '\n' : '';
        updateDraft(existing + separator + text);
        render();
        $('prompt').focus();
      },
    });
    window.addEventListener('pagehide', nativeSpeech.stop);
    document.addEventListener('visibilitychange', () => {
      if (document.hidden) nativeSpeech.cancelRecording();
    });
    render();
  } catch {
    // Speech is optional. Failure to initialize never blocks the workbench.
  }
}

async function bootstrapApp() {
  transport = createTransport();
  transport.onBackendExit(handleBackendExit);
  const info = await transport.getInfo();
  if (!info || info.protocolVersion !== 2) {
    throw new Error('Backend protocol mismatch');
  }
  surface = info.surface;
  document.documentElement.classList.toggle('native-mac', surface === 'desktop' && navigator.platform.startsWith('Mac'));
  if (surface === 'desktop' && typeof window.yhcDesktop?.browserControl === 'function') {
    const { createBrowserTakeoverView } = await import('./browser_takeover.mjs');
    const view = createBrowserTakeoverView({ bridge: window.yhcDesktop, document, window });
    window.addEventListener('pagehide', view.destroy, { once: true });
  }
  if (surface === 'desktop' && (typeof window.yhcDesktop?.browserUse === 'function' || typeof window.yhcDesktop?.chatBrowser === 'function')) {
    const { createChatBrowserView } = await import('./chat_browser.mjs');
    chatBrowserView = createChatBrowserView({
      bridge: window.yhcDesktop,
      document,
      window,
      sessionID: () => activeSession(state)?.live ? state.activeID : '',
      isCurrent: () => Boolean(activeSession(state)?.live) && !agentConversationView.isOpen(),
    });
    window.addEventListener('pagehide', () => chatBrowserView?.destroy(), { once: true });
  }
  if (surface === 'desktop' && window.yhcDesktop?.computerSupported === true && typeof window.yhcDesktop?.chatComputer === 'function') {
    const { createChatComputerView } = await import('./chat_computer.mjs');
    chatComputerView = createChatComputerView({
      bridge: window.yhcDesktop,
      document,
      window,
      sessionID: () => activeSession(state)?.live ? state.activeID : '',
      isCurrent: () => Boolean(activeSession(state)?.live) && !agentConversationView.isOpen(),
    });
    window.addEventListener('pagehide', () => chatComputerView?.destroy(), { once: true });
  }
  if (surface === 'desktop' && typeof window.yhcDesktop?.speech === 'function') {
    void mountNativeSpeech();
  }
  $('settings-shortcut').textContent = primaryModifier + ',';
  try {
    sharedSettings = await api('getSettings', { scope: 'user' });
    applyWorkbenchAppearance(sharedSettings);
  } catch { /* Settings can be retried from their panel. */ }
  const buildIdentity = buildIdentityViewModel(info);
  const buildIdentityNode = $('build-identity');
  buildIdentityNode.hidden = !buildIdentity.visible;
  buildIdentityNode.textContent = buildIdentity.text;
  try {
    providerSetup = providerSetupProjection(
      surface,
      await transport.getProviderStatus(),
    );
  } catch {
    providerSetup = providerSetupProjection(surface, {
      configured: false,
      errorCode: 'status_unavailable',
    });
  }
  const openWeb = $('open-web');
  openWeb.hidden = info.surface !== 'desktop' || !info.webAvailable;
  openWeb.onclick = () => {
    if (backendAvailable(state)) transport.openWeb().catch(showError);
  };
  transport.onEventStream(handleEventStream);
  catalog = createDurableCatalog({
    fetchPage: (input) => api('listDurableSessions', input),
    applyPage: (sessions, replace) => dispatch({
      type: 'DURABLE_SESSION_PAGE', sessions, replace,
    }),
    reportState: () => render(),
  });
  await restore();
  persistenceEnabled = true;
  persist();
  render();
  bootstrapWorkbenchPanels();
  document.documentElement.dataset.yhcBootstrap = 'ready';
}

function beginSessionCreation() {
  if (surface === 'web' || providerSetupBusy || !backendAvailable(state)) return;
  const creation = sessionCreation.begin();
  if (openSheetKind === 'navigation') closeSheet();
  creation.catch(showSessionCreationError);
}

$('new-session').onclick = () => beginSessionCreation();
$('provider-settings').onclick = () => openProviderDialog();
$('workbench-home').onclick = () => {
  if (openSheetKind === 'navigation') closeSheet();
  dispatch({ type: 'WORKBENCH_HOME' }, 'bottom');
};
$('settings-open').onclick = (event) => void settingsView.open(event.currentTarget);
$('workbench-notice-dismiss').onclick = () => dismissWorkbenchNotice();
$('toggle-session-history').onclick = () => {
  historyExpanded = !historyExpanded;
  renderSessionList();
};
$('session-filter').oninput = () => {
  renderSessionList();
  clearTimeout(catalogSearchTimer);
  catalogSearchTimer = setTimeout(() => {
    if (backendAvailable(state)) {
      void catalog?.reset($('session-filter').value);
    }
  }, 200);
};
$('load-more-sessions').onclick = () => {
  if (backendAvailable(state)) void catalog?.loadMore();
};
$('navigation-toggle').onclick = (event) => {
  if (window.innerWidth < 760) openSheet('navigation', event.currentTarget);
  else { navCollapsed = !navCollapsed; renderSheets(); }
};
$('inspector-toggle').onclick = (event) => {
  openSheet('inspector', event.currentTarget);
};
$('navigation-close').onclick = () => closeSheet();
$('inspector-close').onclick = () => closeSheet();
$('sheet-backdrop').onclick = () => closeSheet();
// Keep connections and drafts mounted while the user hides conversation tools.
const toolsToggle = $('tools-toggle');
const capabilities = $('capability-bar');

// Resizing can wrap the Goal actions without firing a new focus event.
// Scroll only this panel, leaving the transcript and draft selection alone.
if (typeof ResizeObserver !== 'undefined') {
  const goalPanel = $('goal-panel');
  const resize = new ResizeObserver(() => {
    const action = document.activeElement;
    if (!goalPanel.contains(action) || !action.matches('[data-goal-operation]')) return;
    const bar = capabilities.getBoundingClientRect();
    const rect = action.getBoundingClientRect();
    if (!rect.height || !bar.height) return;
    const inset = 6;
    if (rect.bottom > bar.bottom) capabilities.scrollTop += rect.bottom - bar.bottom + inset;
    else if (rect.top < bar.top) capabilities.scrollTop -= bar.top - rect.top + inset;
  });
  resize.observe(capabilities);
  resize.observe(goalPanel);
}

function makeRoomForInteraction() {
  // Fold the open tool once on arrival. Leave drafts, focus outside the tool,
  // and the user's choice to reopen it during a decision alone.
  if (window.innerHeight > 700) return;
  const target = capabilities.querySelector('details[open]:has(> .chat-browser, > #goal-panel)');
  if (!target) return;
  if (target.contains(document.activeElement)) target.querySelector('summary').focus({preventScroll: true});
  target.open = false;
}
function showTools(expanded) {
  capabilities.hidden = !expanded;
  toolsToggle.setAttribute('aria-expanded', String(expanded));
  if (expanded) {
    capabilities.querySelector('summary').focus();
  } else {
    for (const panel of capabilities.querySelectorAll('details.capability')) panel.open = false;
    if (!toolsToggle.hidden) toolsToggle.focus();
  }
}
toolsToggle.onclick = () => showTools(toolsToggle.getAttribute('aria-expanded') !== 'true');
$('settings-tools').onclick = async () => {
  await settingsView.close();
  if (!settingsView.isOpen() && !$('conversation').classList.contains('agent-reading')) showTools(true);
};
capabilities.onkeydown = event => {
  if (event.key === 'Escape' && !event.isComposing && !event.defaultPrevented) {
    event.preventDefault();
    event.stopPropagation();
    showTools(false);
  }
};
$('composer').onsubmit = (event) => send(event).catch(showError);
$('cancel').onclick = () => cancel().catch(showError);
$('load-earlier').onclick = () => {
  const current = activeSession(state);
  if (current?.transcriptHasMore) {
    loadTranscript(current.id).catch(showError);
  }
};
$('refresh-tasks').onclick = () => void loadTasks();
$('task-search').oninput = () => { agentDetailView.close(); renderTasks(activeSession(state)); };
$('task-kind').onchange = () => { agentDetailView.close(); renderTasks(activeSession(state)); };
$('refresh-review').onclick = () => void loadReview();
$('ignore-whitespace').onchange = () => void loadReview();
$('prompt').oninput = () => updateDraft($('prompt').value);
$('suggest-prompt').onclick = () => void promptSuggestion.request();
$('dismiss-suggestion').onclick = () => { promptSuggestion.dismiss(); $('prompt').focus(); };
$('accept-suggestion').onclick = () => {
  const text = promptSuggestion.accept();
  if (!text) return;
  const input = $('prompt');
  insertCompletionEdit(input, text, 0, 0);
  updateDraft(input.value);
};
$('prompt').onkeydown = (event) => {
  if (commandCompletion.keydown(event)) {
    event.preventDefault();
    event.stopPropagation();
    return;
  }
  if (!event.isComposing && event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
    event.preventDefault();
    $('composer').requestSubmit();
  }
};
$('model-select').onchange = () => {
  const current = activeSession(state);
  if (current) {
    void loadExecutionSettings(current.id, {
      field: 'model', value: $('model-select').value,
    });
  }
};
$('execution-retry').onclick = () => {
  const current = activeSession(state);
  if (current?.live && current.execution.status === 'unverified') {
    void loadExecutionSettings(current.id);
  }
};
$('model-rebind').onclick = () => {
  const current = activeSession(state);
  const selector = modelRebindSelector(current);
  if (!current || !selector) return;
  void loadExecutionSettings(current.id, {
    field: 'model', value: selector,
  });
};
$('legacy-import').onclick = () => importDurableSession().catch(showError);
$('reasoning-select').onchange = () => {
  const current = activeSession(state);
  if (current) {
    void loadExecutionSettings(current.id, {
      field: 'reasoning_effort', value: $('reasoning-select').value,
    });
  }
};
$('permission-mode-select').onchange = () => {
  const current = activeSession(state);
  if (current) {
    void loadExecutionSettings(current.id, {
      field: 'permission_mode', value: $('permission-mode-select').value,
    });
  }
};
$('provider-form').onsubmit = (event) => void configureProvider(event);
$('provider-cancel').onclick = () => closeProviderDialog();
$('provider-dialog').oncancel = (event) => {
  event.preventDefault();
  closeProviderDialog();
};
$('confirm-form').onsubmit = (event) => {
  event.preventDefault();
  completeConfirmation(true);
};
$('confirm-cancel').onclick = () => completeConfirmation(false);
$('confirm-dialog').oncancel = (event) => {
  event.preventDefault();
  completeConfirmation(false);
};
function showCommands() {
  const dialog = $('commands-dialog');
  const search = $('command-filter');
  const render = () => {
    const actions = [
      {title: 'New session', button: $('new-session')},
      {title: 'Settings', button: $('settings-open')},
      {title: 'Toggle inspector', button: $('inspector-toggle')},
      ...Object.values(state.sessions).map(session => ({
        title: [session.title || 'Untitled', session.workspace_label].filter(Boolean).join(' · '),
        run: () => selectSession(session.id).catch(showError),
      })),
    ];
    const query = search.value.trim().toLocaleLowerCase();
    const options = actions.filter(action => !action.button?.disabled && action.title.toLocaleLowerCase().includes(query)).slice(0, 30);
    $('command-options').replaceChildren(...options.map(action => {
      const button = element('button', 'command-option', action.title);
      button.type = 'button';
      button.onclick = () => { dialog.close(); if (action.run) action.run(); else action.button.click(); };
      return button;
    }));
    if (!options.length) $('command-options').append(element('p', '', 'No matching commands or sessions.'));
  };
  search.value = '';
  search.oninput = render;
  search.onkeydown = event => {
    const first = $('command-options').querySelector('button');
    if (event.key === 'ArrowDown' && first) { event.preventDefault(); first.focus(); }
    if (event.key === 'Enter' && !event.isComposing && first) { event.preventDefault(); first.click(); }
  };
  render();
  dialog.showModal();
  search.focus();
}
$('command-search').onclick = showCommands;
$('commands-close').onclick = () => $('commands-dialog').close();
const separator = $('inspector-resize');
function resizeInspector(width) {
  const value = Math.round(Math.min(640, Math.max(300, width)));
  document.querySelector('.workbench').style.setProperty('--inspector-width', value + 'px');
  separator.setAttribute('aria-valuenow', String(value));
}
separator.onpointerdown = event => {
  if (event.button === 0) { event.preventDefault(); separator.setPointerCapture(event.pointerId); }
};
separator.onpointermove = event => {
  if (separator.hasPointerCapture(event.pointerId)) resizeInspector(window.innerWidth - event.clientX);
};
separator.onkeydown = event => {
  const width = $('inspector').getBoundingClientRect().width;
  const steps = {ArrowLeft: width + 24, ArrowRight: width - 24, Home: 300, End: 640};
  if (Object.hasOwn(steps, event.key)) { event.preventDefault(); resizeInspector(steps[event.key]); }
};
document.addEventListener('keydown', (event) => {
  const dialogOpen = !!document.querySelector('dialog[open]');
  if (!dialogOpen && !event.isComposing && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault(); showCommands(); return;
  }
  if (!dialogOpen && (event.metaKey || event.ctrlKey) && event.key === ',') {
    event.preventDefault();
    const trigger = sheetTrigger || document.activeElement;
    closeSheet(false);
    void settingsView.open(trigger);
  }
  if (!dialogOpen && event.key === 'Escape' && agentDetailView.isOpen()) {
    event.preventDefault(); event.stopPropagation(); agentDetailView.close(true); return;
  }
  if (!dialogOpen && event.key === 'Escape' && !openSheetKind && agentConversationView.isOpen()) {
    event.preventDefault(); event.stopPropagation(); agentConversationView.close(true); return;
  }
  if (
    shouldCloseSheetOnEscape(event.key, dialogOpen, openSheetKind) &&
    closeSheet()
  ) {
    event.preventDefault();
    event.stopPropagation();
  }
});
window.addEventListener('resize', handleViewportResize);
window.addEventListener('pagehide', (event) => {
  if (event.persisted) {
    workbenchPanelRefresh?.suspend();
    return;
  }
  workbenchPanelRefresh?.stop();
  workbenchPanels.dispose();
});

render();
bootstrapApp().catch((error) => {
  document.documentElement.dataset.yhcBootstrap = 'error';
  $('turn-state').textContent = error.message;
  $('status').textContent = 'Error';
});
