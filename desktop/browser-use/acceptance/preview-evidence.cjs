'use strict';

const assert = require('node:assert/strict');
const { quietTraceOK } = require('./preview-observer.cjs');

function validateTrace(trace, automatic, {quietBatch = false, checkWatch = false} = {}) {
  if (quietBatch || checkWatch) {
    assert.ok(!automatic && !(quietBatch && checkWatch));
    assert.deepEqual(trace.readyInB.map(entry => entry.kind), ['textedit','textedit','preview','preview']);
    const ids = trace.readyInB.map(entry => entry.generation);
    assert.ok(ids.every(id => Number.isSafeInteger(id) && id > 0 && id !== trace.windows[0].generation));
    assert.equal(new Set(ids).size, 4);
    if (quietBatch) assert.ok(quietTraceOK(trace));
    else {
      assert.deepEqual(trace.windows.map(row => row.kind), ['preview','computer','textedit']);
      assert.equal(trace.watchRequests, 3);
      for (const [i, row] of trace.windows.entries()) {
        assert.equal(row.owner, i === 2 ? 'B' : 'A');
        assert.equal(row.action, 'watch');
        assert.ok(row.replies > 0 && row.renderReady <= row.closed && row.lastRequest <= row.closed);
        assert.ok(Number.isSafeInteger(row.rejected) && row.rejected >= 0);
        assert.ok(Number.isSafeInteger(row.replies) && row.requested === row.replies + row.rejected);
        assert.equal(row.focused, false);
        assert.equal(row.late, 0);
        assert.equal(row.replyAfterClose, 0);
      }
    }
  } else validateWatching(trace, automatic);
  assert.equal(trace.unattributedRequest, undefined);
  assert.deepEqual(trace.denials.map(d => d.reason), [
    'stale-window', 'browser_changed', 'browser_changed', 'browser_busy', ...Array(4).fill('browser_changed'),
  ]);
}

function validateWatching(trace, automatic) {
  assert.equal(trace.unattributedRequest, undefined);
  const a = automatic ? 3 : 2;
  const kinds = [
    'preview',
    'computer',
    ...(automatic ? ['computer'] : []),
    'textedit',
    'textedit',
    'preview',
    'preview',
  ];
  assert.deepEqual(
    trace.windows.map((w) => w.kind),
    kinds
  );
  const live = trace.windows;
  for (const [index, row] of live.entries()) {
    assert.equal(row.owner, index < a ? 'A' : 'B');
    assert.ok(Number.isSafeInteger(row.generation));
    assert.equal(row.late, 0);
    assert.equal(row.focused, false);
    assert.equal(row.replyAfterClose, 0);
    if (row.renderReady !== undefined) assert.ok(row.renderReady <= row.closed);
    assert.ok(row.closed >= row.created);
    if (row.requested) assert.ok(row.lastRequest <= row.closed);
  }
  // The two B documents are separate bindings, as are the two page mounts.
  assert.equal(new Set(live.slice(a).map((w) => w.generation)).size, 4);
  assert.equal(live[1].action === 'watch', !automatic);
  assert.ok(live[1].replies > 0 && live[1].shown !== undefined && live[1].renderReady !== undefined);
}
module.exports = { validateTrace };
