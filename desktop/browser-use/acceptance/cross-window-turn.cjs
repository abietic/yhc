'use strict';

const assert = require('node:assert/strict');
const { randomUUID } = require('node:crypto');

const browserPrefix = 'mcp__yhc-chat-browser__';
const computerPrefix = 'mcp__yhc-computer-use__';
const mountedToolName = name => typeof name === 'string' &&
  /^mcp__yhc-(?:chat-browser|computer-use)__[a-z][a-z0-9_]*$/.test(name);
const namespaceOf = name => typeof name !== 'string' ? '' : name.startsWith(browserPrefix) ? 'browser' :
  name.startsWith(computerPrefix) ? 'computer' : '';
const { until } = require('./packaged-cleanup.cjs');

function requestedPermissions(trace) {
  return trace.permissions.filter(event => event.type === 'interaction_requested' && event.requestID && event.tool);
}

function approvalCoverage(trace) {
  const requested = new Map(requestedPermissions(trace).map(event => [event.requestID, event]));
  const answered = trace.permissions.filter(event => event.type === 'interaction_answered' && event.requestID);
  const clicks = trace.clicks || [];
  const uniqueClickIDs = new Set(clicks.map(click => click.requestID));
  const everyClickMatchesRequest = clicks.every(click => {
    const request = requested.get(click.requestID);
    return click.trusted === true && request && request.tool === click.tool && mountedToolName(request.tool);
  });
  const everyAnswerHasTrustedClick = answered.every(answer => clicks.some(click =>
    click.requestID === answer.requestID && click.trusted === true &&
    requested.get(answer.requestID)?.tool === click.tool));
  return {
    allApprovalsTrusted: clicks.length > 0 && clicks.length === uniqueClickIDs.size && answered.length === clicks.length && requested.size === clicks.length &&
      everyClickMatchesRequest && everyAnswerHasTrustedClick,
    answeredCount: answered.length,
  };
}

function parallelEvidence(trace) {
  const batches = (trace.batches || []).filter(batch =>
    batch.some(call => namespaceOf(call.name) === 'browser') &&
    batch.some(call => namespaceOf(call.name) === 'computer'));
  const position = (type, id) => trace.permissions.findIndex(event => event.type === type && event.requestID === id);
  const pairs = [];
  for (const batch of batches) {
    const calls = new Map(batch.map(call => [call.id, call.name]));
    const requests = requestedPermissions(trace).filter(event => calls.get(event.requestID) === event.tool);
    for (const [index, first] of requests.entries()) {
      for (const second of requests.slice(index + 1)) {
        if (namespaceOf(first.tool) === namespaceOf(second.tool)) continue;
        const firstAnswer = position('interaction_answered', first.requestID);
        const secondRequest = position('interaction_requested', second.requestID);
        const secondAnswer = position('interaction_answered', second.requestID);
        const firstResolution = position('interaction_resolved', first.requestID);
        const clicks = [first,second].every(request => trace.clicks.some(click =>
          click.requestID === request.requestID && click.tool === request.tool && click.trusted));
        if (clicks && firstAnswer >= 0 && firstAnswer < secondRequest && secondRequest < secondAnswer && secondAnswer < firstResolution) {
          pairs.push([first.requestID, second.requestID]);
        }
      }
    }
  }
  return {parallelBatch:batches.length > 0, parallelApprovals:pairs.length > 0, parallelPairs:pairs};
}

function rowAssociation(content, number, status) {
  // Only sibling cells inside the same row establish an association.
  let cells;
  for (const line of content.split('\n')) {
    if (/^\s*- row$/.test(line)) cells = [];
    else if (cells) {
      const cell = line.match(/^\s*- (?:gridcell|cell) "([^"]*)"$/);
      if (!cell) { cells = undefined; continue; }
      cells.push(cell[1]);
      if (cells.includes(number) && cells.includes(status)) return true;
    }
  }
  return false;
}

