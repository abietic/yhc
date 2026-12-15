export const MAX_RENDERED_DIFF_ROWS = 240;
const ROW_HEIGHT = 20;
const DIFF_META = /^(diff --git |index |--- |\+\+\+ |@@ )/;

function lineKind(text) {
  if (text.startsWith('diff --git ')) return 'file';
  if (DIFF_META.test(text)) return 'meta';
  if (text.startsWith('+')) return 'add';
  if (text.startsWith('-')) return 'remove';
  return 'context';
}

function sourcePrefix(source) {
  return [
    `# ${source.workspace_label || 'Workspace'}`,
    `# ${source.base_ref || 'HEAD'} @ ${(source.head_ref || '').slice(0, 12)}`,
    `# ${source.diff_hash || ''}`,
  ];
}

function unifiedRows(source) {
  return String(source.diff || 'No tracked changes against HEAD.').split('\n').map((text) => ({
    kind: lineKind(text),
    text,
  }));
}

function splitRows(source) {
  const lines = String(source.diff || 'No tracked changes against HEAD.').split('\n');
  const rows = [];
  for (let index = 0; index < lines.length;) {
    const line = lines[index];
    if (DIFF_META.test(line) || (!line.startsWith('+') && !line.startsWith('-'))) {
      rows.push({ kind: lineKind(line), left: line, right: line });
      index += 1;
      continue;
    }
    const removed = [];
    const added = [];
    while (lines[index]?.startsWith('-') && !DIFF_META.test(lines[index])) removed.push(lines[index++]);
    while (lines[index]?.startsWith('+') && !DIFF_META.test(lines[index])) added.push(lines[index++]);
    const count = Math.max(removed.length, added.length);
    for (let offset = 0; offset < count; offset += 1) {
      rows.push({
        kind: removed[offset] && added[offset] ? 'change' : removed[offset] ? 'remove' : 'add',
        left: removed[offset] || '', right: added[offset] || '',
      });
    }
  }
  return rows;
}

export function reviewDiffRows(sources, mode = 'unified') {
  return (Array.isArray(sources) ? sources : []).flatMap((source) => {
    const prefix = sourcePrefix(source);
    if (mode === 'split') {
      return [
        ...prefix.map((text) => ({ kind: 'prefix', left: text, right: text })),
        ...splitRows(source),
      ];
    }
    return [...prefix.map((text) => ({ kind: 'prefix', text })), ...unifiedRows(source)];
  });
}

export function visibleDiffWindow(rows, scrollTop = 0, height = 0) {
  const visible = Math.ceil(Math.max(height, ROW_HEIGHT) / ROW_HEIGHT);
  const count = Math.min(MAX_RENDERED_DIFF_ROWS, Math.max(visible + 40, 80));
  const start = Math.max(0, Math.floor(Math.max(scrollTop, 0) / ROW_HEIGHT) - 20);
  const end = Math.min(rows.length, start + count);
  return { rows: rows.slice(start, end), start, end, total: rows.length };
}

function rowElement(ownerDocument, row, split) {
  const element = ownerDocument.createElement('div');
  element.className = `review-diff-row ${row.kind}`;
  if (split) {
    const left = ownerDocument.createElement('span');
    const right = ownerDocument.createElement('span');
    left.className = 'review-diff-cell before';
    right.className = 'review-diff-cell after';
    left.textContent = row.left;
    right.textContent = row.right;
    element.append(left, right);
  } else {
    element.textContent = row.text;
  }
  return element;
}

export function createReviewDiffView({ root, unified, split }) {
  let mode = 'unified';
  let rows = [];
  let sources = [];
  let lastStart = -1;
  let lastEnd = -1;
  const ownerDocument = root.ownerDocument;

  function updateButtons() {
    unified.setAttribute('aria-pressed', String(mode === 'unified'));
    split.setAttribute('aria-pressed', String(mode === 'split'));
  }

  function paint(force = false) {
    const window = visibleDiffWindow(rows, root.scrollTop, root.clientHeight);
    if (!force && window.start === lastStart && window.end === lastEnd) return;
    lastStart = window.start;
    lastEnd = window.end;
    const before = ownerDocument.createElement('div');
    const content = ownerDocument.createElement('div');
    const after = ownerDocument.createElement('div');
    before.className = 'review-diff-spacer';
    after.className = 'review-diff-spacer';
    before.style.height = `${window.start * ROW_HEIGHT}px`;
    after.style.height = `${(window.total - window.end) * ROW_HEIGHT}px`;
    content.className = mode === 'split' ? 'review-diff-split' : 'review-diff-unified';
    content.append(...window.rows.map((row) => rowElement(ownerDocument, row, mode === 'split')));
    root.replaceChildren(before, content, after);
  }

  function setMode(next) {
    if (next !== 'unified' && next !== 'split') return;
    mode = next;
    rows = reviewDiffRows(sources, mode);
    root.scrollTop = 0;
    updateButtons();
    paint(true);
  }

  unified.addEventListener('click', () => setMode('unified'));
  split.addEventListener('click', () => setMode('split'));
  root.addEventListener('scroll', () => paint(), { passive: true });
  if (typeof ResizeObserver !== 'undefined') new ResizeObserver(() => paint()).observe(root);
  updateButtons();
  return {
    render(nextSources) {
      if (nextSources === sources) return;
      sources = Array.isArray(nextSources) ? nextSources : [];
      rows = reviewDiffRows(sources, mode);
      root.scrollTop = 0;
      paint(true);
    },
    clear() {
      rows = [];
      sources = [];
      lastStart = -1;
      lastEnd = -1;
      root.replaceChildren();
    },
  };
}
