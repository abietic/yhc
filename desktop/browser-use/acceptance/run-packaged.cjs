'use strict';

const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const {createHash} = require('node:crypto');
const fs = require('node:fs');
const fsp = require('node:fs/promises');
const path = require('node:path');
const {chromium} = require('playwright-core');
const {isDeepStrictEqual} = require('node:util');
const {chromeDelta} = require('./handoff-diagnostics.cjs');
const {runHandoff} = require('./packaged-handoff.cjs');
const {runCleanup} = require('./packaged-cleanup.cjs');
const {packageIdentity} = require('./package-identity.cjs');

const desktop = path.resolve(__dirname, '../..');
const output = path.resolve(desktop, '../build/desktop/browser-acceptance');
const assets = path.join(output, 'tools');

function packagedBrowserPaths() {
  const app = path.resolve(process.env.YHC_ACCEPTANCE_APP || path.join(desktop, 'dist',
    process.arch === 'arm64' ? 'mac-arm64' : 'mac', 'YHC.app'));
  const executable = path.join(app, 'Contents/MacOS/YHC');
  const cachedChrome = path.join(assets, 'Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing');
  const chromiumPath = fs.realpathSync(process.env.YHC_TEST_CHROMIUM ||
    (fs.existsSync(cachedChrome) ? cachedChrome : chromium.executablePath()));
  assert.equal(path.basename(chromiumPath), 'Google Chrome for Testing', 'a Chrome for Testing binary is required');
  fs.accessSync(executable, fs.constants.X_OK);
  return {app, executable, chromiumPath};
}

function fixturePaths() {
  const {app, executable, chromiumPath} = packagedBrowserPaths();
  const extensionPath = fs.realpathSync(process.env.YHC_TEST_EXTENSION || path.join(assets, 'playwright-extension'));
  const manifest = JSON.parse(fs.readFileSync(path.join(extensionPath, 'manifest.json')));
  const id = [...createHash('sha256').update(Buffer.from(manifest.key, 'base64')).digest('hex').slice(0, 32)]
    .map(digit => String.fromCharCode(97 + parseInt(digit, 16))).join('');
  assert.equal(id, 'mmlmfjhmonkocbjadbfplnigmagldckm', 'unexpected extension identity');
  fs.accessSync(path.join(extensionPath, 'connect.html'));
  const npmCache = path.resolve(process.env.YHC_TEST_NPM_CACHE || path.join(assets, 'npm-cache'));
  fs.accessSync(path.join(npmCache, '_cacache'), fs.constants.R_OK);
  return {executable, chromiumPath, extensionPath, npmCache, app, extensionVersion:manifest.version};
}

function compileEditor(root) {
  const contents = path.join(root, 'ForegroundEditor.app/Contents');
  const executable = path.join(contents, 'MacOS/ForegroundEditor');
  fs.mkdirSync(path.dirname(executable), {recursive:true});
  fs.writeFileSync(path.join(contents, 'Info.plist'), [
    '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>',
    '<key>CFBundleIdentifier</key><string>local.yhc.acceptance-foreground-editor</string>',
    '<key>CFBundleExecutable</key><string>ForegroundEditor</string>',
    '<key>CFBundleName</key><string>ForegroundEditor</string><key>CFBundlePackageType</key><string>APPL</string>',
    '</dict></plist>',
  ].join('\n'));
  execFileSync('xcrun', ['--sdk', 'macosx', 'swiftc', path.join(__dirname, 'ForegroundEditor.swift'), '-o', executable], {timeout:120_000});
  return executable;
}

function dailyChrome() {
  // Only inspect executable names and PIDs. Other profiles and tabs stay unopened.
  return execFileSync('/bin/ps', ['-axo', 'pid=,comm='], {encoding:'utf8'})
    .split('\n').filter(line => /\/Google Chrome\.app\/Contents\/MacOS\/Google Chrome$/.test(line))
    .map(line => Number.parseInt(line.trimStart(), 10)).sort((a, b) => a - b);
}

function ownersWithRunPaths(root) {
  const prefixes = [root + '/', fs.realpathSync(root) + '/'];
  return execFileSync('/bin/ps', ['-axo', 'pid=,command='], {encoding:'utf8', maxBuffer:20 * 1024 * 1024})
    .split('\n').filter(row => prefixes.some(prefix => row.includes('--user-data-dir=' + prefix) ||
      row.includes('--database=' + prefix) || row.includes(prefix + 'ForegroundEditor.app/Contents/MacOS/ForegroundEditor')))
    .map(row => Number.parseInt(row.trimStart(), 10));
}

async function digest(file) {
  const hash = createHash('sha256');
  for await (const chunk of fs.createReadStream(file)) hash.update(chunk);
  return hash.digest('hex');
}

