import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { chmodSync, linkSync, mkdtempSync, readFileSync, renameSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { once } from 'node:events';
import test from 'node:test';

const source = new URL('../TextEditDocumentPilot.swift', import.meta.url);

test('TextEdit pilot stays bound to one private temporary UTF-8 document', () => {
  const text = readFileSync(source, 'utf8');
  for (const fragment of ['openat', 'O_NOFOLLOW', 'O_NONBLOCK', 'fstat', 'kAXDocumentAttribute', 'kAXFocusedWindowAttribute', 'additionalProperties']) assert.ok(text.includes(fragment), fragment);
  assert.ok(!text.includes('CGEvent'));
  assert.ok(!text.includes('AXUIElementPostKeyboardEvent'));
});

test('compiled TextEdit pilot rejects missing temporary document arguments', { skip: !process.env.TEXTEDIT_DOCUMENT_PILOT }, () => {
  const pilot = process.env.TEXTEDIT_DOCUMENT_PILOT;
  const result = spawnSync(pilot, [], { encoding: 'utf8', timeout: 2000 });
  assert.equal(result.status, 2);
  assert.match(result.stderr, /usage:/);
});

function startPilot(executable, root, document) {
  const child = spawn(executable, ['--textedit-document', document, '--temporary-root', root], { stdio: ['pipe', 'pipe', 'pipe'] });
  const lines = createInterface({ input: child.stdout });
  const exited = once(child, 'exit');
  let id = 0;
  async function request(method, params = {}) {
    const received = once(lines, 'line', { signal: AbortSignal.timeout(5000) });
    child.stdin.write(JSON.stringify({ jsonrpc: '2.0', id: ++id, method, params }) + '\n');
    return JSON.parse((await received)[0]).result;
  }
  async function close() {
    child.stdin.end();
    await exited;
    lines.close();
  }
  return { request, close };
}

test('compiled pilot exposes only observe and honors operator takeover', { skip: !process.env.TEXTEDIT_DOCUMENT_PILOT }, async () => {
  const executable = process.env.TEXTEDIT_DOCUMENT_PILOT;
  const root = mkdtempSync(path.join(os.tmpdir(), 'yhc-textedit-document-'));
  const document = path.join(root, 'document.txt');
  chmodSync(root, 0o700);
  writeFileSync(document, 'temporary document\n');
  const control = action => spawnSync(executable, ['control', '--temporary-root', root, action], { encoding: 'utf8', timeout: 3000 });
  const pilot = startPilot(executable, root, document);
  try {
    const { tools } = await pilot.request('tools/list');
    assert.deepEqual(tools.map(tool => tool.name), ['observe']);
    assert.deepEqual(tools[0].inputSchema, { type: 'object', properties: {}, additionalProperties: false });
    assert.equal(control('pause').status, 0);
    const result = await pilot.request('tools/call', { name: 'observe' });
    assert.equal(result.isError, true);
    assert.match(result.content[0].text, /takeover is active/);
    assert.match(control('resume').stdout, /resumed/);
  } finally {
    await pilot.close();
    rmSync(root, { recursive: true, force: true });
  }
});

test('compiled pilot rejects linked and replaced approved documents', { skip: !process.env.TEXTEDIT_DOCUMENT_PILOT }, async () => {
  const executable = process.env.TEXTEDIT_DOCUMENT_PILOT;
  const root = mkdtempSync(path.join(os.tmpdir(), 'yhc-textedit-document-'));
  const document = path.join(root, 'document.txt');
  const retained = path.join(root, 'retained.txt');
  const linked = path.join(root, 'linked.txt');
  chmodSync(root, 0o700);
  writeFileSync(document, 'temporary document');
  writeFileSync(retained, 'replacement');
  const validate = candidate => spawnSync(executable, ['validate', '--textedit-document', candidate, '--temporary-root', root], { encoding: 'utf8', timeout: 3000 });
  const pilot = startPilot(executable, root, document);
  try {
    await pilot.request('tools/list');
    assert.equal(validate(document).status, 0);
    linkSync(document, linked);
    assert.equal(validate(linked).status, 2);
    renameSync(document, document + '.old');
    symlinkSync(retained, document);
    const result = await pilot.request('tools/call', { name: 'observe' });
    assert.equal(result.isError, true);
    assert.match(result.content[0].text, /regular file|unavailable/i);
  } finally {
    await pilot.close();
    rmSync(root, { recursive: true, force: true });
  }
});
