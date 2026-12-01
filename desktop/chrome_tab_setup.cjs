'use strict';

const fs = require('node:fs/promises');
const path = require('node:path');

function validateProfile(profile) {
  // The full Profile Path identifies the Chrome data directory as well as the
  // profile within it. Literal paths must survive YHC's MCP environment expansion.
  if (typeof profile !== 'string' || !profile || profile.length > 4096 || !path.isAbsolute(profile) ||
      /[\x00-\x1f\x7f]/.test(profile) || /\$[A-Za-z_{]/.test(profile) ||
      !path.basename(profile) || path.basename(profile).startsWith('-') ||
      profile.split(process.platform === 'win32' ? /[\\/]/ : '/').some(part => part === '.' || part === '..') ||
      (process.platform === 'win32' && !path.parse(profile).root.includes(':') && !profile.startsWith('\\\\'))) {
    throw new Error('Enter the full Chrome Profile Path.');
  }
}

// Node's native executable also works on Windows without evaluating an npm .cmd shim.
const nodeName = process.platform === 'win32' ? 'node.exe' : 'node';

async function regularPath(candidate, mode) {
  try {
    const absolute = await fs.realpath(candidate);
    if (/\$[A-Za-z_{]/.test(absolute) || !(await fs.stat(absolute)).isFile()) return null;
    await fs.access(absolute, mode);
    return absolute;
  } catch {
    return null;
  }
}

async function launcherForNode(candidate) {
  if (!path.isAbsolute(candidate) || path.basename(candidate).toLowerCase() !== nodeName) return null;
  const node = await regularPath(candidate, fs.constants.X_OK);
  if (!node) return null;
  const bin = path.dirname(node);
  const npmCLI = path.join('node_modules', 'npm', 'bin', 'npx-cli.js');
  const candidates = [path.join(bin, npmCLI), path.resolve(bin, '..', 'lib', npmCLI), path.join(path.dirname(candidate), 'npx')];
  for (const file of candidates) {
    const cli = await regularPath(file, fs.constants.R_OK);
    if (cli && path.basename(cli) === 'npx-cli.js') return { node, cli };
  }
  return null;
}

async function findChromeLauncher() {
  const bins = (process.env.PATH || '').split(path.delimiter).filter(dir => path.isAbsolute(dir));
  if (process.platform !== 'win32') bins.push('/opt/homebrew/bin', '/usr/local/bin', '/usr/bin');
  for (const bin of new Set(bins)) {
    const launcher = await launcherForNode(path.join(bin, nodeName));
    if (launcher) return launcher;
  }
  return null;
}

function chromeTabTemplate(profile, launcher) {
  validateProfile(profile);
  return {
    mcpServers: {
      'existing-tabs': {
        command: launcher.node,
        args: [launcher.cli, '--yes', '@playwright/mcp@0.0.86', '--extension', '--background', '--browser', 'chrome',
          '--user-data-dir', path.dirname(profile), '--profile-dir-name', path.basename(profile), '--session-name', 'YHC'],
        // The selected profile and interactive extension flow take precedence over ambient MCP settings.
        env: {
          PLAYWRIGHT_MCP_EXTENSION_TOKEN: '', PLAYWRIGHT_MCP_CDP_ENDPOINT: '',
          PLAYWRIGHT_MCP_CDP_HEADERS: '', PLAYWRIGHT_MCP_CONFIG: '',
          PLAYWRIGHT_MCP_EXECUTABLE_PATH: '', PLAYWRIGHT_MCP_ISOLATED: '',
          PLAYWRIGHT_MCP_USER_DATA_DIR: '',
        },
      },
    },
  };
}

function chromeTabEntryText(profile, launcher) {
  const entry = chromeTabTemplate(profile, launcher).mcpServers['existing-tabs'];
  return '"existing-tabs": ' + JSON.stringify(entry, null, 2);
}

async function hasProjectConfig(directory) {
  // YHC selects the nearest .mcp.json. A new child file would hide that configuration.
  for (let current = directory; ; current = path.dirname(current)) {
    try {
      await fs.lstat(path.join(current, '.mcp.json'));
      return true;
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
    if (current === path.dirname(current)) return false;
  }
}

async function createChromeTabConfig(directory, profile, launcher) {
  const contents = JSON.stringify(chromeTabTemplate(profile, launcher), null, 2) + '\n';
  const root = await fs.realpath(directory);
  if (await hasProjectConfig(root)) return 'existing';
  const temporary = await fs.mkdtemp(path.join(root, '.yhc-chrome-'));
  try {
    const prepared = path.join(temporary, 'config');
    await fs.writeFile(prepared, contents, { mode: 0o600, flag: 'wx' });
    // Publish complete bytes without overwriting a racing editor or another setup.
    await fs.link(prepared, path.join(root, '.mcp.json'));
    return 'created';
  } catch (error) {
    if (error.code === 'EEXIST') return 'existing';
    throw error;
  } finally {
    await fs.rm(temporary, { recursive: true, force: true });
  }
}

module.exports = { validateProfile, launcherForNode, findChromeLauncher, chromeTabTemplate, chromeTabEntryText, createChromeTabConfig };
