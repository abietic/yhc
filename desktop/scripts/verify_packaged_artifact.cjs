const fs = require('node:fs');
const path = require('node:path');

const asar = require('@electron/asar');
const {
  resourcesDirectory,
  verifyPackagedNotices,
} = require('./verify_packaged_notices.cjs');

const REQUIRED_ARCHIVE_FILES = Object.freeze([
  'bootstrap.cjs',
  'chrome_tab_setup.cjs',
  'floating_preview.cjs',
  'lifecycle.cjs',
  'main.cjs',
  'package.json',
  'preload.cjs',
  'provider_setup.cjs',
  'renderer.cjs',
  'request.cjs',
  'speech.cjs',
]);

function requireDirectory(candidate, label) {
  let info;
  try {
    info = fs.lstatSync(candidate);
  } catch {
    throw new Error(`${label} is invalid`);
  }
  if (!info.isDirectory() || info.isSymbolicLink()) {
    throw new Error(`${label} is invalid`);
  }
}

function requireRegularFile(candidate, label) {
  let info;
  try {
    info = fs.lstatSync(candidate);
  } catch {
    throw new Error(`${label} is invalid`);
  }
  if (!info.isFile() || info.isSymbolicLink() || info.size === 0) {
    throw new Error(`${label} is invalid`);
  }
  return info;
}

function regularFileList(root, label) {
  requireDirectory(root, label);
  const files = [];
  const visit = (directory, prefix = '') => {
    for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
      const relative = prefix ? `${prefix}/${entry.name}` : entry.name;
      const candidate = path.join(directory, entry.name);
      const info = fs.lstatSync(candidate);
      if (info.isSymbolicLink()) {
        throw new Error(`${label} contains an unsafe entry: ${relative}`);
      }
      if (info.isDirectory()) {
        visit(candidate, relative);
        continue;
      }
      if (!info.isFile()) {
        throw new Error(`${label} contains an unsafe entry: ${relative}`);
      }
      files.push(relative);
    }
  };
  visit(root);
  return files.sort();
}

function sameList(left, right) {
  return left.length === right.length &&
    left.every((value, index) => value === right[index]);
}

function normalizeArchiveEntry(entry) {
  if (typeof entry !== 'string') throw new TypeError('archive entry must be text');
  return entry.replace(/^[\\/]+/, '').replaceAll('\\', '/');
}

function verifyArchive(resources, context) {
  const archive = path.join(resources, 'app.asar');
  requireRegularFile(archive, 'packaged application archive');
  const entries = asar.listPackage(archive)
    .map(normalizeArchiveEntry)
    .sort();
  if (!sameList(entries, REQUIRED_ARCHIVE_FILES)) {
    throw new Error('packaged application archive entries do not match');
  }
  for (const filename of REQUIRED_ARCHIVE_FILES) {
    const info = asar.statFile(archive, filename);
    if (!Number.isSafeInteger(info?.size) || info.size <= 0 || info.link || info.files) {
      throw new Error(`packaged application archive file is invalid: ${filename}`);
    }
  }

  let manifest;
  try {
    manifest = JSON.parse(asar.extractFile(archive, 'package.json').toString('utf8'));
  } catch {
    throw new Error('packaged application metadata is invalid');
  }
  if (manifest.name !== 'yhc-desktop') {
    throw new Error('packaged application name does not match');
  }
  if (manifest.main !== 'main.cjs') {
    throw new Error('packaged application entrypoint does not match');
  }
  if (manifest.version !== context.packager?.appInfo?.version) {
    throw new Error('packaged application version does not match');
  }
}

function verifyRendererAssets(source, packaged, label) {
  const sourceFiles = regularFileList(source, `source ${label}`);
  const packagedFiles = regularFileList(packaged, `packaged ${label}`);
  if (!sameList(sourceFiles, packagedFiles)) {
    throw new Error(`packaged ${label} file list does not match`);
  }
  for (const filename of sourceFiles) {
    const sourceBytes = fs.readFileSync(path.join(source, filename));
    const packagedBytes = fs.readFileSync(path.join(packaged, filename));
    if (!sourceBytes.equals(packagedBytes)) {
      throw new Error(`packaged ${label} file differs: ${filename}`);
    }
  }
}

function backendName(platform) {
  if (platform === 'darwin' || platform === 'linux') return 'yhc';
  if (platform === 'win32') return 'yhc.exe';
  throw new Error(`unsupported packaged application platform: ${platform}`);
}

const browserResources = [
  'floating-preview/index.html', 'floating-preview/style.css', 'floating-preview/view.js', 'floating-preview/preload.cjs',
  'browser_control.cjs', 'browser-use/worker.cjs', 'browser-use/cdp-page.cjs', 'browser-use/owner-client.cjs', 'browser-use/lib.cjs', 'browser-use/chromium-owner.cjs', 'browser-use/chrome-preview.cjs',
];