async function main() {
  assert.equal(process.platform, 'darwin', 'packaged browser acceptance requires a macOS GUI session');
  const args = process.argv.slice(2);
  const watchOnly = args[0] === '--signed-in-watch';
  const group = watchOnly ? '--signed-in' : args[0];
  if (args.length > 1 || (group && !['--live-selection', '--signed-in', '--isolated'].includes(group))) {
    throw new Error('expected --live-selection, --signed-in, --signed-in-watch, --isolated, or no arguments');
  }
  const live = group === '--live-selection';
  const isolatedModes = ['disconnect', 'drop', 'worker-drop', 'browser-drop', 'crash', 'backend-drop'];
  const modes = live ? ['live-selection'] : group === '--signed-in' ? ['handoff'] :
    group === '--isolated' ? isolatedModes : ['handoff', ...isolatedModes];
  const liveProvider = live ? require('./live-tab-selection.cjs').liveProviderEnvironment(process.env) : null;
  const options = group === '--isolated' ? packagedBrowserPaths() : fixturePaths();
  const reportDir = path.join(output, 'runs');
  await fsp.mkdir(reportDir, {recursive:true});
  const run = await fsp.mkdtemp(path.join(reportDir, 'run-'));
  const root = await fsp.mkdtemp('/tmp/yhc-browser-qa-');
  const interrupts = new AbortController();
  const interrupt = () => interrupts.abort(new Error('browser acceptance interrupted'));
  process.once('SIGINT', interrupt);
  process.once('SIGTERM', interrupt);
  const report = {passed:false, cases:{}};
  let baseline;
  const checks = report.dailyChromeChecks = [];
  function compareChrome(phase) {
    const current = dailyChrome();
    checks.push({phase, ...chromeDelta(baseline, current)});
    return isDeepStrictEqual(current, baseline);
  }
  try {
    baseline = dailyChrome();
    checks.push({phase:'start', ...chromeDelta(baseline, baseline)});
    report.appArchiveSHA256 = await digest(path.join(options.app, 'Contents/Resources/app.asar'));
    report.backendSHA256 = await digest(path.join(options.app, 'Contents/Resources/bin/yhc'));
    if (group === '--signed-in') {
      report.package = await packageIdentity(options.app);
      report.watchOnly = watchOnly;
      assert.equal(report.package.appArchiveSHA256, report.appArchiveSHA256);
      assert.equal(report.package.backendSHA256, report.backendSHA256);
    }
    report.extensionVersion = options.extensionVersion;
    report.platform = process.platform + '-' + process.arch;
    const editorPath = modes.includes('handoff') ? compileEditor(root) : null;
    for (const mode of modes) {
      interrupts.signal.throwIfAborted();
      const work = path.join(root, mode);
      await fsp.mkdir(work, {mode:0o700});
      console.log('Checking ' + mode);
      report.failedCase = mode;
      const args = {...options, watchOnly, editorPath, root:work, mode, signal:interrupts.signal};
      if (live) {
        const evidence = {profileType:'generated', provider:liveProvider.PROV};
        report.cases[mode] = evidence;
        await runHandoff({...args, liveProvider, evidence});
      } else {
        if (mode === 'handoff') {
          args.evidence = report.cases[mode] = {};
          args.afterHandback = () => {
            // Diagnostic only. Keep the existing checks after close and on exit.
            try { compareChrome('after-handback'); }
            catch { checks.push({phase:'after-handback', unavailable:true}); }
          };
        }
        report.cases[mode] = mode === 'handoff' ? await runHandoff(args) : await runCleanup(args);
      }
      assert.ok(compareChrome(mode), 'the original Chrome process changed during ' + mode);
      delete report.failedCase;
    }
    if (report.package) assert.deepEqual(await packageIdentity(options.app), report.package);
    report.passed = true;
  } finally {
    try {
      const deadline = Date.now() + 5000;
      while (ownersWithRunPaths(root).length && Date.now() < deadline) {
        await new Promise(resolve => setTimeout(resolve, 100));
      }
      report.remainingProfileProcesses = ownersWithRunPaths(root).length;
      assert.equal(report.remainingProfileProcesses, 0, 'a test process still holds the generated profile at ' + root);
      await fsp.rm(root, {recursive:true, force:true, maxRetries:3, retryDelay:100});
    } finally {
      report.fixtureRemoved = !fs.existsSync(root);
      report.dailyChromePreserved = Boolean(baseline && compareChrome('exit'));
      report.passed &&= report.fixtureRemoved && report.remainingProfileProcesses === 0 && report.dailyChromePreserved;
      const receipt = path.join(run, 'verification.json');
      await fsp.writeFile(receipt, JSON.stringify(report, null, 2) + '\n', {mode:0o600});
      console.log(receipt);
      process.off('SIGINT', interrupt);
      process.off('SIGTERM', interrupt);
      if (!report.passed) process.exitCode = 1;
    }
  }
}

if (require.main === module) main().catch(error => { console.error(error); process.exitCode = 1; });

module.exports = {packagedBrowserPaths, dailyChrome, digest};
