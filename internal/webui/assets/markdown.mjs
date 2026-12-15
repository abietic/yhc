import { marked } from './vendor/marked.esm.js';
import { writeClipboard } from './transport.mjs';

let richBlocks;
function enhanceRichBlocks() {
  richBlocks ??= import('./rich/blocks.mjs').then(module => module.registerCodeBlocks({writeClipboard})).catch(() => {
    richBlocks = undefined;
  });
}

// Parse math before Markdown interprets backslashes or emphasis inside TeX.
marked.use({extensions: [{
  name: 'workbenchMath', level: 'inline',
  start(src) { return src.indexOf('$'); },
  tokenizer(src) {
    const display = /^\$\$([\s\S]+?)\$\$/.exec(src);
    const match = display || /^\$(?![\s$])((?:\\.|[^$\\\n])+?)(?<!\s)\$(?!\d)/.exec(src);
    if (match) return {type: 'workbenchMath', raw: match[0], text: match[1], display: !!display};
  },
}]});

export const MAX_ASSISTANT_MARKDOWN_LENGTH = 262_144;

const text = (value) => ({ kind: 'text', text: String(value || '') });
const element = (tag, children = [], className, attrs) => ({
  kind: 'element',
  tag,
  ...(className ? { className } : {}),
  ...(attrs ? { attrs } : {}),
  children,
});
const literal = (source) => ({ mode: 'literal', children: [text(source)] });

function literalToken(token) {
  return text(token?.raw || token?.text || '');
}

function safeHTTPURL(value) {
  const raw = String(value || '');
  if (!raw || /[\u0000-\u001f\u007f]/u.test(raw)) return '';
  try {
    const url = new URL(raw);
    if (!['http:', 'https:'].includes(url.protocol)) return '';
    if (url.username || url.password) return '';
    return url.href;
  } catch {
    return '';
  }
}

function inline(tokens) {
  const children = [];
  for (const token of tokens || []) {
    switch (token.type) {
      case 'text':
      case 'escape':
        children.push(text(token.text));
        break;
      case 'strong':
        children.push(element('strong', inline(token.tokens)));
        break;
      case 'em':
        children.push(element('em', inline(token.tokens)));
        break;
      case 'del':
        children.push(element('del', inline(token.tokens)));
        break;
      case 'workbenchMath':
        children.push(element('yhc-math', [text(token.raw)], undefined, {formula:token.text, display:token.display}));
        break;
      case 'codespan':
        children.push(element('code', [text(token.text)]));
        break;
      case 'br':
        children.push(element('br'));
        break;
      case 'link': {
        const label = inline(token.tokens);
        const href = safeHTTPURL(token.href);
        if (href) children.push(element('a', label, undefined, { href }));
        else children.push(...label);
        break;
      }
      case 'image':
        if (/^data:image\/(?:png|jpeg|gif|webp);base64,[A-Za-z0-9+/]+=*$/i.test(token.href)) {
          children.push(element('yhc-image', [], undefined, { src: token.href, alt: token.text || 'Image' }));
        } else {
          children.push(element('span', [text(`Image: ${token.text || ''}`)], 'markdown-image-reference'));
        }
        break;
      default:
        children.push(literalToken(token));
    }
  }
  return children;
}

function tableCell(cell, tag) {
  return element(tag, inline(cell.tokens));
}

function listItem(item) {
  const children = [];
  if (item.task) {
    children.push(element('input', [], undefined, {
      type: 'checkbox',
      disabled: true,
      checked: Boolean(item.checked),
    }));
  }
  for (const child of block(item.tokens)) {
    if (!item.loose && child.tag === 'p') children.push(...child.children);
    else children.push(child);
  }
  return element('li', children);
}