function verifyBrowserResources(resources, projectDir) {
  const files = regularFileList(path.join(resources, 'chat-browser'), 'packaged browser resources');
  if (!sameList(files, [...browserResources].sort())) {
    throw new Error('packaged browser resources differ from the approved file list');
  }
  for (const directory of ['node_modules', 'app.asar.unpacked']) {
    if (fs.lstatSync(path.join(resources, directory), { throwIfNoEntry: false })) {
      throw new Error('unexpected unpacked application dependency: ' + directory);
    }
  }
  for (const file of browserResources) {
    const source = path.join(projectDir, file);
    const packaged = path.join(resources, 'chat-browser', file);
    requireRegularFile(packaged, 'browser runtime resource');
    if (!fs.readFileSync(source).equals(fs.readFileSync(packaged))) {
      throw new Error('packaged browser runtime differs from source: ' + file);
    }
  }
}

function verifyBackend(resources, projectDir, platform, filename = backendName(platform)) {
  const source = path.join(projectDir, 'resources', 'bin', filename);
  const packaged = path.join(resources, 'bin', filename);
  requireRegularFile(source, 'staged backend');
  const packagedInfo = requireRegularFile(packaged, 'packaged backend');
  if (platform !== 'win32' && (packagedInfo.mode & 0o111) === 0) {
    throw new Error('packaged backend is not executable');
  }
  if (!fs.readFileSync(source).equals(fs.readFileSync(packaged))) {
    throw new Error('packaged backend differs from the staged build');
  }
}

function verifyMacLocales(resources) {
  // Electron uses en.lproj for US English and ships optional grammatical variants.
  const required = ['en', 'en_GB', 'zh_CN', 'zh_TW'];
  const framework = path.join(resources, '..', 'Frameworks', 'Electron Framework.framework', 'Versions', 'A', 'Resources');
  for (const root of [resources, framework]) {
    for (const locale of required) {
      requireDirectory(path.join(root, locale + '.lproj'), 'required macOS locale ' + locale);
    }
    for (const entry of fs.readdirSync(root)) {
      if (!entry.endsWith('.lproj')) continue;
      const locale = path.basename(entry, '.lproj');
      const base = root === framework ? locale.replace(/_(FEMININE|MASCULINE|NEUTER)$/, '') : locale;
      if (!required.includes(base)) throw new Error('unexpected macOS locale: ' + entry);
      if (root === framework) {
        requireDirectory(path.join(root, entry), 'macOS locale ' + entry);
        requireRegularFile(path.join(root, entry, 'locale.pak'), 'macOS locale data ' + entry);
      }
    }
  }
}

function verifyPackagedArtifact(context) {
  const projectDir = context.packager?.projectDir;
  if (typeof projectDir !== 'string' || projectDir.length === 0) {
    throw new Error('packaged application project directory is invalid');
  }
  const resources = resourcesDirectory(context);
  requireDirectory(resources, 'packaged application resources');
  verifyArchive(resources, context);
  verifyBrowserResources(resources, projectDir);
  verifyRendererAssets(path.resolve(projectDir, '..', 'internal', 'webui', 'assets'), path.join(resources, 'webui'), 'WebUI');
  verifyRendererAssets(path.join(projectDir, 'renderers'), path.join(resources, 'desktop-renderers'), 'Desktop renderers');
  verifyBackend(resources, projectDir, context.electronPlatformName);
  if (context.electronPlatformName === 'darwin') {
    verifyMacLocales(resources);
    for (const name of ['textedit', 'computer']) {
      verifyBackend(resources, projectDir, 'darwin', `yhc-${name}`);
      const native = fs.readFileSync(path.join(resources, 'bin', `yhc-${name}`));
      const cpu = {1:0x01000007, 3:0x0100000c}[context.arch];
      if (native.length < 32 || native.readUInt32LE(0) !== 0xfeedfacf || native.readUInt32LE(4) !== cpu) {
        throw new Error('Native helper architecture does not match the package');
      }
    }
  }
  verifyPackagedNotices(context);
}

module.exports = async (context) => verifyPackagedArtifact(context);
module.exports.REQUIRED_ARCHIVE_FILES = REQUIRED_ARCHIVE_FILES;
module.exports.browserResources = browserResources;
module.exports.backendName = backendName;
module.exports.normalizeArchiveEntry = normalizeArchiveEntry;
module.exports.regularFileList = regularFileList;
module.exports.verifyPackagedArtifact = verifyPackagedArtifact;
