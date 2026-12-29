import assert from 'node:assert/strict';
import test from 'node:test';
import {mountDraftSelection} from '../../internal/webui/assets/draft_selection.mjs';

function client() {
  const doc = new EventTarget(), input = new EventTarget();
  const sessions = {a:{live:true,draft:'a中文🙂g'}, b:{live:true,draft:'second'}};
  input.ownerDocument = doc;
  input.setSelectionRange = (start,end,direction = 'none') => {
    Object.assign(input,{selectionStart:start,selectionEnd:end,selectionDirection:direction});
  };
  const sync = mountDraftSelection(input);
  function show(id,enabled = true,loads) {
    sync(sessions,id,enabled,loads);
    if (input.value !== sessions[id]?.draft) input.setSelectionRange(0,0);
    input.value = sessions[id]?.draft;
    input.disabled = !enabled;
  }
  function focus(kind = 'tab') {
    if (kind === 'tab') doc.dispatchEvent(Object.assign(new Event('keydown'),{key:'Tab'}));
    if (kind === 'mouse') doc.dispatchEvent(new Event('pointerdown'));
    doc.dispatchEvent(Object.defineProperty(new Event('focusin'),'target',{value:input}));
  }
  const range = () => [input.selectionStart,input.selectionEnd,input.selectionDirection];
  show('a');
  focus('mouse');
  input.setSelectionRange(1,5,'backward');
  return {show,focus,range,sessions,input};
}

test('keyboard return restores the client’s UTF-16 range once, only on entry', () => {
  const c = client();
  c.show('b');
  c.focus();
  c.input.setSelectionRange(2,2,'forward');
  c.show('a');
  c.show('a');
  assert.deepEqual(c.range(),[0,0,'none']);
  c.show('b');
  c.focus();
  assert.deepEqual(c.range(),[2,2,'forward']);
  c.show('a');
  c.focus();
  assert.deepEqual(c.range(),[1,5,'backward']);
  c.input.setSelectionRange(3,3);
  c.focus();
  assert.deepEqual(c.range(),[3,3,'none']);
});

test('equal drafts, mouse and script focus never import another session or client position', () => {
  for (const kind of ['mouse','script']) {
    const c = client();
    c.sessions.b.draft = c.sessions.a.draft;
    c.show('b');
    c.focus();
    assert.deepEqual(c.range(),[0,0,'none']);
    c.show('a');
    c.input.setSelectionRange(3,3);
    c.focus(kind);
    c.focus();
    assert.deepEqual(c.range(),[3,3,'none']);
  }
});

test('invalidate old ranges on changed drafts, close, composition, permissions and disabled input', () => {
  for (const why of ['changed','closed','composing','permission','disabled','composition-on-return']) {
    const c = client();
    const original = c.sessions.a;
    if (why === 'composing') c.input.dispatchEvent(new Event('compositionstart'));
    c.show('b');
    if (why === 'closed') delete c.sessions.a;
    if (why === 'changed') c.sessions.a = {...original,draft:'different'};
    if (why === 'permission') c.sessions.a = {...original,interactions:[{kind:'permission'}]};
    c.show('b');
    c.sessions.a = original;
    if (why === 'disabled') c.show('a',false);
    c.show('a');
    if (why === 'composition-on-return') c.input.dispatchEvent(new Event('compositionstart'));
    c.focus();
    assert.deepEqual(c.range(),[0,0,'none'],why);
  }
});

test('returning to a saved draft keeps its position across a pending history read', () => {
  for (const leaveDuringRead of [true,false]) {
    const c = client();
    const a = c.sessions.a;
    Object.assign(a,{live:false,durable:true,resumable:true,status:'saved'});
    const loads = new Set(['a']);
    if (leaveDuringRead) {
      a.status = 'restoring';
      c.show('a',false,loads);
    }
    c.show('b',true,loads);
    c.focus();
    c.input.setSelectionRange(2,2);
    c.show('a',true,loads);
    a.status = 'restoring';
    c.show('a',false,loads);
    c.show('a',false,loads);
    a.status = 'saved';
    c.show('a');
    assert.deepEqual(c.range(),[0,0,'none']);
    c.focus();
    assert.deepEqual(c.range(),[1,5,'backward']);
  }
});

test('a pending read cannot preserve an invalid or unrelated selection', () => {
  for (const reason of ['other','disabled','live','attach','permission','changed','read-only','composing']) {
    const c = client();
    const a = c.sessions.a;
    Object.assign(a,{live:false,durable:true,resumable:true,status:'saved'});
    if (reason === 'composing') c.input.dispatchEvent(new Event('compositionstart'));
    c.show('b');
    const pending = {...a,status:'restoring'};
    if (reason === 'live') pending.live = true;
    if (reason === 'attach') pending.activation = 'attaching';
    if (reason === 'permission') pending.interactions = [{kind:'permission'}];
    if (reason === 'changed') pending.draft = 'changed';
    if (reason === 'read-only') pending.resumable = false;
    c.sessions.a = pending;
    c.show('a',false,reason === 'disabled' ? null : new Set([reason === 'other' ? 'b' : 'a']));
    c.sessions.a = a;
    c.show('a');
    c.focus();
    assert.deepEqual(c.range(),[0,0,'none'],reason);
  }
});
