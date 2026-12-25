'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const { packageIdentity, samePackage } = require('./package-identity.cjs');
const { dailyChrome, packagedBrowserPaths } = require('./run-packaged.cjs');
const { compileReceiptFixture } = require('./cross-window-fixture.cjs');
const { runAttempt } = require('./cross-window-attempt.cjs');
const { liveProviderEnvironment } = require('./live-tab-selection.cjs');

const { recoveryVerified } = require('./cross-window-recovery.cjs');
const usage = 'npm --prefix desktop run acceptance:cross-window -- [--live] [--pixels|--orders] [--attempts 1..10] | --live (--fixed|--offset) | --recovery  (add --close-preview, --no-preview or --quiet-batch to --live or --recovery)';

function parseOptions(args) {
  const previewFlag = arg => arg === '--close-preview' || arg === '--no-preview' || arg === '--quiet-batch';
  const index = args.findIndex(previewFlag);
  if (index === -1) return taskOptions(args);
  if (args[index - 1] === '--attempts') throw new Error(usage);
  const options = taskOptions([...args.slice(0, index), ...args.slice(index + 1)]);
  if (!options.live && options.suite !== 'recovery') throw new Error(usage);
  if (args[index] === '--quiet-batch') return {...options, noPreview:true, quietBatch:true};
  return args[index] === '--no-preview' ? {...options, noPreview:true} : {...options, closePreview:true};
}

function taskOptions(args) {
  if (args.length === 1 && args[0] === '--recovery') {
    return {live:false, pixels:true, orders:false, suite:'recovery', attempts:2};
  }
  if (args.length === 2 && args.includes('--live') && (args.includes('--fixed') || args.includes('--offset'))) {
    const fixed = args.includes('--fixed');
    return {live:true, pixels:true, orders:false, suite:fixed ? 'fixed' : 'offset', attempts:fixed ? 6 : 1};
  }
  let live = false, pixels = false, orders = false, attempts;
  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg === '--live' && !live) live = true;
    else if (arg === '--pixels' && !pixels) pixels = true;
    else if (arg === '--orders' && !orders) orders = true;
    else if (arg === '--attempts' && attempts === undefined && /^(?:[1-9]|10)$/.test(args[index + 1])) attempts = Number(args[++index]);
    else throw new Error(usage);
  }
  if ((pixels || orders) && !live || (pixels && orders)) throw new Error(usage);
  return {live, pixels, orders, attempts:attempts ?? 1};
}

function counts(attempts, check) {
  return {passed:attempts.filter(check).length, attempted:attempts.length};
}

function summarize(attempts) {
  const model = attempts.filter(attempt => attempt.turn);
  return {
    mount:counts(attempts, attempt => attempt.bothMounted),
    strictToolSelection:counts(model, attempt => attempt.turn.strictToolSelection),
    strictTask:counts(model, attempt => attempt.turn.passed),
    parallelApprovals:counts(model.filter(attempt => attempt.turn.parallelBatch), attempt => attempt.turn.parallelApprovals),
    cleanup:counts(attempts, attempt => attempt.cleanup?.passed),
  };
}

// Count matching Dock entries, including Recent Applications. Preserve pre-existing tiles.
function dockTiles(bundlePaths) {
  const plist = execFileSync('/usr/bin/defaults', ['export','com.apple.dock','-']);
  // Dock plists can contain opaque bookmark data which cannot be converted to JSON.
  const list = `import json, os, plistlib, sys
from urllib.parse import unquote, urlparse
dock = plistlib.loads(sys.stdin.buffer.read())
owned = set(os.path.realpath(p) for p in sys.argv[1:])
tiles = []
for section in ("recent-apps", "persistent-apps"):
    for tile in dock.get(section, []):
        url = tile.get("tile-data", {}).get("file-data", {}).get("_CFURLString", "")
        path = unquote(urlparse(url).path)
        if path and os.path.realpath(path) in owned:
            tiles.append(section + "/" + str(tile.get("GUID")))
print(json.dumps(tiles))`;
  return JSON.parse(execFileSync('/usr/bin/python3', ['-c',list,...bundlePaths], {input:plist}));
}

async function main(args) {
  if (args.length === 1 && args[0] === '--help') { console.log(usage); return; }
  return run(parseOptions(args));
}

function runScenario(scenario, attempts = 1) {
  return run({scenario, attempts, noPreview:true, live:false, pixels:false, orders:false});
}

// Deliberate cross-session mounts and Watch are incompatible with the
// global no-preview assertion. Keep them out of every scored/live path.
function runPreviewScenario(scenario) {
  assert.equal(scenario.name, 'cross-session');
  if (scenario.quietBatch) return run({scenario, attempts:1, live:false, pixels:false, orders:false, noPreview:true, quietBatch:true});
  return run({scenario, attempts:1, live:false, pixels:false, orders:false});
}

