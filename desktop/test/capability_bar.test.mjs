import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

const asset = (name) => new URL(
  `../../internal/webui/assets/${name}`,
  import.meta.url,
);

test('composer capability bar keeps mounted conversation controls reachable', async () => {
  const [html, css, browser, computer, goal, takeover] = await Promise.all([
    readFile(asset('index.html'), 'utf8'),
    readFile(asset('styles.css'), 'utf8'),
    readFile(asset('chat_browser.mjs'), 'utf8'),
    readFile(asset('chat_computer.mjs'), 'utf8'),
    readFile(asset('goal.mjs'), 'utf8'),
    readFile(asset('browser_takeover.mjs'), 'utf8'),
  ]);

  assert.match(html, /id="tools-toggle"[^>]+aria-controls="capability-bar"[^>]+aria-expanded="false"/);
  assert.match(css, /:root\s*\{\s*color-scheme:\s*light;/);
  const bar = html.indexOf('id="capability-bar"');
  const composer = html.indexOf('<form id="composer"');
  assert.ok(bar > composer, 'capabilities belong to the composer, not the reading canvas');
  assert.match(html, /id="execution-scope"[^>]*hidden><\/p>/);
  assert.doesNotMatch(html, /Changes here apply to this session/);

  for (const [capability, control] of [
    ['browser-capability', 'chat-browser'],
    ['computer-capability', 'chat-computer'],
    ['goal-capability', 'goal-panel'],
    ['browser-takeover-capability', 'browser-takeover'],
  ]) {
    assert.match(
      html,
      new RegExp(`<details class="capability" name="composer-tools" id="${capability}">[\\s\\S]*?<section id="${control}"`),
      `${control} must stay inside a collapsed native disclosure`,
    );
  }

  for (const id of [
    'chat-browser-preview', 'chat-browser-control', 'chat-browser-disconnect',
    'chat-computer-computer', 'chat-computer-control', 'chat-computer-disconnect',
    'browser-takeover-action', 'browser-takeover-select',
  ]) {
    assert.equal((html.match(new RegExp(`id="${id}"`, 'g')) || []).length, 1, `${id} must remain available exactly once`);
  }

  assert.match(css, /\.capability > summary\s*\{[\s\S]*?min-height:\s*28px/);
  assert.match(css, /\.capability-bar\s*\{[^}]*flex-wrap:\s*wrap/);
  assert.match(css, /\.capability\[open\]::details-content\s*\{\s*display:\s*contents/);
  for (const source of [browser, computer, goal, takeover]) {
    assert.match(source, /capabilityState\.textContent/, 'collapsed controls need a concise state');
  }
});
