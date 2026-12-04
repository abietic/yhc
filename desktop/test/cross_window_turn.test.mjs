import assert from 'node:assert/strict';
import test from 'node:test';
import { evaluateTrace } from '../browser-use/acceptance/cross-window-turn.cjs';

const browser = 'mcp__yhc-chat-browser__observe';
const computer = 'mcp__yhc-computer-use__observe';
const write = 'mcp__yhc-computer-use__type_text';

function complete(overrides = {}) {
  return {
    permissions: [
      { type: 'interaction_requested', requestID: 'permission-browser', tool: browser },
      { type: 'interaction_answered', requestID: 'permission-browser' },
      { type: 'interaction_requested', requestID: 'permission-window', tool: computer },
      { type: 'interaction_answered', requestID: 'permission-window' },
      { type: 'interaction_resolved', requestID: 'permission-browser' },
    ],
    clicks: [
      { requestID: 'permission-browser', tool: browser, trusted: true },
      { requestID: 'permission-window', tool: computer, trusted: true },
    ],
    results: [
      { name: browser, index: 0, containsNumber: true },
      { name: write, index: 1, containsNumber: false },
      { name: computer, index: 2, containsNumber: true },
    ],
    toolCalls: [{ id: 'permission-browser', name: browser }, { id: 'permission-window', name: computer }],
    batches: [[{id:'permission-browser',name:browser}, {id:'permission-window',name:computer}]],
    terminal: 'completed',
    answerContainsNumber: true,
    ...overrides,
  };
}

test('accepts serial business completion while recording a separate parallel approval sample', () => {
  const verdict = evaluateTrace(complete(), 'YH-1A', { value: 'YH-1A', changes: 1 });
  assert.equal(verdict.passed, true);
  assert.equal(verdict.parallelApprovals, true);
  assert.equal(verdict.allApprovalsTrusted, true);
});

test('keeps business acceptance when production resolves the first request before the second permission', () => {
  const trace = complete();
  trace.permissions = [
    trace.permissions[0], trace.permissions[1],
    { type: 'interaction_resolved', requestID: 'permission-browser' },
    ...trace.permissions.slice(2),
  ];
  const verdict = evaluateTrace(trace, 'YH-1A', { value: 'YH-1A', changes: 1 });
  assert.equal(verdict.parallelApprovals, false);
  assert.equal(verdict.passed, true);
});

test('rejects unrelated requested tools and never marks strict selection true', () => {
  const trace = complete();
  trace.permissions.push({ type: 'interaction_requested', requestID: 'shell', tool: 'Bash' });
  const verdict = evaluateTrace(trace, 'YH-1A', { value: 'YH-1A', changes: 1 });
  assert.equal(verdict.strictToolSelection, false);
  assert.equal(verdict.passed, false);
});

test('reports model batch order even for a requested tool without a result', () => {
  const trace = complete();
  trace.batches.push([
    {id:'unexpected', name:'Bash', input:'private command'},
    {id:'verify', name:computer},
  ]);
  trace.toolCalls = trace.batches.flat();
  const verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1});
  assert.deepEqual(verdict.toolBatches, [[browser, computer], ['Bash', computer]]);
  assert.equal(verdict.strictToolSelection, false);
});

test('rejects mismatched or untrusted approval cards', () => {
  const trace = complete({ clicks: [
    { requestID: 'permission-browser', tool: computer, trusted: true },
    { requestID: 'permission-window', tool: computer, trusted: false },
  ] });
  const verdict = evaluateTrace(trace, 'YH-1A', { value: 'YH-1A', changes: 1 });
  assert.equal(verdict.allApprovalsTrusted, false);
  assert.equal(verdict.passed, false);
});

test('does not accept empty or incomplete traces as strict tool selection', () => {
  let verdict = evaluateTrace({ permissions: [], clicks: [], results: [], toolCalls: [], batches: [], writeIndex: -1, terminal: '', answerContainsNumber: false }, 'YH-1A', { value: '', changes: 0 });
  assert.equal(verdict.strictToolSelection, false);
  verdict = evaluateTrace(complete({ terminal: 'cancelled' }), 'YH-1A', { value: 'YH-1A', changes: 1 });
  assert.equal(verdict.strictToolSelection, false);
  assert.equal(verdict.passed, false);
});

test('rejects duplicate writes even when the field observes the right value', () => {
  const trace = complete({ results: [
    { name: browser, index: 0, containsNumber: true },
    { name: write, index: 1, containsNumber: false },
    { name: write, index: 2, containsNumber: false },
    { name: computer, index: 3, containsNumber: true },
  ], writeIndex: 1 });
  const verdict = evaluateTrace(trace, 'YH-1A', { value: 'YH-1A', changes: 1 });
  assert.equal(verdict.passed, false);
});

test('attributes parallel approval only to requests from the actual model batch', () => {
  const trace = complete({batches:[[{id:'other-browser',name:browser}, {id:'other-window',name:computer}]]});
  const verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1});
  assert.equal(verdict.parallelBatch, true);
  assert.equal(verdict.parallelApprovals, false);
  assert.equal(verdict.passed, true);
});
