import { DOMParser as XMLParser } from '@xmldom/xmldom';
import { renderMermaidSVG } from 'beautiful-mermaid';

const ns = 'http://www.w3.org/2000/svg';
const shapes = new Set(['svg', 'defs', 'marker', 'g', 'rect', 'circle', 'ellipse', 'path', 'polygon', 'polyline', 'line', 'text', 'tspan']);
const numeric = new Set(['x', 'y', 'x1', 'x2', 'y1', 'y2', 'rx', 'ry', 'cx', 'cy', 'r', 'width', 'height', 'dx', 'dy', 'refX', 'refY', 'markerWidth', 'markerHeight', 'font-size', 'font-weight', 'stroke-width', 'opacity', 'fill-opacity', 'stroke-opacity', 'stroke-dasharray', 'points', 'viewBox']);
const colors = new Set(['none', 'currentColor', ...['arrow', 'line', 'node-fill', 'node-stroke', 'text', 'text-muted', 'text-faint', 'text-sec', 'group-fill', 'group-hdr', 'key-badge', 'inner-stroke'].map(key => 'var(--_' + key + ')')]);
const classes = new Set(['edge', 'node', 'actor', 'message', 'lifeline', 'group', 'edge-label']);
const enums: Record<string, string[]> = {
  'text-anchor': ['start', 'middle', 'end'], orient: ['auto', 'auto-start-reverse'],
  'stroke-linejoin': ['round', 'miter', 'bevel'], 'stroke-linecap': ['round', 'butt', 'square'],
  'font-style': ['normal', 'italic'], 'dominant-baseline': ['middle', 'central', 'auto'],
};
let instance = 0;

// Build fresh geometry nodes in the workbench document. Input labels are text;
// embedded CSS, links, foreign content and external references have no output.
function copyGeometry(doc: Document, el: Element, prefix: string): SVGElement | null {
  if (el.namespaceURI !== ns || !shapes.has(el.localName)) return null;
  const copy = doc.createElementNS(ns, el.localName);
  for (const {name, value} of Array.from(el.attributes)) {
    if (numeric.has(name) && /^[\d\s.,+eE-]+$/.test(value)) copy.setAttribute(name, value);
    else if (name === 'd' && /^[MmZzLlHhVvCcSsQqTtAa\d\s.,+eE-]+$/.test(value)) copy.setAttribute(name, value);
    else if (name === 'transform' && /^(?:(?:translate|scale|rotate|matrix)\([\d\s.,+eE-]+\)\s*)+$/.test(value)) copy.setAttribute(name, value);
    else if ((name === 'fill' || name === 'stroke') && colors.has(value)) copy.setAttribute(name, value);
    else if (Object.hasOwn(enums, name) && enums[name].includes(value)) copy.setAttribute(name, value);
    else if (name === 'class' && classes.has(value)) copy.setAttribute(name, value);
    else if (name === 'id' && el.localName === 'marker' && /^[\w-]+$/.test(value)) copy.id = prefix + value;
    else if (name === 'marker-start' || name === 'marker-end') {
      const id = /^url\(#([\w-]+)\)$/.exec(value)?.[1];
      if (id) copy.setAttribute(name, 'url(#' + prefix + id + ')');
    }
  }
  for (const child of Array.from(el.childNodes)) {
    if (child.nodeType === 1) {
      const safe = copyGeometry(doc, child as Element, prefix);
      if (safe) copy.append(safe);
    } else if (child.nodeType === 3 && (el.localName === 'text' || el.localName === 'tspan')) {
      copy.append(doc.createTextNode(child.textContent || ''));
    }
  }
  return copy;
}

export function diagramKind(source: string) {
  if (source.length > 12000 || source.split('\n').length > 120) return null;
  const header = source.trimStart().split('\n', 1)[0].trim();
  if (/^(flowchart|graph)\s+(TD|TB|BT|LR|RL)\s*;?$/.test(header)) return 'Flowchart';
  return header === 'sequenceDiagram' ? 'Sequence diagram' : null;
}

export function drawDiagram(doc: Document, source: string): SVGElement {
  const kind = diagramKind(source);
  if (!kind) throw new Error('Unsupported diagram');
  const output = renderMermaidSVG(source, {transparent: true});
  // Read the library's SVG as XML data before creating any browser nodes.
  // Even detached SVG parsing can trigger the file page's style policy.
  const xml = new XMLParser().parseFromString(output, 'application/xml');
  const root = xml.documentElement;
  if (xml.doctype || root?.namespaceURI !== ns || root.localName !== 'svg') throw new Error('Invalid diagram');
  const svg = copyGeometry(doc, root, 'yhc-diagram-' + ++instance + '-');
  if (!svg || !svg.querySelector('text') || !svg.hasAttribute('viewBox')) throw new Error('Empty diagram');
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', kind);
  return svg;
}
