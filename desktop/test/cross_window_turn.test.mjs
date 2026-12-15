import assert from 'node:assert/strict';
import test from 'node:test';
import { runInNewContext } from 'node:vm';
import turn from '../browser-use/acceptance/cross-window-turn.cjs';

const { collectTrace, evaluateTrace } = turn;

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

test('reports whether a browser observe returned the fixture number before the first WebFetch request', async t => {
  const number = 'YH-AB12';
  const ask = (...calls) => ({role:'assistant', tool_calls:calls.map(([id, name]) => ({id, name}))});
  const result = (id, name, content) => ({role:'tool', tool_call_id:id, tool_name:name, content});
  const observe = ['page', browser];
  const fetch = ['fetch', 'WebFetch'];
  const read = result('page', browser, number);
  const cases = [
    ['read, then pending fetch', [ask(observe), read, ask(fetch)], true],
    ['first fetch precedes read', [ask(fetch), ask(observe), read, ask(['later', 'WebFetch'])], false],
    ['both tools requested together', [ask(observe, fetch), read], false],
    ['prior output lacks this number', [ask(observe), result('page', browser, 'YH-0000'), ask(fetch)], false],
    ['number only in window result', [ask(['window', computer]), result('window', computer, number), ask(fetch)], false],
    ['truncated observe', [ask(observe), result('page', browser, 'prefix\n…[truncated]'), ask(fetch)], null],
    ['unrelated result ID', [ask(observe), result('other', browser, number), ask(fetch)], null],
    ['unidentified call and result', [ask([undefined, browser]), result(undefined, browser, number), ask(fetch)], null],
    ['no fetch', [ask(observe), read], null],
    ['prior observe result missing', [ask(observe), ask(fetch)], null],
  ];
  for (const [label, messages, expected] of cases) {
    await t.test(label, async () => {
      const window = {
        yhcDesktop:{api:async () => ({messages})},
        __yhcCrossWindow:{permissions:[], clicks:[], results:[]},
      };
      const main = {evaluate:(fn, args) => runInNewContext(`(${fn})(args)`, {window, args})};
      const trace = await collectTrace(main, 'fixture-session', number);
      const verdict = evaluateTrace(trace, number, {value:'', changes:0});
      assert.equal(verdict.browserObserveHadNumberBeforeWebFetch, expected);
    });
  }
});

test('matches redacted diagnostic outcomes to the requested calls, including missing results', async () => {
  const number = 'YH-AABB';
  const shot = 'mcp__yhc-computer-use__screenshot';
  const messages = [
    {role:'assistant',tool_calls:[{id:'p',name:browser},{id:'s',name:shot}]},
    {role:'tool',tool_name:shot,tool_call_id:'s',content:'[MCP image at result block 1 omitted: current model cannot receive images]'},
    {role:'tool',tool_name:browser,tool_call_id:'p',content:JSON.stringify({status:[number]})},
    {role:'assistant',tool_calls:[{id:'b',name:'Bash',input:'{"command":"curl private-argument"}'}]},
    {role:'assistant',tool_calls:[{id:'w',name:write},{id:'r',name:computer}]},
    {role:'tool',tool_name:write,tool_call_id:'w',content:'{"performed":true}'},
    {role:'tool',tool_name:computer,tool_call_id:'r',content:JSON.stringify({elements:[{value:number,actions:['type_text']}]})},
  ];
  const window = {yhcDesktop:{api:async () => ({messages})}, __yhcCrossWindow:{permissions:[],clicks:[],results:[]}};
  const trace = await collectTrace({evaluate:(fn,args) => runInNewContext(`(${fn})(args)`, {window,args})}, 'fixture', number);
  const report = evaluateTrace(trace, number, {value:'',changes:0});
  assert.deepEqual(JSON.parse(JSON.stringify(report.toolOutcomes)), [
    [{outcome:'page_value_matched'}, {outcome:'image_omitted'}],
    [{outcome:'missing', program:'curl'}],
    [{outcome:'write_acknowledged'}, {outcome:'field_value_matched'}],
  ]);
  assert.ok(!JSON.stringify(report).includes('private-argument'));
  assert.ok(!JSON.stringify(report).includes(number));
});

