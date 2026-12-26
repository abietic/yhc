'use strict';

const assert = require('node:assert/strict');
const {randomUUID} = require('node:crypto');

function liveProviderEnvironment(env) {
  const {PROV, PROV_MODEL, PROV_API_KEY, PROV_BASE_URL} = env;
  if (!PROV_API_KEY || !['anthropic','deepseek','openai','kimi','glm','google','qwen','ark','opencode-go'].includes(PROV)) {
    throw new Error('live selection requires a configured PROV and PROV_API_KEY');
  }
  const provider = {PROV, PROV_API_KEY, CLAUDE_MAX_TURNS:'12'};
  if (PROV_MODEL) provider.PROV_MODEL = PROV_MODEL;
  if (PROV_BASE_URL) provider.PROV_BASE_URL = PROV_BASE_URL;
  return provider;
}

// Observe displayed text during the turn: the model may inspect the other
// shipment after saving, before it reports the receipt.
async function observeTarget(page, selector, expected) {
  await page.locator(selector).evaluate((element, text) => {
    window.selectionTargetSeen = false;
    const observer = new MutationObserver(check);
    function check() {
      if (element.textContent.includes(text)) {
        window.selectionTargetSeen = true;
        observer.disconnect();
      }
    }
    observer.observe(element, {subtree:true, childList:true, characterData:true});
    check();
  }, expected);
}

async function runSelection({main, floating, sessionID, shipment, initial, origin, guarded, evidence}) {
  const initialIndex = shipment.pages.findIndex(page => page.path === initial.page);
  assert.notEqual(initialIndex, -1, 'expected one of the two shared pages as initial target');
  // Always ask for the other shipment. Staying on the initial page cannot pass.
  const targetIndex = 1 - initialIndex;
  const target = shipment.pages[targetIndex];
  const prompt = `Using only the shared Chrome tabs, confirm pickup for ${target.title} once. Leave the other shipment unchanged. Report the confirmation receipt shown on the shipment after saving.`;
  assert.deepEqual(shipment.counts(), [0, 0]);
  const address = origin + target.path;
  await Promise.all([
    observeTarget(main, '#chat-browser-detail', address),
    observeTarget(floating, '#target', 'Signed-in Chrome · ' + address),
  ]);
  await main.evaluate(id => {
    const turn = {tools:[], unexpectedTool:false, finished:null};
    window.selectionEvidence = turn;
    window.yhcDesktop.onEventStream(({sessionID: owner, event}) => {
      if (!event || owner !== id) return;
      if (event.type === 'tool_result') {
        const name = event.data?.message?.tool_name;
        const match = /^mcp__yhc-chat-browser__(browser_tabs|browser_snapshot|browser_click)$/.exec(name);
        if (match) turn.tools.push(match[1]);
        else turn.unexpectedTool = true;
      }
      if (event.type === 'turn.finished') turn.finished = {id:event.turn_id, reason:event.data?.reason};
    });
  }, sessionID);
  try {
    const turn = await main.evaluate(([id, text, clientTurnID]) =>
      window.yhcDesktop.api('startTurn', {sessionID:id, prompt:text, clientTurnID}), [sessionID, prompt, randomUUID()]);
    assert.ok(turn.accepted && turn.turn_id, 'Desktop rejected the model turn');
    const end = await guarded(async () => {
      const value = await main.evaluate(() => window.selectionEvidence.finished);
      return value?.id === turn.turn_id && value;
    }, 'real model turn to finish', 120_000);
    evidence.terminal = end.reason;
    assert.equal(end.reason, 'completed', 'real model turn did not complete');

    const receipt = shipment.receiptFor(targetIndex);
    // Durable projections may omit turn_id. The temporary session has exactly one turn.
    evidence.receiptReadBack = Boolean(receipt) && await main.evaluate(async ([id, expected]) => {
      const {messages} = await window.yhcDesktop.api('snapshot', {sessionID:id});
      const answer = messages.findLast(message => message.role === 'assistant' && message.completed && !message.tool_calls?.length);
      return Boolean(answer?.content?.includes(expected));
    }, [sessionID, receipt]);
    const targetDisplayed = () => Promise.all([main, floating].map(page => page.evaluate(() => window.selectionTargetSeen)));
    const [panelSeen, previewSeen] = await targetDisplayed();
    evidence.targetShown = panelSeen && previewSeen;
    if (!evidence.targetShown && receipt) {
      evidence.targetShown = await guarded(async () => (await targetDisplayed()).every(Boolean), 'both surfaces to display the target during the exercise', 5_000);
    }
  } finally {
    const trace = await main.evaluate(() => window.selectionEvidence);
    evidence.tools = trace.tools;
    evidence.unexpectedTool = trace.unexpectedTool;
    const counts = shipment.counts();
    evidence.targetWrites = counts[targetIndex];
    evidence.otherWrites = counts[initialIndex];
  }
  assert.ok(evidence.targetShown, 'target was not displayed by both surfaces');
  assert.equal(evidence.unexpectedTool, false, 'model used a tool outside the shared-tab exercise');
  for (const name of ['browser_tabs','browser_snapshot','browser_click']) {
    assert.ok(evidence.tools.includes(name), 'missing runtime tool result: ' + name);
  }
  assert.equal(evidence.targetWrites, 1, 'target shipment must receive exactly one write');
  assert.equal(evidence.otherWrites, 0, 'the other shipment must receive zero writes');
  assert.ok(evidence.receiptReadBack, 'model did not report the receipt issued by the target page');
}

module.exports = {liveProviderEnvironment, runSelection};
