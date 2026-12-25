import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {controlTrace} from '../browser-use/acceptance/control-trace.cjs';
import {validateTrace, errors} from '../browser-use/acceptance/cross-session.cjs';

function example(automatic) {
  const windows = ['preview','computer',...(automatic ? ['computer'] : []),'textedit','textedit','preview','preview'];
  const firstB = automatic ? 3 : 2;
  return {
    windows: windows.map((kind,index) => ({
      kind, owner:index < firstB ? 'A' : 'B',
      generation: automatic && index === 2 ? 2 : index + 1,
      action: !automatic && index === 1 ? 'watch' : 'status',
      focused:false, replyAfterClose:0, created:10, shown:12, requested:1, replies:1, renderReady:13, closed:20, lastRequest:12, late:0,
    })),
    denials:['stale-window','browser_changed','browser_changed','browser_busy',...Array(4).fill('browser_changed')].map(reason=>({reason})),
  };
}

test('both watching modes distinguish current mounts from stale or unowned previews', () => {
  for (const automatic of [false,true]) {
    validateTrace(example(automatic),automatic);
    for (const mutate of [
      trace => trace.windows.at(-1).owner = 'A',
      trace => trace.windows.at(-1).generation = trace.windows.at(-2).generation,
      trace => trace.windows[1].late++,
      trace => trace.windows[1].replyAfterClose++,
      trace => trace.windows[1].focused = true,
      trace => trace.windows[1].renderReady = 21,
      trace => trace.windows[1].replies = 0,
      trace => trace.windows[1].lastRequest = 21,
      trace => trace.windows.push({...trace.windows[1]}),
      trace => trace.unattributedRequest = true,
      trace => trace.denials[0].reason = 'unexpected',
      trace => trace.denials.pop(),
    ]) {
      const trace = example(automatic);
      mutate(trace);
      assert.throws(()=>validateTrace(trace,automatic));
    }
  }
});

test('timeout and IPC failures cannot impersonate a stale grant or namespace conflict', () => {
  for (const reason of Object.values(errors)) {
    assert.doesNotMatch('Error invoking remote method: request timed out',reason);
    assert.doesNotMatch('IPC disconnected',reason);
  }
});

test('quiet evidence requires the first rendered page, four distinct ready targets and silence through detach', () => {
  const trace = example(false);
  trace.windows.splice(1);
  Object.assign(trace.windows[0], {action:'watch', firstRequest:11, firstReply:12, rejected:0, rejectAfterClose:0});
  trace.watchRequests = 1;
  trace.readyInB = ['textedit','textedit','preview','preview'].map((kind,i) => ({kind,generation:i+3}));
  const validate = row => validateTrace(row, false, {quietBatch:true});
  validate(trace);
  const rejected = structuredClone(trace);
  Object.assign(rejected.windows[0], {requested:2, rejected:1, rejectAfterClose:1});
  validate(rejected);
  for (const mutate of [
    r => r.windows.push({...r.windows[0]}), r => r.watchRequests++,
    r => r.windows[0].late++, r => r.windows[0].replyAfterClose++,
    r => delete r.windows[0].renderReady, r => delete r.windows[0].closed,
    r => r.windows[0].requested++, r => r.windows[0].rejectAfterClose++,
    r => r.windows[0].firstRequest = 14, r => r.readyInB[0].generation = 1,
    r => r.readyInB.pop(), r => r.readyInB[1].generation = 3,
    r => r.unattributedRequest = true, r => r.windows[0].action = 'status',
  ]) {
    const copy = structuredClone(trace);
    mutate(copy);
    assert.throws(() => validate(copy));
  }
});

test('native frame events belong to mounted helper processes, never the whole machine', async () => {
  const {captureCounts} = await import('../browser-use/acceptance/native-captures.cjs');
  const owners = new Map([[5,'computer'],[6,'textedit'],[7,'textedit']]);
  const event = (pid, kind, name) => ({pid,kind,name,ms:15});
  const events = [...owners].map(([pid,kind]) => event(pid,kind,'ready'));
  events.push(event(10,'computer','capture'));
  const read = () => captureCounts(owners, events);
  assert.deepEqual(read(), {computer:[],textedit:[]});
  events.push(event(5,'computer','capture'), event(6,'textedit','capture'));
  assert.deepEqual(read(), {computer:[15],textedit:[15]});
  events.shift();
  assert.equal(read(), null);
  events.push(event(5,'textedit','ready'));
  assert.equal(read(), null);
  assert.equal(captureCounts(new Map(), []), null);
});

test('single-window captures need exactly one owned computer and a complete log', async () => {
  const {captureCounts} = await import('../browser-use/acceptance/native-captures.cjs');
  const owners = new Map([[5,'computer']]);
  const events = [{pid:5,kind:'computer',name:'ready',ms:10}];
  const read = () => captureCounts(owners, events, 'single-window');
  assert.deepEqual(read(), {scope:'single-window', computer:[], textedit:null});
  assert.equal(captureCounts(owners, events), null);
  events.push({pid:55,kind:'computer',name:'capture',ms:12}, {pid:5,kind:'computer',name:'capture',ms:13});
  assert.deepEqual(read().computer, [13]);
  owners.set(6,'computer');
  assert.equal(read(), null);
  owners.delete(6);
  events.shift();
  assert.equal(read(), null);
  events.unshift({pid:5,kind:'textedit',name:'ready',ms:1});
  assert.equal(read(), null);
  assert.equal(captureCounts(owners, [], 'unknown'), null);
});

test('closing B keeps delayed and replaced directories separate from final sweep totals', t => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(),'cross-trace-'));
  t.after(() => fs.rmSync(root,{recursive:true,force:true}));
  const a = path.join(root,'keep'), b = path.join(root,'old');
  fs.mkdirSync(a);
  fs.mkdirSync(b);
  const receipt = {};
  let time = 0;
  const trace = controlTrace(receipt, () => time);
  trace.track(a,process.pid,'browser1');
  trace.track(b,process.pid,'textedit2');
  trace.track(b,process.pid,'textedit2');
  fs.rmdirSync(b);
  time = 10;
  assert.equal(trace.released([a,b]),false);
  assert.equal(receipt.directories[1].absent,10);
  time = 10000;
  trace.mark('timedOut');
  fs.renameSync(a,a+'.old');
  fs.symlinkSync(a+'.old',a,'dir');
  trace.mark('beforeSweep');
  assert.equal(trace.released([a]),false);
  assert.ok(fs.existsSync(a));
  fs.unlinkSync(a);
  time++;
  trace.mark('afterSweep');
  assert.equal(receipt.directories.length,2);
  assert.equal(receipt.directories[0].timedOut,'present');
  assert.equal(receipt.directories[0].beforeSweep,'replaced');
  assert.equal(receipt.directories[0].afterSweep,'absent');
  assert.equal(receipt.directories[0].absent,10001);
  assert.ok(!JSON.stringify(receipt).includes(root));
  assert.ok(!('pid' in receipt.directories[0]));
});