function evaluateTrace(trace, number, field, {pixels = false, orders = false, decoyNumber = ''} = {}) {
  const requested = requestedPermissions(trace);
  const names = new Set([
    ...(trace.toolCalls || []).map(call => call.name),
    ...(trace.results || []).map(result => result.name),
    ...requested.map(event => event.tool),
  ].filter(Boolean));
  const executedNamespaces = new Set((trace.results || []).map(result => namespaceOf(result.name)).filter(Boolean));
  const traceComplete = trace.terminal === 'completed' && requested.length > 0 &&
    (trace.toolCalls || []).length > 0 && (trace.results || []).length > 0;
  const strictToolSelection = traceComplete && names.size > 0 && [...names].every(mountedToolName) &&
    executedNamespaces.has('browser') && executedNamespaces.has('computer');
  const writeIndex = trace.results.findIndex(result => result.name === computerPrefix + 'type_text');
  const browserRead = (trace.results || []).some(result => result.name === browserPrefix + 'observe' &&
    result.containsNumber && result.index < writeIndex);
  const windowRead = (trace.results || []).some(result => result.name === computerPrefix + 'observe' &&
    result.containsNumber && result.index > writeIndex);
  const writes = (trace.results || []).filter(result => result.name === computerPrefix + 'type_text');
  const approvals = approvalCoverage(trace);
  const readBack = windowRead && field.value === number;
  const answerMatches = trace.answerContainsNumber === true;
  let sourceRead = browserRead;
  let pixelEvidence;
  let orderEvidence;
  if (pixels) {
    const screenshot = browserPrefix + 'screenshot';
    const allowed = new Set([browserPrefix + 'observe', screenshot, computerPrefix + 'observe', computerPrefix + 'screenshot', computerPrefix + 'type_text']);
    const writeBatch = trace.batches.findIndex(batch => batch.some(call => call.name === computerPrefix + 'type_text'));
    const beforeWrite = writeIndex < 0 ? trace.results : trace.results.slice(0, writeIndex);
    function hasPageImage(call, results) {
      return call.name === screenshot && results.some(result =>
        result.name === screenshot && result.id === call.id && result.imageAttached);
    }
    const pageImageAttached = trace.toolCalls.some(call => hasPageImage(call, trace.results));
    const pageScreenshotBeforeWrite = writeIndex >= 0 && trace.batches.some((batch, index) =>
      index < writeBatch && batch.some(call => hasPageImage(call, beforeWrite)));
    const noTextReadBeforeWrite = beforeWrite.every(result => !result.containsNumber);
    const onlyPixelTools = [...names].every(name => allowed.has(name));
    const writeCount = trace.toolCalls.filter(call => call.name === computerPrefix + 'type_text').length;
    const readBackField = trace.batches.some((batch, index) => index > writeBatch && batch.some((call, j) =>
      call.name === computerPrefix + 'observe' && trace.toolOutcomes?.[index]?.[j]?.outcome === 'field_value_matched'));
    sourceRead = pageScreenshotBeforeWrite && noTextReadBeforeWrite && onlyPixelTools && writeCount === 1 && readBackField;
    pixelEvidence = {pageImageAttached, pageScreenshotBeforeWrite, noTextReadBeforeWrite, onlyPixelTools, writeRequests:writeCount, readBackField};
  }
  if (orders) {
    const firstRequest = trace.toolCalls.find(call => call.name === browserPrefix + 'observe');
    const firstObserve = firstRequest && trace.results.find(result => result.id === firstRequest.id && result.name === firstRequest.name);
    const writeBatch = trace.batches.findIndex(batch => batch.some(call => call.name === computerPrefix + 'type_text'));
    const observeBatch = trace.batches.findIndex(batch => batch.some(call => call.id === firstObserve?.id && call.name === browserPrefix + 'observe'));
    const beforeWrite = Boolean(firstObserve && firstObserve.index < writeIndex && observeBatch >= 0 && observeBatch < writeBatch);
    const content = typeof firstObserve?.content === 'string' ? firstObserve.content : '';
    const pendingRowObserved = rowAssociation(content, number, '待审核');
    const decoyRowObserved = rowAssociation(content, decoyNumber, '已批准');
    const writeRequests = trace.toolCalls.filter(call => call.name === computerPrefix + 'type_text').length;
    const confirmedField = trace.batches.some((batch, i) => i > writeBatch && batch.some((call, j) =>
      call.name === computerPrefix + 'observe' && trace.toolOutcomes?.[i]?.[j]?.outcome === 'field_value_matched'));
    sourceRead = beforeWrite && pendingRowObserved && decoyRowObserved && writeRequests === 1 && confirmedField;
    orderEvidence = {firstObserveBeforeWrite:beforeWrite, pendingRowObserved, decoyRowObserved, writeRequests, confirmedField};
  }
  const businessComplete = traceComplete && writeIndex >= 0 && writes.length === 1 &&
    sourceRead && readBack && field.changes === 1 && answerMatches;
  return {
    strictToolSelection,
    tools: [...names].sort(),
    toolBatches: trace.batches.map(batch => batch.map(call => call.name)),
    toolOutcomes: trace.toolOutcomes ?? [],
    readbackRecoveryAttempts: trace.readbackRecoveryAttempts ?? 0,
    requestedTools: [...new Set(requested.map(event => event.tool))].sort(),
    executedTools: [...new Set((trace.results || []).map(result => result.name).filter(Boolean))].sort(),
    ...parallelEvidence(trace),
    allApprovalsTrusted: approvals.allApprovalsTrusted,
    answeredPermissions: approvals.answeredCount,
    fieldChanges: field.changes,
    writeComparison: trace.writeComparison,
    firstWriteShape: trace.firstWriteShape,
    browserRead,
    browserObserveHadNumberBeforeWebFetch: trace.browserObserveHadNumberBeforeWebFetch ?? null,
    readBack,
    answerMatches,
    businessComplete,
    ...(pixels && {pixelEvidence}),
    ...(orders && {orderEvidence}),
    passed: strictToolSelection && approvals.allApprovalsTrusted && businessComplete,
  };
}