async function run(options) {
  const base = path.resolve(__dirname, '../../../build/desktop/browser-acceptance/runs');
  fs.mkdirSync(base, {recursive:true});
  const file = path.join(fs.mkdtempSync(path.join(base, 'cross-window-')), 'verification.json');
  const fixture = options.scenario?.name || options.suite || (options.pixels ? 'pixels' : options.orders ? 'orders' : 'text');
  const report = {mode:options.scenario ? 'local-scenario' : options.live ? 'live' : options.suite ? 'scripted' : 'mount-only', fixture, closePreview:!!options.closePreview, noPreview:!!options.noPreview, planned:options.attempts, attempts:[], passed:false};
  if (options.quietBatch) report.quietBatch = true;
  function save() {
    report.totals = summarize(report.attempts);
    fs.writeFileSync(file + '.tmp', JSON.stringify(report, null, 2) + '\n', {mode:0o600});
    fs.renameSync(file + '.tmp', file);
  }
  save();
  console.log(file);
  const controller = new AbortController();
  const abort = () => controller.abort();
  process.on('SIGINT', abort);
  process.on('SIGTERM', abort);
  let root, baseline, tiles, bundles;
  try {
    report.phase = 'preflight';
    assert.equal(process.platform, 'darwin', 'macOS GUI required');
    const session = execFileSync('/usr/sbin/ioreg', ['-n','Root','-d1'], {encoding:'utf8'});
    if (/"CGSSessionScreenIsLocked"=Yes/.test(session)) {
      report.issue = 'screen-locked';
      throw new Error('unlock the macOS session');
    }
    const provider = options.live ? liveProviderEnvironment(process.env) : null;
    const paths = packagedBrowserPaths();
    const resources = path.join(paths.app, 'Contents/Resources');
    report.package = await packageIdentity(paths.app);
    if (options.scenario) await options.scenario.preflight?.(report.package, paths);
    if (provider) report.provider = {name:provider.PROV, model:provider.PROV_MODEL};
    const access = execFileSync(path.join(resources, 'bin/yhc-computer'), ['--access-status'], {encoding:'utf8',timeout:10000}).trim();
    assert.equal(access, 'ready', 'Accessibility and Screen Recording required');
    baseline = dailyChrome();
    root = fs.mkdtempSync('/private/tmp/yhc-xw-');
    bundles = [paths.app, path.resolve(paths.chromiumPath, '../../..'), path.join(root, 'ReceiptWindow.app')];
    tiles = dockTiles(bundles);
    report.phase = 'compile';
    save();
    const compiled = compileReceiptFixture(root, {pixels:options.pixels});
    report.phase = 'attempts';
    for (let i = 1; i <= options.attempts && !controller.signal.aborted; i++) {
      const attempt = {index:i, passed:false};
      report.attempts.push(attempt);
      save();
      const attemptRoot = fs.mkdtempSync(path.join(root, 'case-'));
      await runAttempt({root:attemptRoot, scenario:options.scenario, paths, compiled, provider, pixels:options.pixels, orders:options.orders, suite:options.suite, closePreview:options.closePreview, noPreview:options.noPreview, quietBatch:options.quietBatch, receipt:attempt, signal:controller.signal, save});
      if (options.scenario && !attempt.passed) break;
      if (options.quietBatch && !attempt.preview?.traceVerified) break;
      if (!attempt.cleanup?.passed || ((options.closePreview || options.noPreview) && !attempt.preview?.stayedClosed)) break;
    }
    report.phase = 'package-check';
    assert.ok(samePackage(report.package,await packageIdentity(paths.app)), 'package changed');
    report.phase = 'attempts';
  } catch (error) {
    // Playwright and provider errors may contain private data. The persisted phase locates the failure.
    report.failedPhase = report.phase;
    if (report.issue === 'screen-locked') console.error('Unlock the macOS session before running window acceptance.');
    else if (report.phase === 'preflight') console.error('Check the packaged app, test Chrome, provider configuration and macOS permissions.');
  } finally {
    process.off('SIGINT', abort);
    process.off('SIGTERM', abort);
    if (root) fs.rmSync(root, {recursive:true, force:true});
    report.fixtureRemoved = !root || !fs.existsSync(root);
    try {
      if (baseline) {
        const currentChrome = dailyChrome();
        report.dailyChromePreserved = baseline.every(pid => currentChrome.includes(pid));
      }
      if (tiles) report.addedDockTiles = dockTiles(bundles).filter(tile => !tiles.includes(tile)).length;
    } finally {
      report.interrupted = controller.signal.aborted;
      const comparisonOK = !(options.closePreview || options.noPreview) || report.attempts.every(a => a.preview?.stayedClosed === true &&
        (!options.quietBatch || a.preview.traceVerified === true));
      report.passed = comparisonOK && !report.interrupted && !report.failedPhase && report.fixtureRemoved && report.dailyChromePreserved === true &&
        report.addedDockTiles === 0 && report.attempts.length === options.attempts && report.attempts.every(attempt => attempt.passed);
      save();
      console.log(JSON.stringify(report.totals));
      // The negative control must fail the unchanged business oracle.
      if (report.mode === 'scripted') {
        report.recoveryVerified = comparisonOK && !report.interrupted && !report.failedPhase && report.fixtureRemoved &&
          report.dailyChromePreserved === true && report.addedDockTiles === 0 && recoveryVerified(report.attempts);
        save();
        console.log(JSON.stringify({recoveryVerified:report.recoveryVerified}));
      }
      if (!(report.recoveryVerified ?? report.passed)) process.exitCode = 1;
    }
  }
}

if (require.main === module) main(process.argv.slice(2)).catch(error => {console.error(error.message); process.exitCode = 1;});
module.exports = { parseOptions, summarize, runScenario, runPreviewScenario };
