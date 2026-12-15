import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

import {
  MAX_RENDERED_DIFF_ROWS,
  reviewDiffRows,
  visibleDiffWindow,
} from '../../internal/webui/assets/review_diff.mjs';

const source = {
  id: 'worktree',
  workspace_label: 'demo',
  base_ref: 'HEAD',
  head_ref: '0123456789abcdef',
  diff_hash: 'sha256:abc',
  diff: [
    'diff --git a/a.go b/a.go',
    '--- a/a.go',
    '+++ b/a.go',
    '@@ -1 +1 @@',
    '-old',
    '+new',
    ' same',
  ].join('\n'),
};

test('review rows retain source prefixes and paint unified additions and deletions', () => {
  const rows = reviewDiffRows([source], 'unified');
  assert.deepEqual(rows.slice(0, 3).map((row) => row.text), [
    '# demo', '# HEAD @ 0123456789ab', '# sha256:abc',
  ]);
  assert.deepEqual(rows.slice(-3).map((row) => [row.kind, row.text]), [
    ['remove', '-old'], ['add', '+new'], ['context', ' same'],
  ]);
  assert.equal(rows[3].kind, 'file');
});

test('split rows put removed and added lines into independent readable columns', () => {
  const rows = reviewDiffRows([source], 'split');
  const change = rows.find((row) => row.left === '-old');
  assert.deepEqual(change, { kind: 'change', left: '-old', right: '+new' });
  assert.ok(rows.some((row) => row.left === ' same' && row.right === ' same'));
});

test('large diffs render a bounded window without losing their scroll range', () => {
  const rows = reviewDiffRows([{ ...source, diff: Array.from({ length: 10_000 }, (_, index) => `+${index}`).join('\n') }], 'unified');
  const window = visibleDiffWindow(rows, 80_000, 300);
  assert.ok(window.rows.length <= MAX_RENDERED_DIFF_ROWS);
  assert.ok(window.start > 0);
  assert.ok(window.end < rows.length);
  assert.equal(window.total, rows.length);
});

test('review inspector keeps its static module route and read-only controls', async () => {
  const [app, html, css, server] = await Promise.all([
    readFile(new URL('../../internal/webui/assets/app.mjs', import.meta.url), 'utf8'),
    readFile(new URL('../../internal/webui/assets/index.html', import.meta.url), 'utf8'),
    readFile(new URL('../../internal/webui/assets/styles.css', import.meta.url), 'utf8'),
    readFile(new URL('../../server/appserver/server.go', import.meta.url), 'utf8'),
  ]);
  assert.match(app, /createReviewDiffView/);
  assert.match(html, /id="review-diff"[^>]*aria-label="Read-only tracked diff"/);
  assert.match(html, /id="review-unified"/);
  assert.match(html, /id="review-split"/);
  assert.match(css, /\.review-diff-row\.add/);
  assert.match(css, /\.review-diff-row\.remove/);
  assert.match(server, /"\/review_diff\.mjs":\s+"assets\/review_diff\.mjs"/);
});