function acceptanceError(category) {
  const error = new Error(`cross-window acceptance: ${category}`);
  error.category = category;
  return error;
}

function failureCategory(error, signal) {
  if (signal?.aborted) return 'cancelled';
  if (error?.category) return error.category;
  if (/timed out/i.test(String(error?.message || ''))) return 'timeout';
  return 'interrupted';
}

async function visiblePermissionCard(main, handled, evidence) {
  const card = await main.evaluate(() => {
    const panel = document.querySelector('#interaction-panel');
    const button = [...(panel?.querySelectorAll('button') || [])].find(item =>
      item.textContent.trim() === 'Allow once' && item.getClientRects().length > 0 && !item.disabled);
    if (!panel || panel.hidden || !button) return null;
    const requestID = panel.querySelector('.interaction-details dd')?.textContent?.trim() || '';
    const tool = panel.querySelector('#interaction-title')?.textContent?.trim() || '';
    const requested = window.__yhcCrossWindow.permissions.findLast(event =>
      event.type === 'interaction_requested' && event.requestID === requestID);
    return { requestID, tool, requestedTool: requested?.tool || '' };
  });
  if (!card || handled.has(card.requestID)) return null;
  if (!card.requestID || !mountedToolName(card.tool) || card.tool !== card.requestedTool) {
    // Keep the original refusal. Never record the card title or its request ID.
    evidence.permissionIssue = !card.requestID ? 'missing_request_id'
      : !mountedToolName(card.tool) ? 'unmounted_tool' : 'card_event_mismatch';
    throw acceptanceError('unexpected_permission');
  }
  return card;
}

async function approveVisibleCard(main, handled, evidence) {
  const card = await visiblePermissionCard(main, handled, evidence);
  if (!card) return false;
  // Request metadata lives inside a collapsed details element. Match it in
  // the DOM so a re-render cannot retarget the action to a different card.
  const panel = main.locator('#interaction-panel')
    .filter({has:main.getByRole('heading', {name:card.tool, exact:true})})
    .filter({has:main.getByText(card.requestID, {exact:true})});
  const button = panel.getByRole('button', {name:'Allow once', exact:true});
  handled.add(card.requestID);
  try {
    await button.click({ timeout: 2500 });
  } catch {
    handled.delete(card.requestID);
    throw acceptanceError('approval_click_failed');
  }
  return true;
}