test('distinguishes a bad transcription, native edit and readback without reporting their contents', async () => {
  const expected = 'YH-12AB';
  const other = 'YH-12A8';
  async function compare(argument, actual, observed, {sameBatch = false, extraWrite = false} = {}) {
    const edit = {id:'edit', name:write, input:JSON.stringify({text:argument})};
    const read = {id:'read', name:computer};
    const messages = [
      {role:'assistant', tool_calls:[edit, ...(sameBatch ? [read] : [])]},
      {role:'tool', tool_call_id:'edit', tool_name:write, content:'{"performed":true}'},
      ...(!sameBatch ? [{role:'assistant', tool_calls:[read]}] : []),
      {role:'tool', tool_call_id:'read', tool_name:computer,
        content:JSON.stringify({elements:[{actions:['type_text'], value:observed}]})},
      ...(extraWrite ? [{role:'assistant', tool_calls:[{...edit, id:'again', input:{text:other}}]}] : []),
    ];
    const window = {yhcDesktop:{api:async () => ({messages})}, __yhcCrossWindow:{permissions:[], clicks:[], results:[]}};
    const main = {evaluate:(fn, args) => runInNewContext(`(${fn})(args)`, {window, args})};
    const trace = await collectTrace(main, 'fixture', expected, actual);
    const report = evaluateTrace(trace, expected, {value:actual, changes:1}, {pixels:true});
    assert.doesNotMatch(JSON.stringify(report), /YH-|private/);
    if (extraWrite) {
      const outcomes = Array.from(report.toolOutcomes.flat(), e => e.argumentMatchesExpected);
      assert.deepEqual(outcomes, [true, undefined, false]);
    }
    const c = report.writeComparison;
    return [c.argumentMatchesExpected, c.fieldMatchesArgument, c.fieldMatchesExpected, c.observationMatchesField];
  }
  assert.deepEqual(await compare(other, other, other), [false, true, false, true]);
  assert.deepEqual(await compare(expected, other, other), [true, false, false, true]);
  assert.deepEqual(await compare(expected, expected, other), [true, true, true, false]);
  assert.deepEqual(await compare(expected, expected, expected), [true, true, true, true]);
  assert.deepEqual(await compare(expected, expected, expected, {sameBatch:true}), [true, true, true, null]);
  assert.deepEqual(await compare(expected, expected, expected, {extraWrite:true}), [null, null, true, null]);
  assert.deepEqual(await compare(undefined, 'private', undefined), [null, null, false, null]);
});

test('reports the first edit shape by code point without retaining either string or rescoring', async () => {
  const expected = '🧪Q-78AB';
  async function sample(...inputs) {
    const messages = inputs.map((value, i) => ({role:'assistant', tool_calls:[
      {id:String(i), name:write, input:i ? {text:value} : JSON.stringify({text:value})},
    ]}));
    const window = {yhcDesktop:{api:async () => ({messages})}, __yhcCrossWindow:{permissions:[], clicks:[], results:[]}};
    const main = {evaluate:(fn, args) => runInNewContext('(' + fn + ')(args)', {window, args})};
    const trace = await collectTrace(main, 'fixture', expected, expected);
    const report = evaluateTrace(trace, expected, {value:expected, changes:1}, {pixels:true});
    assert.equal(report.passed, false);
    assert.doesNotMatch(JSON.stringify(report), /🧪|78AB|private|‑/);
    return report.firstWriteShape;
  }
  const diff = await sample('🧪Q‑78AB', expected);
  assert.deepEqual({...diff}, {kind:'substitution', expectedLength:7, actualLength:7,
    first:3, expectedSpan:1, actualSpan:1, changed:1, expectedClass:'ascii-punctuation', actualClass:'unicode-dash'});
  assert.equal((await sample(expected)).kind, 'match');
  assert.equal((await sample('🧪Q-7878AB')).kind, 'repeat');
  assert.equal((await sample('🧪Q-78B')).kind, 'deletion');
  assert.equal((await sample('🧪Q-87AB')).kind, 'transposition');
  assert.equal((await sample('🧪Q-7X8AB')).kind, 'insertion');
  assert.equal((await sample('🧪Q-78XX')).kind, 'multiple');
  assert.equal((await sample('private'.repeat(50))).kind, 'unavailable');
  assert.equal((await sample(undefined)).kind, 'unavailable');
  assert.equal((await sample()).kind, 'no-write');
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

test('requires the first browser observe to associate both order rows before one write', () => {
  const calls = [{id:'b',name:browser}, {id:'w',name:write}, {id:'r',name:computer}];
  const observation = {name:browser, id:'b', index:0, containsNumber:true, content:'- row\n  - cell "YH-PENDING"\n  - cell "待审核"\n- row\n  - cell "已批准"\n  - cell "YH-DECOY"'};
  const trace = complete({
    toolCalls:calls, batches:calls.map(call => [call]),
    toolOutcomes:[[{outcome:'page_value_matched'}],[{outcome:'write_acknowledged'}],[{outcome:'field_value_matched'}]],
    results:[observation, {name:write, index:1}, {name:computer, index:2, containsNumber:true}],
  });
  const check = () => evaluateTrace(trace, 'YH-PENDING', {value:'YH-PENDING', changes:1}, {orders:true, decoyNumber:'YH-DECOY'});
  assert.equal(check().passed, true);
  assert.equal(check().orderEvidence.writeRequests, 1);
  trace.toolCalls = [{id:'missing', name:browser}, ...calls];
  trace.batches.unshift([trace.toolCalls[0]]);
  assert.equal(check().passed, false);
  trace.results.unshift({id:'missing', name:browser, index:0, content:'', containsNumber:false});
  assert.equal(check().orderEvidence.pendingRowObserved, false);
  trace.results.shift();
  trace.toolCalls = calls;
  trace.batches = [[calls[0], calls[1]], [calls[2]]];
  assert.equal(check().orderEvidence.firstObserveBeforeWrite, false);
  trace.batches = calls.map(call => [call]);
  observation.content = '- row\n  - cell "YH-PENDING"\n  - cell "已批准"\n- row\n  - cell "YH-DECOY"\n  - cell "待审核"';
  assert.equal(check().orderEvidence.pendingRowObserved, false);
  assert.equal(check().orderEvidence.decoyRowObserved, false);
  assert.equal(check().passed, false);
});

test('pixel evidence accepts only a paired delivered MCP image marker', async () => {
  const name = 'mcp__yhc-chat-browser__screenshot';
  for (const [content, expected] of [
    ['[MCP image at result block 1]\nobserve for text', true],
    ['[MCP image at result block 1] (omitted: this entrypoint cannot deliver images)', false],
    ['[MCP image at result block 1 omitted: current model cannot receive images]', false],
    ['Capture failed', false],
  ]) {
    const window = {
      yhcDesktop:{api:async () => ({messages:[{role:'tool',tool_call_id:'shot',tool_name:name,content}]})},
      __yhcCrossWindow:{permissions:[],clicks:[],results:[{id:'shot',name,index:0}]},
    };
    const trace = await collectTrace({evaluate:(fn,args) => runInNewContext(`(${fn})(args)`, {window,args})}, 'fixture', 'YH-23');
    assert.equal(trace.results[0].imageAttached, expected);
  }
});

test('pixel receipt requires a successful browser screenshot before one write', () => {
  const screenshot = 'mcp__yhc-chat-browser__screenshot';
  const trace = complete({
    results: [
      { name:browser, index:0, containsNumber:false },
      { id:'shot', name:screenshot, index:1, containsNumber:false, imageAttached:true },
      { name:write, index:2, containsNumber:false },
      { name:computer, index:3, containsNumber:true },
    ],
    toolCalls: [{id:'page',name:browser},{id:'shot',name:screenshot},{id:'write',name:write},{id:'read',name:computer}],
    batches: [[{id:'page',name:browser}], [{id:'shot',name:screenshot}], [{id:'write',name:write}], [{id:'read',name:computer}]],
    toolOutcomes: [[{outcome:'page_value_absent'}], [{outcome:'result_received'}], [{outcome:'write_acknowledged'}], [{outcome:'field_value_matched'}]],
  });
  let verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1}, {pixels:true});
  assert.equal(verdict.passed, true);
  assert.equal(verdict.pixelEvidence.pageScreenshotBeforeWrite, true);
  assert.equal(verdict.pixelEvidence.writeRequests, 1);
  trace.results[1].imageAttached = false;
  verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1}, {pixels:true});
  assert.equal(verdict.passed, false);
  trace.results[1].imageAttached = true;
  trace.results[0].containsNumber = true;
  verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1}, {pixels:true});
  assert.equal(verdict.passed, false);
  trace.results[0].containsNumber = false;
  trace.batches = [[{id:'page',name:browser}], [{id:'shot',name:screenshot},{id:'write',name:write}], [{id:'read',name:computer}]];
  verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1}, {pixels:true});
  assert.equal(verdict.passed, false);
});