function block(tokens) {
  const children = [];
  for (const token of tokens || []) {
    switch (token.type) {
      case 'space':
      case 'checkbox':
        break;
      case 'paragraph':
        children.push(element('p', inline(token.tokens)));
        break;
      case 'text':
        children.push(element('p', inline(token.tokens || [token])));
        break;
      case 'heading':
        children.push(element(`h${Math.min(6, Math.max(1, (token.depth || 1) + 1))}`, inline(token.tokens)));
        break;
      case 'hr':
        children.push(element('hr'));
        break;
      case 'blockquote':
        children.push(element('blockquote', block(token.tokens)));
        break;
      case 'list': {
        const attrs = token.ordered && Number.isInteger(token.start) && token.start > 1
          ? { start: String(token.start) }
          : undefined;
        children.push(element(token.ordered ? 'ol' : 'ul', token.items.map(listItem), undefined, attrs));
        break;
      }
      case 'list_item':
        children.push(listItem(token));
        break;
      case 'code': {
        const [language = '', label = ''] = (token.lang || '').trim().split(/\s+/, 2);
        const attrs = token.lang || /^ {0,3}(`{3,}|~{3,})/.test(token.raw)
          ? {language: language.toLowerCase(), label: label.slice(0, 160)}
          : undefined;
        children.push(element('pre', [element('code', [text(token.text)])], undefined, attrs));
        break;
      }
      case 'table': {
        const header = element('thead', [element('tr', token.header.map((cell) => tableCell(cell, 'th')))]);
        const body = element('tbody', token.rows.map((row) => element('tr', row.map((cell) => tableCell(cell, 'td')))));
        children.push(element('div', [element('table', [header, body])], 'markdown-table-wrap'));
        break;
      }
      default:
        children.push(literalToken(token));
    }
  }
  return children;
}

export function projectAssistantMarkdown(source) {
  const input = String(source);
  if (input.length > MAX_ASSISTANT_MARKDOWN_LENGTH) return literal(input);
  try {
    return { mode: 'markdown', children: block(marked.lexer(input)) };
  } catch {
    return literal(input);
  }
}

const DOM_TAGS = new Set([
  'a', 'blockquote', 'br', 'code', 'del', 'div', 'em', 'h1', 'h2', 'h3', 'h4',
  'h5', 'h6', 'hr', 'input', 'li', 'ol', 'p', 'pre', 'span', 'strong', 'table',
  'tbody', 'td', 'th', 'thead', 'tr', 'ul',
]);

function renderNode(ownerDocument, node) {
  if (node.kind === 'text') return ownerDocument.createTextNode(node.text);
  if (node.tag === 'yhc-image') {
    const button = ownerDocument.createElement('button');
    button.type = 'button';
    button.className = 'rich-image-card';
    button.setAttribute('aria-label', 'Preview ' + node.attrs.alt);
    const image = ownerDocument.createElement('img');
    image.loading = 'lazy';
    image.alt = node.attrs.alt;
    image.src = node.attrs.src;
    button.append(image);
    button.addEventListener('click', () => {
      const dialog = ownerDocument.createElement('dialog');
      dialog.className = 'rich-image-dialog';
      dialog.setAttribute('aria-label', node.attrs.alt);
      const close = ownerDocument.createElement('button');
      close.type = 'button';
      close.textContent = 'Close preview';
      close.addEventListener('click', () => dialog.close());
      dialog.addEventListener('close', () => { dialog.remove(); button.focus(); }, {once: true});
      dialog.append(close, image.cloneNode());
      ownerDocument.body.append(dialog);
      dialog.showModal();
    });
    return button;
  }
  if (node.tag === 'yhc-math') {
    const value = ownerDocument.createElement(node.tag);
    value.setAttribute('data-formula', node.attrs.formula);
    if (node.attrs.display) value.setAttribute('data-display', '');
    value.append(ownerDocument.createTextNode(node.children[0].text));
    enhanceRichBlocks();
    return value;
  }
  if (!DOM_TAGS.has(node.tag)) return ownerDocument.createTextNode('');
  const value = ownerDocument.createElement(node.tag);
  if (node.className === 'markdown-table-wrap' || node.className === 'markdown-image-reference') {
    value.className = node.className;
  }
  if (node.tag === 'a') {
    const href = safeHTTPURL(node.attrs?.href);
    if (href) {
      value.href = href;
      value.target = '_blank';
      value.rel = 'noopener noreferrer';
    }
  } else if (node.tag === 'ol' && /^[1-9]\d*$/.test(node.attrs?.start || '')) {
    value.start = Number(node.attrs.start);
  } else if (node.tag === 'input') {
    value.type = 'checkbox';
    value.disabled = true;
    value.checked = Boolean(node.attrs?.checked);
  }
  value.append(...node.children.map((child) => renderNode(ownerDocument, child)));
  if (node.tag === 'pre' && node.attrs) {
    const wrapper = ownerDocument.createElement('yhc-code-block');
    wrapper.setAttribute('data-language', node.attrs.language);
    if (node.attrs.label) wrapper.setAttribute('data-label', node.attrs.label);
    wrapper.append(value);
    enhanceRichBlocks();
    return wrapper;
  }
  return value;
}

const streamingBlocks = new WeakMap();

// Top-level blank-line-separated paragraphs, headings and fenced code are
// stable once a later block starts. A reference definition may change an
// earlier link, so documents with '[' always take the full-lexer path.
function streamProjection(input, previous) {
  const eligible = !/[\r\[]/.test(input);
  const reuse = eligible && previous && input.startsWith(previous.input);
  let offset = reuse ? previous.offset : 0;
  const frozen = reuse ? previous.frozen.slice() : [];
  const tokens = marked.lexer(input.slice(offset));
  const children = frozen.slice();
  let canFreeze = eligible;
  for (const token of tokens) {
    const projected = block([token]);
    children.push(...projected);
    if (!canFreeze) continue;
    const end = offset + token.raw.length;
    if (token.type === 'space' || (
      ['paragraph', 'heading', 'code'].includes(token.type) && end < input.length &&
      /\n\n/.test(input.slice(Math.max(0, end - 1), end + 2)) &&
      (token.type !== 'code' || /^ {0,3}(`{3,}|~{3,})/.test(token.raw))
    )) {
      offset = end;
      frozen.push(...projected);
    } else canFreeze = false;
  }
  return {input, offset, frozen, children};
}

export function renderMessageContent(ownerDocument, role, source, existing) {
  const content = existing || ownerDocument.createElement('div');
  const input = String(source);
  if (role === 'assistant' && input.length <= MAX_ASSISTANT_MARKDOWN_LENGTH) {
    try {
      const last = streamingBlocks.get(content);
      const next = streamProjection(input, last);
      let boundary = 0;
      if (last) {
        while (boundary < last.children.length && boundary < next.children.length &&
          (last.children[boundary] === next.children[boundary] ||
           JSON.stringify(last.children[boundary]) === JSON.stringify(next.children[boundary]))) boundary++;
      }
      content.className = 'message-content markdown-body';
      const nodes = Array.from(content.childNodes || content.children || []);
      for (const node of nodes.slice(boundary)) content.removeChild(node);
      content.append(...next.children.slice(boundary).map(node => renderNode(ownerDocument, node)));
      streamingBlocks.set(content, next);
      return content;
    } catch { /* Preserve the message verbatim if parsing fails. */ }
  }
  streamingBlocks.delete(content);
  content.className = 'message-content';
  content.textContent = input;
  return content;
}