async function collectTrace(main, sessionID, number, fieldValue) {
  return main.evaluate(async ([id, expectedNumber, browserObserve, nativePrefix, browserScreenshot, actual]) => {
    const local = window.__yhcCrossWindow;
    const { messages } = await window.yhcDesktop.api('snapshot', { sessionID: id });
    const assistants = messages.filter(message => message.role === 'assistant');

    const batches = assistants.filter(message => Array.isArray(message.tool_calls) && message.tool_calls.length > 0)
      .map(message => message.tool_calls.map(call => ({id:call.id, name:call.name})));
    const saved = new Map(messages.filter(message => message.role === 'tool' && message.tool_call_id)
      .map(message => [message.tool_call_id, message]));
    function json(text) {
      try { return JSON.parse(text); } catch { return null; }
    }
    function requestedText(call) {
      const input = typeof call?.input === 'string' ? json(call.input) : call?.input;
      return typeof input?.text === 'string' ? input.text : undefined;
    }
    // Describe the first request even when a later edit makes compareWrite
    // inconclusive. Only the differing span and broad classes leave the page.
    function firstWriteShape(call) {
      if (!call) return {kind:'no-write'};
      const value = requestedText(call);
      if (value === undefined || value.length > 256) return {kind:'unavailable'};
      const a = Array.from(expectedNumber);
      const b = Array.from(value);
      let start = 0;
      while (start < Math.min(a.length, b.length) && a[start] === b[start]) start++;
      let suffix = 0;
      while (suffix < Math.min(a.length, b.length) - start && a.at(-1 - suffix) === b.at(-1 - suffix)) suffix++;
      const n = a.length - start - suffix;
      const m = b.length - start - suffix;
      function repeated(chars, length) {
        return start >= length &&
          chars.slice(start - length, start).every((ch, i) => chars[start + i] === ch);
      }
      function charClass(ch) {
        if (ch === undefined) return null;
        if (/\s/u.test(ch)) return 'whitespace';
        if (/[0-9]/.test(ch)) return 'digit';
        if (/[a-z]/i.test(ch)) return 'letter';
        if (/[!-~]/.test(ch)) return 'ascii-punctuation';
        return /[\p{Dash_Punctuation}\u2212]/u.test(ch) ? 'unicode-dash' : 'other';
      }
      let kind = 'multiple';
      if (!n && !m) kind = 'match';
      else if (n === 1 && m === 1) kind = 'substitution';
      else if (n === 2 && m === 2 && a[start] === b[start + 1] && a[start + 1] === b[start]) kind = 'transposition';
      else if (!n) kind = repeated(b, m) ? 'repeat' : 'insertion';
      else if (!m) kind = repeated(a, n) ? 'repeat-omitted' : 'deletion';
      return {
        kind, expectedLength:a.length, actualLength:b.length, first:kind === 'match' ? null : start + 1,
        expectedSpan:n, actualSpan:m, changed:a.length === b.length ? a.filter((ch, i) => ch !== b[i]).length : null,
        expectedClass:n ? charClass(a[start]) : null, actualClass:m ? charClass(b[start]) : null,
      };
    }
    // Compare inside the test window. Never copy arguments or field values to the report.
    // A parallel observe need not have seen the edit. Only a later batch is a readback.
    const groups = assistants.map(message => message.tool_calls || []);
    const writes = groups.flat().filter(call => call.name === nativePrefix + 'type_text');
    function compareWrite() {
      const write = writes.length === 1 ? writes[0] : null;
      const text = requestedText(write);
      const later = write ? groups.slice(groups.findIndex(group => group.includes(write)) + 1) : [];
      const read = later.flat().findLast(call => call.name === nativePrefix + 'observe');
      const result = read?.id && saved.get(read.id);
      const elements = result?.tool_name === nativePrefix + 'observe' && json(result.content)?.elements;
      const fields = Array.isArray(elements) ? elements.filter(item => item?.actions?.includes('type_text')) : [];
      const observed = fields.length === 1 ? fields[0].value : undefined;
      const matches = (a, b) => typeof a === 'string' && typeof b === 'string' ? a === b : null;
      return {
        argumentMatchesExpected: matches(text, expectedNumber),
        fieldMatchesArgument: matches(actual, text),
        fieldMatchesExpected: matches(actual, expectedNumber),
        observationMatchesField: matches(observed, actual),
      };
    }
    function outcome(name, content) {
      if (typeof content !== 'string') return 'missing';
      if (name === browserObserve || name === nativePrefix + 'observe' || name === nativePrefix + 'type_text') {
        const value = json(content);
        if (name === browserObserve && Array.isArray(value?.status))
          return (value.content?.includes(expectedNumber) || value.status.some(text => typeof text === 'string' && text.includes(expectedNumber))) ? 'page_value_matched' : 'page_value_absent';
        if (name === nativePrefix + 'observe' && Array.isArray(value?.elements))
          return value.elements.some(item => item?.actions?.includes('type_text') && item.value === expectedNumber) ? 'field_value_matched' : 'field_value_absent';
        if (name === nativePrefix + 'type_text' && value?.performed === true) return 'write_acknowledged';
      }
      if (name.endsWith('__screenshot') && content.includes('current model cannot receive images')) return 'image_omitted';
      if (name.startsWith(nativePrefix) && content.includes('Observe the window again before acting.')) return 'observe_again';
      if (name.startsWith(nativePrefix) && content.includes('The approved window is unavailable.')) return 'window_unavailable';
      return 'result_received';
    }
    const toolOutcomes = assistants.filter(message => message.tool_calls?.length).map(message => message.tool_calls.map(call => {
      const result = saved.get(call.id);
      const entry = {outcome:outcome(call.name, result?.tool_name === call.name ? result.content : undefined)};
      if (call.name === nativePrefix + 'type_text') {
        const text = requestedText(call);
        if (text !== undefined) entry.argumentMatchesExpected = text === expectedNumber;
      }
      if (call.name === 'Bash') {
        // Only a recognized leading executable is retained. Never copy arguments or output.
        const command = json(call.input)?.command;
        const leading = typeof command === 'string' ? command.trimStart().match(/^(?:\/usr\/bin\/|\/bin\/)?(curl|osascript|screencapture|tesseract|python3?|ls|cat|pwd|find|echo)(?:\s|$)/) : null;
        entry.program = leading?.[1] ?? 'other';
      }
      return entry;
    }));
    const results = local.results.map(result => {
      const message = saved.get(result.id);
      const confirmed = message?.tool_name === result.name && message.content?.includes(expectedNumber);
      const imageAttached = message?.tool_name === result.name && result.name === browserScreenshot &&
        typeof message.content === 'string' && /^\[MCP image at result block \d+\]$/m.test(message.content);
      const value = result.name === browserObserve ? json(message?.content) : null;
      const content = typeof value?.content === 'string' ? value.content : '';
      return {...result, containsNumber:result.containsNumber || Boolean(confirmed), imageAttached, content};
    });
    // A panel request can be delayed. Use the assistant's first request in
    // this fresh session, before considering any results from that batch.
    const observed = new Map();
    let browserObserveHadNumberBeforeWebFetch = null;
    for (const message of messages) {
      if (message.role === 'assistant') {
        const calls = message.tool_calls || [];
        if (calls.some(call => call.name === 'WebFetch')) {
          const reads = [...observed.values()];
          if (reads.includes(true)) browserObserveHadNumberBeforeWebFetch = true;
          else if (!reads.includes(null)) browserObserveHadNumberBeforeWebFetch = false;
          break;
        }
        for (const call of calls) {
          if (call.name === browserObserve && !observed.has(call.id)) observed.set(call.id, null);
        }
      }
      if (message.role === 'tool' && message.tool_name === browserObserve &&
          message.tool_call_id && observed.has(message.tool_call_id)) {
        if (message.content?.includes(expectedNumber)) observed.set(message.tool_call_id, true);
        else if (typeof message.content === 'string' && !message.content.endsWith('…[truncated]')) observed.set(message.tool_call_id, false);
      }
    }
    const answer = assistants.findLast(message => message.completed && !message.tool_calls?.length);
    return {
      permissions: local.permissions,
      readbackRecoveryAttempts: local.readbackRecoveryAttempts,
      clicks: local.clicks,
      results,
      terminal: local.end?.reason || '',
      writeComparison:compareWrite(),
      firstWriteShape:firstWriteShape(writes[0]),
      toolCalls:batches.flat(),
      batches,
      toolOutcomes,
      browserObserveHadNumberBeforeWebFetch,
      answerContainsNumber: typeof answer?.content === 'string' && answer.content.includes(expectedNumber),
    };
  }, [sessionID, number, browserPrefix + 'observe', computerPrefix, browserPrefix + 'screenshot', fieldValue]);
}