test('pixel receipt keeps the screenshot result when the model never writes', () => {
  const name = 'mcp__yhc-chat-browser__screenshot';
  const shot = {id:'page-shot', name};
  const trace = complete({
    toolCalls:[shot], batches:[[shot]], results:[{...shot, index:0, imageAttached:true, containsNumber:true}],
    terminal:'cancelled', answerContainsNumber:false,
  });
  const check = () => evaluateTrace(trace, 'YH-1A', {value:'', changes:0}, {pixels:true});
  assert.equal(check().passed, false);
  assert.equal(check().pixelEvidence.pageImageAttached, true);
  assert.equal(check().pixelEvidence.pageScreenshotBeforeWrite, false);
  assert.equal(check().pixelEvidence.noTextReadBeforeWrite, false);
  assert.equal(check().pixelEvidence.writeRequests, 0);
  trace.results[0].id = 'different-call';
  assert.equal(check().pixelEvidence.pageImageAttached, false);
});

test('attributes parallel approval only to requests from the actual model batch', () => {
  const trace = complete({batches:[[{id:'other-browser',name:browser}, {id:'other-window',name:computer}]]});
  const verdict = evaluateTrace(trace, 'YH-1A', {value:'YH-1A', changes:1});
  assert.equal(verdict.parallelBatch, true);
  assert.equal(verdict.parallelApprovals, false);
  assert.equal(verdict.passed, true);
});

test('unexpected permission diagnostics retain the refusal without leaking card details', async () => {
  for (const [reason, requestID, tool, requestedTool] of [
    ['missing_request_id', '', browser, browser],
    ['unmounted_tool', 'test-card', 'Bash', 'Bash'],
    ['card_event_mismatch', 'test-card', computer, browser],
  ]) {
    const receipt = {};
    const main = { evaluate: async () => ({requestID, tool, requestedTool}) };
    await assert.rejects(() => turn.approveVisibleCard(main, new Set(), receipt), e => e.category === 'unexpected_permission');
    assert.deepEqual(receipt, { permissionIssue: reason });
  }
});
