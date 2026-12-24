// Run in the shared workbench page with its production CSP and stylesheet.
// The caller installs a securitypolicyviolation listener before navigation.
export async function inspectRichText(theme) {
  // Host appearance controls matchMedia. The workbench palette follows settings.
  const {applyAppearance} = await import('./settings_view.mjs');
  applyAppearance({fields:{theme:{effective_value:theme}}});
  const {renderMessageContent} = await import('./markdown.mjs');
  const source = [
    '```mermaid', 'flowchart TD', 'A[Request] --> B[Reply]', '```', '',
    '```mermaid', 'sequenceDiagram', 'Client->>Server: Ping', '```', '',
    '```mermaid', 'pie', 'title Example', '"A": 1', '```', '',
    '```js', ...Array.from({length: 35}, (_, i) => 'const n' + i + ' = ' + i + ';'), '```', '',
    '$x^2$', '', 'Selection receipt.', '', 'Tail.',
  ].join('\n');
  const content = renderMessageContent(document, 'assistant', source);
  // Use a visible, scrollable surface even when the home page owns the timeline.
  const stage = document.createElement('dialog');
  stage.style.width = 'min(660px, 90vw)';
  stage.style.maxHeight = '85vh';
  stage.style.overflow = 'auto';
  stage.append(content);
  document.body.append(stage);
  stage.showModal();
  try {
    const deadline = performance.now() + 15000;
    while (performance.now() < deadline && !(content.querySelectorAll('.rich-diagram:not([hidden]) > svg[role="img"]').length === 2 &&
      content.querySelector('.katex') && content.querySelector('[data-language="js"] code span'))) {
      await new Promise(resolve => setTimeout(resolve, 50));
    }
    await document.fonts.ready;
    const drawings = [];
    for (const svg of content.querySelectorAll('.rich-diagram svg')) {
      svg.scrollIntoView({block:'center'});
      await new Promise(resolve => requestAnimationFrame(resolve));
      const edge = svg.querySelector('.edge,.message line');
      const labels = [...svg.querySelectorAll('text')].map(label => ({value:label.textContent, width:label.getBBox().width}));
      const color = edge && getComputedStyle(edge).stroke;
      let inViewport = false;
      if (edge && edge.getTotalLength() > 0) {
        const point = edge.getPointAtLength(edge.getTotalLength() / 2).matrixTransform(edge.getScreenCTM());
        const hit = document.elementFromPoint(point.x, point.y);
        inViewport = !!hit && svg.contains(hit);
      }
      drawings.push({
        inViewport, name: svg.getAttribute('aria-label'), labels, color,
        edgePainted: inViewport && !!edge && !!color && color !== 'none' && color !== 'transparent' && edge.getTotalLength() > 0 && parseFloat(getComputedStyle(edge).strokeWidth) > 0,
        viewBox: svg.viewBox.baseVal.width, sanitized: !svg.querySelector('style, [style], foreignObject, a, image'),
        labelColor: getComputedStyle(svg.querySelector('text')).fill, background: getComputedStyle(svg.parentNode).backgroundColor,
      });
    }
    const block = content.querySelector('[data-language="js"]');
    const fold = block?.querySelector('.rich-expand');
    const folded = block?.querySelector('.rich-block code')?.textContent.split('\n').length === 16;
    if (fold) fold.click();
    await new Promise(resolve => setTimeout(resolve, 40));
    const expanded = block?.querySelector('.rich-block code')?.textContent.includes('const n34 = 34;') === true;
    const fallback = content.querySelectorAll('[data-language="mermaid"]')[2]?.querySelector('.rich-block code')?.textContent.includes('pie') === true;
    const math = !!content.querySelector('.katex .mord') && [...document.fonts].some(f => f.family.startsWith('KaTeX_') && f.status === 'loaded');
    const colored = new Set([...block.querySelectorAll('code span')].map(el => getComputedStyle(el).color)).size;
    const tailwind = getComputedStyle(block.querySelector('header')).display === 'flex';
    const selectionNode = [...content.querySelectorAll('p')].find(p => p.textContent === 'Selection receipt.').firstChild;
    const selection = getSelection();
    const range = document.createRange();
    range.selectNodeContents(selectionNode);
    selection.removeAllRanges();
    selection.addRange(range);
    const timings = [];
    let stream = source;
    for (let n = 0; n < 24; n++) {
      stream += ' delta';
      const start = performance.now();
      renderMessageContent(document, 'assistant', stream, content);
      timings.push(performance.now() - start);
    }
    timings.sort((a, b) => a-b);
    const selectionStable = selection.toString() === 'Selection receipt.' && selection.anchorNode === selectionNode &&
      content.querySelector('[data-language="js"]') === block;
    const streamPaintP95Ms = timings[Math.floor(timings.length * 0.95)];
    // Exercise the production timeline with a reproducible long, local conversation.
    const timeline = document.createElement('div');
    timeline.className = 'timeline';
    timeline.style.height = '55vh';
    stage.replaceChildren(timeline);
    const {createTimelineRenderer} = await import('./timeline_view.mjs');
    const renderCard = m => {
      const node = renderMessageContent(document, m.role, m.content);
      node.classList.add('message');
      node.dataset.sample = m.id || 'stream';
      return node;
    };
    const updateCard = (node, m) => renderMessageContent(document, m.role, m.content, node);
    const view = createTimelineRenderer(timeline, renderCard, updateCard);
    const messages = Array.from({length: 204}, (_, index) => ({
      id: 'sample-' + index, role: index % 2 ? 'assistant' : 'user', turnID: 'turn-' + (index >> 1),
      toolCalls: [], content: index % 16 === 1 ? '```js\nconst value = 42;\n```' :
        index % 16 === 3 ? '| A | B |\n|---|---|\n| 1 | 2 |' : 'History message ' + index,
    }));
    messages.push({id:'', role:'assistant', turnID:'stream', toolCalls:[], content:'Stable text.\n\nTail.'});
    view.render('fixture', messages);
    const deadlineTail = performance.now() + 4000;
    let last;
    while (!last && performance.now() < deadlineTail) {
      timeline.scrollTop = timeline.scrollHeight;
      await new Promise(resolve => requestAnimationFrame(resolve));
      last = timeline.querySelector('[data-sample="stream"]');
    }
    if (!last) throw new Error('Long transcript tail unreachable');
    const selected = last.querySelector('p').firstChild;
    const liveRange = document.createRange();
    liveRange.selectNodeContents(selected);
    selection.removeAllRanges(); selection.addRange(liveRange);
    const frameTimes = [], paintTimes = [];
    let previousFrame;
    for (let i = 0; i < 26; i++) {
      const now = await new Promise(resolve => requestAnimationFrame(resolve));
      if (i > 1) frameTimes.push(now-previousFrame);
      previousFrame = now;
      const start = performance.now();
      messages[messages.length-1] = {...messages.at(-1), content:messages.at(-1).content + ' more'};
      view.render('fixture', messages);
      paintTimes.push(performance.now()-start);
    }
    const p95 = a => a.sort((x,y) => x-y)[Math.floor(a.length*0.95)];
    const longSession = {messages:messages.length, mounted:timeline.querySelectorAll('.message').length, selectionStable:selection.anchorNode === selected &&
      selection.toString() === 'Stable text.' && timeline.querySelector('[data-sample="stream"]') === last,
      frameP95Ms:p95(frameTimes), mainThreadUpdateP95Ms:p95(paintTimes)};
    const passed = longSession.messages === 205 && longSession.mounted < 80 && longSession.selectionStable && selectionStable && drawings.length === 2 && drawings.every(d => d.edgePainted && d.viewBox > 0 && d.sanitized && d.labels.every(l => l.width > 0)) &&
      folded && expanded && fallback && math && colored >= 2 && tailwind;
    return {passed, selectionStable, streamPaintP95Ms, longSession, drawings, folded, expanded, fallback, math, colored, tailwind, dpr: devicePixelRatio,
      appliedTheme:document.documentElement.dataset.theme, dark:matchMedia('(prefers-color-scheme: dark)').matches};
  } finally { stage.close(); stage.remove(); }
}

export function themePairPassed([light, dark]) {
  if (light?.theme !== 'light' || light.dark !== false || light.appliedTheme !== 'daybreak' ||
      dark?.theme !== 'dark' || dark.dark !== true || dark.appliedTheme !== 'polar-night') return false;
  const a = light.drawings?.[0];
  const b = dark.drawings?.[0];
  return ['background', 'labelColor'].every(key => a?.[key] && b?.[key] && a[key] !== b[key]);
}
