import {Fragment, useEffect, useRef, useState} from 'react';
import {createRoot, type Root} from 'react-dom/client';
import type {ThemedToken} from 'shiki/core';
import 'katex/dist/katex.min.css';
import './blocks.css';

interface HostTransport {
  writeClipboard(text: string): Promise<void>;
}

function Code({source, language}: {source: string; language: string}) {
  const [lines, setLines] = useState<ThemedToken[][] | null>(null);
  useEffect(() => {
    let active = true;
    if (!language) return;
    import('./highlight').then(m => m.highlight(source, language)).then(result => {
      if (active) setLines(result);
    }).catch(() => {});
    return () => { active = false; };
  }, [source, language]);
  return <pre><code>{lines ? lines.map((line, index) => <Fragment key={index}>
    {index > 0 && '\n'}{line.map((token, i) => <span key={i} className={'tok-' + token.color?.slice(1).toLowerCase()}>{token.content}</span>)}
  </Fragment>) : source}</code></pre>;
}

function CodeBlock({source, language, label, host}: {source: string; language: string; label: string; host: HostTransport}) {
  const stage = useRef<HTMLDivElement>(null);
  const [drawn, setDrawn] = useState(false);
  const [showSource, setShowSource] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [copyState, setCopyState] = useState('');
  const count = source.split('\n').length;
  useEffect(() => {
    if (language !== 'mermaid' || !stage.current) return;
    let active = true;
    const target = stage.current;
    import('./diagram').then(m => {
      if (!active || !m.diagramKind(source)) return;
      target.replaceChildren(m.drawDiagram(target.ownerDocument, source));
      setDrawn(true);
    }).catch(() => {});
    return () => { active = false; };
  }, [source, language]);
  async function copy() {
    try { await host.writeClipboard(source); setCopyState('Copied'); }
    catch { setCopyState('Copy failed'); }
  }
  const listing = !drawn || showSource;
  return <section className="rich-block">
    <header className="rich-block-tools flex items-center"><span>{[language || 'Code', label].filter(Boolean).join(' · ')}</span>
      {drawn && <button type="button" aria-pressed={showSource} onClick={() => setShowSource(!showSource)}>{showSource ? 'Diagram' : 'Source'}</button>}
      <button type="button" onClick={copy}>Copy</button><output aria-live="polite">{copyState}</output>
    </header>
    {language === 'mermaid' && <div ref={stage} className="rich-diagram" hidden={listing}/>}
    {listing && <Code source={expanded || count <= 32 ? source : source.split('\n', 16).join('\n')} language={language}/>}
    {listing && count > 32 && <button type="button" className="rich-expand" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>{expanded ? 'Collapse' : 'Show all ' + count + ' lines'}</button>}
  </section>;
}

export function registerCodeBlocks(host: HostTransport) {
  if (customElements.get('yhc-code-block')) return;
  class WorkbenchCodeBlock extends HTMLElement {
    private root?: Root;
    private mount?: HTMLDivElement;
    connectedCallback() {
      const fallback = this.querySelector(':scope > pre');
      if (!fallback || this.root) return;
      const source = fallback.textContent || '';
      this.mount = this.ownerDocument.createElement('div');
      this.append(this.mount);
      this.root = createRoot(this.mount);
      this.root.render(<CodeBlock source={source} language={this.dataset.language || ''} label={this.dataset.label || ''} host={host}/>);
      fallback.setAttribute('hidden', '');
    }
    disconnectedCallback() {
      // A timeline reorder can detach and reinsert a node within the same task.
      queueMicrotask(() => {
        if (this.isConnected) return;
        this.root?.unmount();
        this.root = undefined;
        this.mount?.remove();
        this.querySelector(':scope > pre')?.removeAttribute('hidden');
      });
    }
  }
  customElements.define('yhc-code-block', WorkbenchCodeBlock);
  customElements.define('yhc-math', class extends HTMLElement {
    connectedCallback() {
      if (this.childElementCount) return;
      const source = this.dataset.formula || '';
      import('./math').then(({drawMath}) => {
        if (!this.isConnected || this.childElementCount) return;
        const math = this.ownerDocument.createElement('span');
        drawMath(math, source, this.hasAttribute('data-display'));
        this.replaceChildren(math);
      }).catch(() => {}); // Keep the original expression when parsing fails.
    }
  });
}
