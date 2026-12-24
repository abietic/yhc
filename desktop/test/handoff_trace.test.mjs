import assert from 'node:assert/strict';
import test from 'node:test';
import {setImmediate as next} from 'node:timers/promises';
import {observeReplies} from '../browser-use/acceptance/handoff-trace.cjs';

test('handoff trace does not retry, expose the target, or count another viewer', async () => {
  const sender = {getURL:() => 'file:///floating-preview/index.html'};
  const reply = {kind:'chrome', page:'/second', session:'private', epoch:0, document:7, jpeg:'sensitive'};
  const rejected = new Error('test rejection');
  let calls = 0;
  const original = async (_event, value) => {
    calls++;
    if (value === rejected) throw rejected;
    return value;
  };
  const handlers = new Map([['preview:frame',original]]);
  const sample = {crop:() => ({toBitmap:() => [3,2,1,255]})};
  observeReplies({ipcMain:{_invokeHandlers:handlers},nativeImage:{createFromBuffer:() => sample},
    BrowserWindow:{getAllWindows:() => [{webContents:sender}]}}, {start:Date.now()});
  const request = handlers.get('preview:frame');
  assert.equal(await request({sender:{}},reply),reply);
  assert.equal(await request({sender},reply),reply);
  await request({sender},{...reply,epoch:2});
  await request({sender},{...reply,page:'/first'});
  await assert.rejects(request({sender},rejected),error => error === rejected);
  await request({sender},{...reply,session:'different'});
  await next();
  const rows = globalThis.finishHandoffReplies();
  assert.equal(handlers.get('preview:frame'),original);
  assert.equal(calls,6);
  assert.equal(rows.length,5);
  assert.equal(rows[0].previewEpoch,0);
  assert.equal(rows[4].sameViewer,false);
  assert.deepEqual(rows[0].rgb,[1,2,3]);
  assert.equal(rows[1].sameViewer,false);
  assert.equal(rows[2].second,false);
  assert.ok(rows[3].rejected >= rows[3].request);
  assert.ok(rows.slice(1).every(row => !row.rgb));
  assert.doesNotMatch(JSON.stringify(rows),/private|sensitive/);
});
