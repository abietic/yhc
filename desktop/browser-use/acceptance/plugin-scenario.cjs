'use strict';

const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { until } = require('./packaged-cleanup.cjs');
const { call, message } = require('./packaged-handoff.cjs');
const { field, native, output, probeTurn, transfer, web, windowResult } = require('./scripted-targets.cjs');

function checkProbe(reply, op, count, catalog) {
  assert.equal(reply.op, op);
  assert.ok(!reply.rejected && reply.builtin);
  assert.equal(reply.turns, count);
  for (const name of ['catalog-status','catalog-check','tool']) {
    assert.equal(reply[name], catalog ? 'ready' : 'absent');
  }
  for (const name of ['registered','unregistered']) assert.equal(reply[name], Number(catalog));
}

async function observe(ctx, prefix, checkTools) {
  const verify = ctx.script([
    request => {
      checkTools(request);
      return call(web+'observe', prefix+'page');
    },
    request => {
      assert.ok(JSON.stringify(output(request, prefix+'page')).includes(ctx.number));
      return call(native+'observe', prefix+'window');
    },
    request => {
      field(windowResult(request, prefix+'window'));
      return message('Observed both targets.');
    },
  ]);
  const approvals = await probeTurn(ctx, '观察共享网页和授权窗口，不要修改。', [web+'observe', native+'observe']);
  verify();
  assert.equal(approvals, 2);
  assert.equal(ctx.readField().changes, 0);
  return approvals;
}

async function exercise(ctx, project) {
  const { main, root, sessionID, receipt, phase, signal } = ctx;
  const id = createHash('sha256').update(sessionID).digest('hex').slice(0,16);
  const base = path.join(root, 'plugin-' + id);
  const status = () => main.evaluate(async session => {
    const browser = await window.yhcDesktop.browserUse('status', session);
    const windowTarget = await window.yhcDesktop.chatComputer('status', session);
    return [browser.id, windowTarget.id, browser.state, windowTarget.state];
  }, sessionID);
  const first = await status();
  assert.ok(first[0] && first[1] && first[0] !== first[1]);
  const order = ['fixture.turns', 'example.catalog-status'];
  if (receipt.index === 2) order.reverse();
  const report = receipt.plugins = {phases:[]};
  let turns = true, catalog = true, count = 0;
  for (const [index, op] of ['check', ...order, 'check'].entries()) {
    const step = {op};
    report.phases.push(step);
    phase('probe-' + index);
    // Only at turn boundaries. Each revoke requests two calls in the private host.
    fs.writeFileSync(base+'.new', op, {flag:'wx', mode:0o600});
    fs.renameSync(base+'.new', base+'.req');
    await until(() => fs.existsSync(base+'.res'), 'host probe', signal, 25000);
    const reply = step.probe = JSON.parse(fs.readFileSync(base+'.res', 'utf8'));
    fs.unlinkSync(base+'.res');
    if (op === 'fixture.turns') turns = false;
    if (op === 'example.catalog-status') catalog = false;
    checkProbe(reply, op, count, catalog);
    if (op === 'check') {
      if (project) {
        for (const key of ['passed','abortedBeforeCommit','closedAfterFailure','rollbackRejected',
          'retryOnce','providerRetained','childExit','switchAndClose','cold','liveRetryOnce']) {
          assert.equal(reply.projects?.[key], true);
        }
      } else assert.equal(reply.projects, undefined);
    }
    const checkTools = request => {
      const names = request.tools.map(t => t.name);
      step.projected = ['CatalogStatus', web+'observe', native+'observe', native+'type_text'].map(n => names.includes(n));
      assert.deepEqual(step.projected, [catalog,true,true,true]);
    };
    if (index < 2) {
      phase('observe-' + index);
      step.approvals = await observe(ctx, 'step'+index+'-', checkTools);
    } else if (index === 2) {
      phase('transfer-after-revocation');
      await transfer(ctx, checkTools);
    }
    count += Number(turns);
    assert.deepEqual(await status(), first);
    step.sameMounts = true;
  }
  report.passed = true;
}

module.exports = { checkProbe, exercise };
