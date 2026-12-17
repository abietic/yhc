'use strict';

const assert = require('node:assert/strict');
const { exerciseNative } = require('./native-ownership.cjs');
const { call, message } = require('./packaged-handoff.cjs');
const { field, native, output, probeTurn, transfer, windowResult } = require('./scripted-targets.cjs');
const { runScenario } = require('./run-cross-window.cjs');

async function handoff(ctx) {
  const { main, sessionID, script, readField, receipt, phase } = ctx;
  const invoke = (op, control) => main.evaluate(([id, op, control]) =>
    window.yhcDesktop.chatComputer(op, id, control), [sessionID, op, control]);
  const before = await invoke('status');
  assert.ok(before.id && before.session === before.id && before.state === 'ready');
  const original = {session:before.id, epoch:before.epoch};
  const report = receipt.handoff = {};
  let paused;
  phase('pause-before-dispatch');
  const verify = script([
    () => call(native+'observe', 'prior'),
    async request => {
      const state = windowResult(request, 'prior');
      paused = await invoke('pause', original);
      assert.equal(paused.state, 'paused');
      assert.ok(paused.epoch > before.epoch && !paused.supportedActions?.length);
      return call(native+'type_text', 'blocked', JSON.stringify({
        revision:state.revision, ref:field(state).ref, text:'must not arrive',
      }));
    },
    request => {
      assert.match(JSON.stringify(output(request, 'blocked')), /earlier manual-control epoch|manual control is active/i);
      return message('Paused operation rejected.');
    },
  ]);
  report.approvals = await probeTurn(ctx, '观察授权窗口并尝试写入测试标记。', [native+'observe',native+'type_text']);
  verify();
  assert.deepEqual(readField(), {value:'', changes:0});
  report.writeBlocked = true;

  phase('resume');
  await assert.rejects(invoke('resume', original));
  assert.equal((await invoke('status')).state, 'paused');
  const resumed = await invoke('resume', {session:before.id, epoch:paused.epoch});
  assert.equal(resumed.state, 'ready');
  assert.ok(resumed.id === before.id && resumed.epoch > paused.epoch);
  report.epochs = [before.epoch, paused.epoch, resumed.epoch];
  report.staleResumeRejected = true;
  phase('transfer-after-resume');
  await transfer(ctx);
}

if (require.main === module) {
  runScenario({name:'ownership', setup:exerciseNative, exercise:handoff}).catch(() => { process.exitCode = 1; });
}

module.exports = { handoff };
