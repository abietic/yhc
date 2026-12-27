'use strict';

// Explicit macOS acceptance only. No installed user profile, live provider or extension.
const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const { once } = require('node:events');
const fs = require('node:fs');
const path = require('node:path');
const { createInterface } = require('node:readline');
const { chromium } = require('playwright');
const { runHeavy } = require('../../scripts/heavy_workbench_acceptance.cjs');
const { activeTurnFixtureEnvironment, makeIsolatedEnvironment } = require('../../scripts/unpacked_lifecycle_smoke.cjs');
const { packagedBrowserPaths } = require('./run-packaged.cjs');
const { verifyDefaultPackage } = require('./plugin-packages.cjs');
const { packageIdentity, samePackage } = require('./package-identity.cjs');
const { desktopPanels, panelRefresh } = require('./panel-refresh.cjs');

// Local workbench scenarios need a complete provider configuration at startup.
// Neither the appearance probe nor the paired Web panel probe runs a turn.
function offlineWorkbenchEnvironment(root) {
  const isolated = makeIsolatedEnvironment(root);
  return activeTurnFixtureEnvironment(isolated, 'http://127.0.0.1:1');
}

async function webPanels({app, chromiumPath, cli}) {
  const root = fs.mkdtempSync('/private/tmp/yhc-paired-web-');
  let server, browser;
  try {
    const environment = offlineWorkbenchEnvironment(root);
    const workspace = path.join(root,'workspace');
    fs.mkdirSync(workspace);
    server = spawn(path.join(app,'Contents/Resources/bin/yhc'), ['serve','app','--web','--exit-on-stdin-close'],
      {cwd:workspace, env:environment, stdio:['pipe','pipe','ignore']});
    const lines = createInterface({input:server.stdout});
    const [line] = await once(lines,'line',{signal:AbortSignal.timeout(15_000)});
    const {url,token,web_url} = JSON.parse(line);
    assert.ok(web_url && token && new URL(url).hostname === '127.0.0.1');
    async function post(resource, data) {
      const response = await fetch(url + '/v1/' + resource, {
        method:'POST', headers:{Authorization:'Bearer ' + token, 'Content-Type':'application/json'},
        body:JSON.stringify(data), signal:AbortSignal.timeout(10_000), redirect:'error',
      });
      assert.ok(response.ok);
      return response.json();
    }
    const {workspace_handle} = await post('workspaces',{cwd:workspace});
    assert.ok(workspace_handle);
    const {id:sessionID} = await post('sessions',{workspace_handle});
    const other = path.join(root,'other-project');
    fs.mkdirSync(other);
    const second = await post('workspaces',{cwd:other});
    const {id:otherID} = await post('sessions',{workspace_handle:second.workspace_handle});
    assert.ok(sessionID && otherID && sessionID !== otherID);
    const pairing = (await post('auth/browser-pairing')).web_url;
    assert.equal(new URL(pairing).origin,url);
    browser = await chromium.launch({executablePath:chromiumPath,headless:true,env:environment,args:['--use-mock-keychain']});
    const page = await browser.newPage({viewport:{width:1520,height:980}});
    let latest;
    page.on('response', res => {
      if (res.url() === url+'/v1/workbench/panels' && res.ok()) latest = res.json().catch(() => null);
    });
    await page.goto(pairing);
    await page.waitForSelector('html[data-yhc-bootstrap=ready]',{timeout:20_000});
    assert.ok(!new URL(page.url()).hash);
    await page.locator('[data-session-id="'+sessionID+'"] .session-select').click({timeout:8000});
    if (!await page.locator('#inspector').isVisible()) await page.locator('#inspector-toggle').click();
    const panel = await panelRefresh({page, root, workspace, environment, cli, sessionID, otherID, latestWeb:() => latest});
    return {panel, oneTimePairing:true, noDesktopBridge:true, actionPanelsHidden:true};
  } finally {
    try {
      await browser?.close();
    } finally {
      try {
        if (server?.pid && server.exitCode === null && !server.signalCode) {
          const closed = once(server,'exit');
          const timer = setTimeout(() => server.kill('SIGKILL'),10_000);
          try { server.stdin.end(); assert.equal((await closed)[0],0); }
          finally { clearTimeout(timer); }
        }
      } finally { fs.rmSync(root,{recursive:true,force:true,maxRetries:3}); }
    }
  }
}

async function main() {
  const args = process.argv.slice(2);
  if (args.length && (args.length !== 1 || !['--paired','--paired-transition','--paired-wait'].includes(args[0]))) throw new Error('expected --paired, --paired-transition, --paired-wait or no arguments');
  const {app, executable, chromiumPath} = packagedBrowserPaths();
  const {baseline} = verifyDefaultPackage();
  const identity = await packageIdentity(app);
  assert.equal(identity.backendSHA256,baseline.backendSHA256);
  const cli = path.resolve('build/darwin-' + identity.arch,'yhc');
  const version = JSON.parse(execFileSync(cli,['version','--output-format','json']));
  assert.equal(version.commit,identity.commit);
  assert.equal(version.modified,false);
  assert.equal(version.arch,identity.arch);
  const base = path.resolve('build/desktop/browser-acceptance/runs');
  fs.mkdirSync(base,{recursive:true});
  const dir = fs.mkdtempSync(path.join(base,'workbench-'));
  async function record(fixture, run) {
    const file = path.join(dir,fixture+'.json');
    const report = {mode:'workbench',fixture,package:identity,defaultReproduced:baseline.reproduced,
      linked:baseline.linked,cliCommit:version.commit,passed:false};
    console.log(file);
    try {
      assert.ok(samePackage(identity,await packageIdentity(app)));
      report.result = await run(report);
      report.cleaned = true;
      assert.ok(samePackage(identity,await packageIdentity(app)), 'package changed');
      report.passed = true;
    } catch (error) {
      if (error.cause?.boundsFailure) report.boundsFailure = error.cause.boundsFailure;
      throw error;
    } finally {
      fs.writeFileSync(file,JSON.stringify(report,null,2)+'\n',{mode:0o600,flag:'wx'});
    }
  }
  if (args.length) {
    const {pairedPanels} = require('./paired-panels.cjs');
    const transition = args[0] === '--paired-wait' ? 'wait' : args[0] === '--paired-transition';
    return record(transition === 'wait' ? 'wait' : transition ? 'transition' : 'paired', report => {
      report.diagnostics = {};
      return pairedPanels({executable,chromiumPath,cli,offlineWorkbenchEnvironment,transition,diagnostics:report.diagnostics});
    });
  }
  await record('desktop', () => runHeavy({app:executable,cli,selection:'cross',mode:'virtualized',require60FPS:false},
    async ctx => desktopPanels({...ctx,cli})));
  await record('web', () => webPanels({app,chromiumPath,cli}));
}

module.exports = { offlineWorkbenchEnvironment };

if (require.main === module) main().catch(error => {
  // Never print browser errors with a pairing URL, a title or a credential.
  const at = error.stack?.match(/(workbench-panels|paired-panels|paired-transition|paired-diagnostics|paired-wait|panel-refresh|heavy_workbench_acceptance|plugin-packages)\.cjs:\d+/);
  console.error('workbench acceptance failed',at?.[0] || 'preflight');
  process.exitCode = 1;
});
