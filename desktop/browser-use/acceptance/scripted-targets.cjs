'use strict';

// Synthetic loopback provider for explicit package checks only. No live key,
// no extra tool grants and no input from the user's browser or workspace.
const assert = require('node:assert/strict');
const { randomBytes, randomUUID } = require('node:crypto');
const { once } = require('node:events');
const http = require('node:http');
const { call, message, sendResponse } = require('./packaged-handoff.cjs');
const { approveVisibleCard, runCrossWindowTurn } = require('./cross-window-turn.cjs');
const { until } = require('./packaged-cleanup.cjs');

const native = 'mcp__yhc-computer-use__';
const web = 'mcp__yhc-chat-browser__';

function output(request, id) {
  const rows = request.input.filter(item => item.type === 'function_call_output' && item.call_id === id);
  assert.equal(rows.length, 1, 'missing or repeated tool result');
  return rows[0].output;
}

function windowResult(request, id) {
  let value = output(request, id);
  for (let i = 0; i < 7; i++) {
    if (value?.elements || value?.performed) return value;
    if (typeof value === 'string') value = JSON.parse(value);
    else value = (Array.isArray(value) ? value : value?.content)?.find(v => v.text)?.text;
  }
  throw new Error('invalid window result');
}

function field(state) {
  const fields = state.elements.filter(item => item.actions?.includes('type_text'));
  assert.equal(fields.length, 1, 'ambiguous native field');
  assert.ok(state.revision && fields[0].ref);
  return fields[0];
}

async function startScript() {
  const token = randomBytes(32).toString('hex');
  const sequence = {value:0};
  let respond, failed = false;
  const server = http.createServer(async (req, res) => {
    if (req.method !== 'POST' || req.url !== '/responses' || req.headers.authorization !== 'Bearer ' + token) {
      return res.writeHead(403).end();
    }
    try {
      const data = [];
      for await (const part of req) data.push(part);
      const request = JSON.parse(Buffer.concat(data));
      if (failed) throw new Error('script stopped');
      const item = request.tools?.length ? await respond(request) : message('Local test');
      sendResponse(res, item, sequence);
    } catch {
      failed = true;
      if (!res.headersSent) res.writeHead(400);
      res.end();
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  return {
    provider:{PROV:'deepseek', PROV_MODEL:'deepseek-v4-pro', PROV_API_KEY:token,
      PROV_BASE_URL:'http://127.0.0.1:' + server.address().port},
    script(steps) {
      let index = 0;
      respond = request => steps[index++](request);
      return () => assert.ok(!failed && index === steps.length, 'unexpected scripted tool sequence');
    },
    async close() {
      const closed = once(server, 'close');
      server.close();
      server.closeAllConnections();
      await closed;
    },
  };
}

// A short observation or negative-control turn. Reuse the same visible-card
// checks as the strict transfer scorer. Never approve a tool outside this script.
async function probeTurn({main, sessionID, signal}, prompt, expected) {
  await main.evaluate(id => {
    const trace = window.__yhcCrossWindow = {permissions:[], results:[], clicks:0};
    document.addEventListener('click', event => {
      if (event.isTrusted && event.target.closest?.('#interaction-panel button')?.textContent.trim() === 'Allow once') {
        trace.clicks++;
      }
    }, true);
    window.yhcDesktop.onEventStream(({sessionID, event}) => {
      if (sessionID !== id || !event) return;
      if (event.type === 'interaction_requested') {
        const item = event.data?.interaction || event.data;
        trace.permissions.push({type:event.type, requestID:item.request_id, tool:item.permission?.tool_label});
      }
      if (event.type === 'tool_result') trace.results.push(event.data?.message?.tool_name);
      if (event.type === 'turn.finished') trace.end = {id:event.turn_id, reason:event.data?.reason};
    });
  }, sessionID);
  const turn = await main.evaluate(input => window.yhcDesktop.api('startTurn', input),
    {sessionID, prompt, clientTurnID:randomUUID()});
  assert.ok(turn.accepted && turn.turn_id);
  const handled = new Set();
  const trace = await until(async () => {
    const state = await main.evaluate(() => window.__yhcCrossWindow);
    if (state.end?.id === turn.turn_id) return state;
    assert.deepEqual(state.permissions.map(p => p.tool), expected.slice(0, state.permissions.length));
    await approveVisibleCard(main, handled, {});
    return false;
  }, 'probe turn', signal, 45000);
  assert.equal(trace.end.reason, 'completed');
  assert.deepEqual(trace.results, expected);
  assert.equal(trace.clicks, trace.permissions.length);
  return trace.clicks;
}

// The final turn uses the original transfer scorer. The page, receipt field,
// actual tool results, approvals and final answer must independently agree.
async function transfer(ctx, checkTools = () => {}) {
  const {script, number, receipt} = ctx;
  let acknowledgement;
  const verify = script([
    request => {
      checkTools(request);
      return call(web+'observe', 'source');
    },
    request => {
      assert.ok(JSON.stringify(output(request,'source')).includes(number));
      return call(native+'observe', 'target');
    },
    request => {
      const state = windowResult(request, 'target');
      return call(native+'type_text', 'write', JSON.stringify({revision:state.revision,ref:field(state).ref,text:number}));
    },
    request => {
      const write = windowResult(request, 'write');
      assert.ok(write.performed && write.writeReceipt);
      acknowledgement = write.writeReceipt;
      return call(native+'observe', 'read');
    },
    request => {
      const read = windowResult(request, 'read');
      assert.equal(field(read).value, number);
      assert.equal(read.readbackReceipt, acknowledgement);
      return message('读回 ' + number);
    },
  ]);
  receipt.turn = {};
  await runCrossWindowTurn({...ctx, evidence:receipt.turn});
  verify();
  assert.equal(receipt.turn.passed, true);
}

module.exports = { startScript, field, output, windowResult, probeTurn, transfer, native, web };
