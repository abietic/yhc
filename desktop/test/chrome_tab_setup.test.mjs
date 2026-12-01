import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { chromeTabTemplate, createChromeTabConfig, chromeTabEntryText, launcherForNode } from '../chrome_tab_setup.cjs';

const profilePath = name => path.resolve('fixture', 'Chrome data', name);
const launcher = { node: process.execPath, cli: path.resolve('fixture', 'npx-cli.js') };

async function fixture(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'yhc-chrome-setup-'));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  return root;
}

test('preset pins the extension connection and copies one profile-specific server property', () => {
  const config = chromeTabTemplate(profilePath('Profile 2'), launcher);
  const entry = config.mcpServers['existing-tabs'];
  assert.equal(entry.command, launcher.node);
  assert.deepEqual(entry.args, [launcher.cli, '--yes', '@playwright/mcp@0.0.86', '--extension', '--background',
    '--browser', 'chrome', '--user-data-dir', path.dirname(profilePath('Profile 2')), '--profile-dir-name', 'Profile 2', '--session-name', 'YHC']);
  assert.equal(entry.env.PLAYWRIGHT_MCP_EXTENSION_TOKEN, '');
  assert.equal(entry.env.PLAYWRIGHT_MCP_USER_DATA_DIR, '');
  assert.deepEqual(JSON.parse('{' + chromeTabEntryText(profilePath('Profile 2'), launcher) + '}'), config.mcpServers);
  for (const invalid of [null, '', '.', '..', 'a/b', 'a\\b', '--remote', '$PROFILE', 'A\nB', profilePath('$PROFILE'), profilePath('--other'), profilePath('A\nB'),
    path.parse(profilePath('Default')).root, profilePath('a'.repeat(4096))]) {
    assert.throws(() => chromeTabTemplate(invalid, launcher), /Profile Path/);
  }
});

test('competing creates publish one complete project file and leave no temporary entries', async (t) => {
  const root = await fixture(t);
  const states = await Promise.all(['Default', 'Profile 2'].map(profile => createChromeTabConfig(root, profilePath(profile), launcher)));
  assert.deepEqual(states.toSorted(), ['created', 'existing']);
  assert.deepEqual(await fs.readdir(root), ['.mcp.json']);
  const bytes = await fs.readFile(path.join(root, '.mcp.json'), 'utf8');
  const winner = states[0] === 'created' ? 'Default' : 'Profile 2';
  assert.deepEqual(JSON.parse(bytes), chromeTabTemplate(profilePath(winner), launcher));
});

test('local and inherited MCP files retain their exact contents, including malformed configurations', async (t) => {
  const root = await fixture(t);
  const child = path.join(root, 'child');
  await fs.mkdir(child);
  await fs.writeFile(path.join(root, '.mcp.json'), 'operator content\n');
  assert.equal(await createChromeTabConfig(root, profilePath('Default'), launcher), 'existing');
  assert.equal(await createChromeTabConfig(child, profilePath('Default'), launcher), 'existing');
  assert.deepEqual(await fs.readdir(child), []);
  assert.equal(await fs.readFile(path.join(root, '.mcp.json'), 'utf8'), 'operator content\n');
});

test('a dangling config symlink is preserved', { skip: process.platform === 'win32' }, async (t) => {
  const root = await fixture(t);
  const config = path.join(root, '.mcp.json');
  await fs.symlink('missing-target', config);
  assert.equal(await createChromeTabConfig(root, profilePath('Default'), launcher), 'existing');
  assert.equal(await fs.readlink(config), 'missing-target');
  assert.deepEqual(await fs.readdir(root), ['.mcp.json']);
});

test('finds the npm script adjacent to Node and rejects unrelated files', async (t) => {
  const root = await fixture(t);
  const node = path.join(root, process.platform === 'win32' ? 'node.exe' : 'node');
  const cli = path.join(root, 'node_modules', 'npm', 'bin', 'npx-cli.js');
  await fs.writeFile(node, 'fixture', { mode: 0o700 });
  assert.equal(await launcherForNode(node), null);
  await fs.mkdir(path.dirname(cli), { recursive: true });
  await fs.writeFile(cli, 'fixture');
  assert.deepEqual(await launcherForNode(node), { node: await fs.realpath(node), cli: await fs.realpath(cli) });
  assert.equal(await launcherForNode(cli), null);
});
