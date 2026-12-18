'use strict';

// Local-only, disposable builds. Never add a test profile or a command to the shipped binary.
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { exercise } = require('./plugin-scenario.cjs');
const { runScenario } = require('./run-cross-window.cjs');

const backend = 'Contents/Resources/bin/yhc';
const goEnv = {...process.env, GOOS:'darwin', GOARCH:process.arch === 'arm64' ? 'arm64' : 'amd64', CGO_ENABLED:'0'};
const hash = data => createHash('sha256').update(data).digest('hex');

function patchOnce(source, marker, replacement) {
  assert.equal(source.split(marker).length, 2, 'overlay requires exactly one insertion point');
  return source.replace(marker, () => replacement);
}

function overlay(dir, project) {
  const replace = {};
  function add(name, source) {
    assert.ok(!fs.existsSync(name), 'unexpected overlay collision');
    replace[path.resolve(name)] = source;
  }
  function patch(name, marker, replacement) {
    const dest = path.join(dir, path.basename(name));
    fs.writeFileSync(dest, patchOnce(fs.readFileSync(name, 'utf8'), marker, replacement));
    replace[path.resolve(name)] = dest;
  }
  patch('cmd/yhc/main.go', 'cmd.ExecuteContext(ctx)', 'cmd.ExecuteWithProfile(ctx, cmd.FixtureProfile())');
  patch('cmd/yhc/cmd/serve_app.go', 'return queryEngine, nil',
    'go fixtureProbe(queryEngine, engineConfig.ToolRegistry, input.CWD)\n\t\treturn queryEngine, nil');
  add('cmd/yhc/cmd/acceptance_probe.go', path.join(__dirname, 'testdata/pluginhost/host.go'));
  if (project) {
    const init = path.join(dir, 'init.go');
    fs.writeFileSync(init, 'package cmd\nimport "github.com/abietic/yhc/engine"\nfunc init() { projectCheck = engine.FixtureProjectCheck }\n');
    add('cmd/yhc/cmd/acceptance_project.go', init);
    add('engine/acceptance_project.go', path.join(__dirname, 'testdata/project/project.go'));
  }
  const file = path.join(dir, 'overlay.json');
  fs.writeFileSync(file, JSON.stringify({Replace:replace}));
  return file;
}

function dependencies(flags) {
  const deps = execFileSync('go', ['list','-deps','-tags','desktop_slim',...flags,'./cmd/yhc'],
    {env:goEnv, encoding:'utf8'}).trim().split('\n');
  const prefix = 'github.com/abietic/yhc/examples/plugins/';
  return deps.filter(name => name.startsWith(prefix)).map(name => name.slice(prefix.length)).sort();
}

function inventory(app) {
  const entries = [];
  function visit(dir) {
    for (const name of fs.readdirSync(path.join(app, dir)).sort()) {
      const key = path.join(dir, name);
      const file = path.join(app, key);
      const stat = fs.lstatSync(file);
      if (stat.isDirectory()) visit(key);
      else if (stat.isSymbolicLink()) entries.push([key,'link',fs.readlinkSync(file)]);
      else {
        assert.ok(stat.isFile());
        if (key !== backend) entries.push([key, stat.mode, hash(fs.readFileSync(file))]);
      }
    }
  }
  visit('');
  const binary = path.join(app, backend);
  assert.equal(fs.realpathSync(binary), binary);
  return {backendSHA256:hash(fs.readFileSync(binary)), restSHA256:hash(JSON.stringify(entries)), entries:entries.length};
}

function build(dir, version, flags) {
  const pkg = 'github.com/abietic/yhc/internal/buildinfo';
  const ldflags = ['-s -w', '-X '+pkg+'.Version='+version.version, '-X '+pkg+'.Commit='+version.commit,
    '-X '+pkg+'.BuildTime='+version.build_time, '-X '+pkg+'.Modified='+(flags.length > 0)].join(' ');
  const binary = path.join(dir, 'backend');
  execFileSync('go', ['build',...flags,'-trimpath','-tags','desktop_slim','-ldflags',ldflags,'-o',binary,'./cmd/yhc/'],
    {env:goEnv, stdio:'inherit'});
  return binary;
}

async function trial(original, version, baseline, project) {
  const dir = fs.mkdtempSync('/private/tmp/yhc-plugins-');
  try {
    const flags = ['-overlay', overlay(dir, project)];
    const linked = dependencies(flags);
    assert.deepEqual(linked, ['project-turns','scoped-contributions']);
    const binary = build(dir, version, flags);
    const app = path.join(dir, 'YHC.app');
    fs.cpSync(original, app, {recursive:true, verbatimSymlinks:true});
    const target = path.join(app, backend);
    assert.equal(fs.realpathSync(target), target);
    fs.renameSync(binary, target);
    const copy = inventory(app);
    assert.equal(copy.restSHA256, baseline.restSHA256);
    assert.notEqual(copy.backendSHA256, baseline.backendSHA256);
    process.env.YHC_ACCEPTANCE_APP = app;
    await runScenario({
      name:project ? 'project' : 'plugins',
      preflight(info) {
        assert.ok(info.modified === true && info.commit === version.commit && info.backendSHA256 === copy.backendSHA256);
        info.comparison = {baseline, linked, backendOnly:true};
      },
      exercise:ctx => exercise(ctx, project),
    }, project ? 1 : 2);
  } finally {
    process.env.YHC_ACCEPTANCE_APP = original;
    fs.rmSync(dir, {recursive:true, force:true});
  }
}

function verifyDefaultPackage() {
  assert.equal(process.platform, 'darwin');
  assert.ok(path.isAbsolute(process.env.YHC_ACCEPTANCE_APP || ''), 'set YHC_ACCEPTANCE_APP');
  const app = fs.realpathSync(process.env.YHC_ACCEPTANCE_APP);
  const git = (...args) => execFileSync('git', args, {encoding:'utf8'}).trim();
  assert.equal(git('status','--porcelain'), '', 'clean checkout required');
  const commit = git('rev-parse','HEAD');
  const info = JSON.parse(execFileSync(path.join(app, backend), ['version','--output-format','json']));
  assert.ok(info.modified === false && info.commit === commit && info.arch === goEnv.GOARCH);
  assert.match(info.version, /^[0-9A-Za-z.+-]+$/);
  assert.match(info.build_time, /^[0-9T:+Z-]+$/);
  const original = inventory(app);
  const baseline = {...original, linked:dependencies([])};
  assert.deepEqual(baseline.linked, []);
  const dir = fs.mkdtempSync('/private/tmp/yhc-baseline-');
  try {
    const rebuilt = build(dir, info, []);
    assert.equal(hash(fs.readFileSync(rebuilt)), original.backendSHA256, 'default build does not match package');
    baseline.reproduced = true;
  } finally {
    fs.rmSync(dir, {recursive:true, force:true});
  }
  return {app, info, original, baseline};
}

async function main() {
  const {app, info, original, baseline} = verifyDefaultPackage();
  await trial(app, info, baseline, false);
  if (!process.exitCode) await trial(app, info, baseline, true);
  assert.deepEqual(inventory(app), original);
}

if (require.main === module) main().catch(error => {console.error(error.message); process.exitCode = 1;});
module.exports = { patchOnce, verifyDefaultPackage };
