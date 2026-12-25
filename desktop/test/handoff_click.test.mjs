import assert from 'node:assert/strict';
import {once} from 'node:events';
import test from 'node:test';
import {fixtureServer} from '../browser-use/acceptance/packaged-handoff.cjs';

async function setup(t) {
  const outputSeen = Promise.withResolvers(), painted = Promise.withResolvers();
  const state = {phase:'returned', flow:'returned-click-output', clickRequests:0, agentClicks:0, snapshots:1,
    waitForAction() { outputSeen.resolve(); return painted.promise; }};
  const server = fixtureServer(state);
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => { server.closeAllConnections(); server.close(); });
  const post = (route, body) => fetch('http://127.0.0.1:' + server.address().port + route, {method:'POST',body});
  const reply = (call_id = 'returned-click', output = 'tool returned') => post('/v1/responses', JSON.stringify({
    tools:['browser_tabs','browser_snapshot','browser_click'].map(name => ({name})),
    input:[{type:'function_call_output',call_id,output}],
  }));
  return {reply, click:() => post('/agent-action'), state, outputSeen:outputSeen.promise, painted};
}

test('one page commit and one tool output precede the final snapshot in either order', async t => {
  for (const early of [true,false]) {
    const {reply, click, state, outputSeen, painted} = await setup(t);
    if (early) assert.equal((await click()).status, 204);
    const pending = reply();
    await Promise.race([outputSeen, pending.then(() => assert.fail('premature snapshot or error'))]);
    if (!early) assert.equal((await click()).status, 204);
    assert.notEqual(state.flow, 'final-snapshot-output');
    painted.resolve();
    assert.match(await (await pending).text(), /final-snapshot/);
    assert.equal(state.clickRequests, 1);
    assert.equal(state.agentClicks, 1);
    assert.equal(state.flow, 'final-snapshot-output');
    assert.equal((await reply('final-snapshot','AGENT ACTION COMPLETE')).status, 200);
    assert.equal(state.flow, 'complete');
  }
});

test('tool output alone, duplicate delivery, missing output or failed readback cannot pass', async t => {
  for (const mode of ['absent','duplicate','wrong-output','wrong-readback']) {
    const {reply, click, state, painted} = await setup(t);
    if (mode !== 'absent') assert.equal((await click()).status, 204);
    if (mode === 'duplicate') assert.equal((await click()).status, 409);
    painted.resolve();
    let result = await reply(mode === 'wrong-output' ? 'wrong' : 'returned-click');
    if (mode === 'wrong-readback') {
      assert.equal(result.status, 200);
      result = await reply('final-snapshot','MANUAL CHANGE COMPLETE');
    }
    assert.equal(result.status, 500, mode);
    assert.ok(state.serverError);
    assert.notEqual(state.flow, 'complete');
  }
});
