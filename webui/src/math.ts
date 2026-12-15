import katex from 'katex';

export function drawMath(target: HTMLElement, source: string, displayMode: boolean) {
  // KaTeX writes geometry through the DOM; parsing renderToString as HTML
  // would subject its serialized style attributes to the workbench CSP.
  katex.render(source, target, {displayMode, throwOnError: true, trust: false, maxExpand: 300, maxSize: 25});
}