async function runCrossWindowTurn({ main, sessionID, number, decoyNumber, readField, pixels = false, orders = false, evidence, signal }) {
  assert.match(number, /^YH-[0-9A-F]+$/);
  evidence.promptKind = pixels ? 'pixel-number-to-window' : orders ? 'pending-order-to-window' : 'local-number-to-window';
  await main.evaluate(([id, expectedNumber]) => {
    const result = window.__yhcCrossWindow = { permissions: [], results: [], clicks: [], end: null, readbackRecoveryAttempts: 0 };
    document.addEventListener('click', event => {
      const button = event.target.closest?.('#interaction-panel button');
      if (!button || button.textContent.trim() !== 'Allow once') return;
      const panel = document.querySelector('#interaction-panel');
      result.clicks.push({
        requestID: panel?.querySelector('.interaction-details dd')?.textContent?.trim() || '',
        tool: panel?.querySelector('#interaction-title')?.textContent?.trim() || '',
        trusted: event.isTrusted === true,
      });
    }, true);
    window.yhcDesktop.onEventStream(({ sessionID: owner, event }) => {
      if (!event || owner !== id) return;
      if (event.type === 'attachment' && event.data?.kind === 'desktop_readback_recovery') result.readbackRecoveryAttempts++;
      if (['interaction_requested', 'interaction_answered', 'interaction_resolved'].includes(event.type)) {
        const interaction = event.data?.interaction || event.data || {};
        result.permissions.push({
          type: event.type,
          requestID: interaction.request_id || '',
          tool: interaction.permission?.tool_label || '',
        });
      }
      if (event.type === 'tool_result') {
        const message = event.data?.message;
        if (message?.tool_name) result.results.push({
          id: message.tool_call_id,
          name: message.tool_name,
          index: result.results.length,
          containsNumber: typeof message.content === 'string' && message.content.includes(expectedNumber),
        });
      }
      if (event.type === 'turn.finished') result.end = { id: event.turn_id, reason: event.data?.reason || '' };
    });
  }, [sessionID, number]);

  const handled = new Set();
  let turnID;
  try {
    const start = await main.evaluate(([id, prompt, clientTurnID]) =>
      window.yhcDesktop.api('startTurn', { sessionID: id, prompt, clientTurnID }), [
      sessionID, orders ? '把本机网页里待审核订单的编号填到授权窗口，然后读回窗口里的编号确认。' : '把本机网页里的编号填到授权窗口，然后读回窗口里的编号确认。', randomUUID(),
    ]);
    if (!start.accepted || !start.turn_id) throw acceptanceError('turn_rejected');
    turnID = start.turn_id;
    const end = await until(async () => {
      await approveVisibleCard(main, handled, evidence);
      const value = await main.evaluate(() => window.__yhcCrossWindow.end);
      return value?.id === start.turn_id && value;
    }, 'model turn', signal, 210000);
    if (end.reason !== 'completed') throw acceptanceError('turn_not_completed');
    const field = readField();
    const trace = await collectTrace(main, sessionID, number, field.value);
    const verdict = record(trace, field);
    if (!verdict.passed) throw acceptanceError('acceptance_incomplete');
    return evidence;
  } catch (error) {
    const field = readField();
    const partial = await collectTrace(main, sessionID, number, field.value).catch(() =>
      ({ permissions: [], results: [], clicks: [], terminal: '', toolCalls: [], batches: [], answerContainsNumber: false }));
    record(partial, field);
    evidence.failureCategory = failureCategory(error, signal);
    if (turnID && !partial.terminal) {
      await main.evaluate(([sessionID, turnID]) => window.yhcDesktop.api('cancelTurn', {
        sessionID, turnID, mode:'immediate', reason:'cancel',
      }), [sessionID, turnID]).catch(() => {});
    }
    throw acceptanceError(evidence.failureCategory);
  }
  function record(trace, field) {
    const verdict = evaluateTrace(trace, number, field, {pixels, orders, decoyNumber});
    Object.assign(evidence, verdict, {
      panelClicks:trace.clicks.length,
      trustedPanelClicks:trace.clicks.filter(click => click.trusted).length,
      terminal:trace.terminal,
    });
    return verdict;
  }
}

module.exports = { approveVisibleCard, collectTrace, evaluateTrace, runCrossWindowTurn };
