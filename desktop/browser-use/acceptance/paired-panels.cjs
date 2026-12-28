'use strict';

const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const {_electron, chromium} = require('playwright');
const {withCleanup} = require('./paired-diagnostics.cjs');
const {closeElectron} = require('./packaged-cleanup.cjs');
const {holdCatalog} = require('./panel-refresh.cjs');

// Only examine children of this disposable desktop. Neither the one-time URL
// nor local process and session identifiers are written to the receipt.
function listenerFor(desktopPID, origin) {
  const {hostname, port} = new URL(origin);
  assert.ok(hostname === '127.0.0.1' && /^\d+$/.test(port));
  const output = (file, args) => execFileSync(file, args,
    {encoding:'utf8', stdio:['ignore','pipe','ignore'], timeout:5000}).trim();
  const children = output('/usr/bin/pgrep',['-P',String(desktopPID),'-x','yhc']).split(/\s+/);
  assert.equal(children.length,1);
  const pid = Number(children[0]);
  assert.ok(Number.isInteger(pid) && pid > 1);
  const sockets = output('/usr/sbin/lsof',['-nP','-a','-p',String(pid),'-iTCP:'+port,'-sTCP:LISTEN','-Fn']);
  assert.ok(sockets.split('\n').includes('n'+hostname+':'+port));
  return pid;
}

const projects = ['alpha','beta'];
const surfaces = ['Desktop','Web'];
const active = page => page.locator('.session-row.active').getAttribute('data-session-id');
const tab = page => page.getByRole('tab',{name:'Session facts',exact:true});
const draft = (i,j) => surfaces[i]+' 独立草稿 '+projects[j];

async function createSessions(desktop, page, root) {
  const ids = [];
  for (const project of projects) {
    const workspace = path.join(root,project);
    fs.mkdirSync(workspace);
    await desktop.evaluate(({dialog},file) => {
      dialog.showOpenDialog = async () => ({canceled:false,filePaths:[file]});
    },workspace);
    await page.locator(ids.length ? '#new-session' : '[data-empty-action=workspace]').click();
    await page.waitForFunction(old => {
      const id = document.querySelector('.session-row.active')?.dataset.sessionId;
      return id && !old.includes(id);
    },ids);
    ids.push(await active(page));
    await page.locator('#prompt:enabled').waitFor();
  }
  return ids;
}

async function facts(page, project, id) {
  assert.equal(await tab(page).getAttribute('aria-selected'),'true');
  const values = await page.locator('.contributed-panel-facts:visible dd').allTextContents();
  assert.deepEqual(values.slice(0,2),[project,id]);
}

async function exercise({root, desktop, pages, ids, cli, environment, verifyListener, browser, transition, diagnostics}) {
  const plugin = path.join(root,'session-facts');
  fs.cpSync(path.resolve(__dirname,'../../../examples/plugins/session-facts'),plugin,{recursive:true});
  const file = path.join(plugin,'plugin.json'), good = fs.readFileSync(file);
  const command = (verb,name) => execFileSync(cli,['plugins',verb,name,'--output-format','json'],
    {cwd:path.join(root,projects[0]), env:environment, stdio:'ignore', timeout:20_000});
  const observations = [], switches = [], returns = [];
  async function checkReturn(page,i,j) {
    const prompt = page.locator('#prompt');
    const snapshot = () => prompt.evaluate(n => ({
      focused:document.activeElement === n, range:[n.selectionStart,n.selectionEnd],
    }));
    // Traverse the actual tab order. Do not focus or set a range on the
    // textarea until both the first keystroke and the mouse control ran.
    await page.locator('#send').focus();
    for (let n=0; n<20 && !(await snapshot()).focused; n++) await page.keyboard.press('Shift+Tab');
    const keyboard = await snapshot();
    assert.deepEqual(keyboard,{focused:true,range:[1,3]});
    const original = draft(i,j);
    await page.keyboard.press('z');
    const firstInput = await prompt.inputValue() === original.slice(0,1)+'z'+original.slice(3);
    assert.ok(firstInput);
    // Reset only the scratch text. Leave the second session's saved 1–3
    // untouched, and return there by mouse before restoring this test step.
    await prompt.fill(original);
    await page.locator('[data-session-id="'+ids[1-j]+'"] .session-select').click();
    assert.equal(await active(page),ids[1-j]);
    assert.equal(await prompt.inputValue(),draft(i,1-j));
    assert.equal((await snapshot()).focused,false);
    await prompt.click({position:{x:8,y:12}});
    const mouse = await snapshot();
    assert.deepEqual(mouse,{focused:true,range:[0,0]});
    await page.locator('[data-session-id="'+ids[j]+'"] .session-select').click();
    assert.equal(await active(page),ids[j]);
    assert.equal(await prompt.inputValue(),original);
    assert.equal((await snapshot()).focused,false);
    returns.push({surface:surfaces[i],keyboard,firstInput,mouse});
  }
  async function select(page,i,j,step) {
    await page.locator('[data-session-id="'+ids[j]+'"] .session-select').click();
    assert.equal(await active(page),ids[j]);
    if (!step) {
      if (!await page.locator('#inspector').isVisible()) await page.locator('#inspector-toggle').click();
      return;
    }
    // Measure natural selection before any fill, focus or setSelectionRange.
    const before = await page.locator('#prompt').evaluate(n => ({
      value:n.value, focused:document.activeElement === n, selection:[n.selectionStart,n.selectionEnd],
    }));
    assert.equal(before.value, step === 'restored' ? draft(i,j) : '');
    switches.push({step,surface:surfaces[i],draftMatches:true,focused:before.focused,selection:before.selection});
    assert.equal(before.focused,false);
    if (step === 'restored') await checkReturn(page,i,j);
    await prepare(page,i,j,step === 'restored');
  }
  async function prepare(page,i,j,restored = false) {
    const prompt = page.locator('#prompt');
    if (!restored) {
      assert.equal(await prompt.inputValue(),'');
      await prompt.fill(draft(i,j));
    }
    await prompt.evaluate(n => { n.focus(); n.setSelectionRange(1,3); });
  }
  async function check(step,swapped) {
    const stale = step === 'damaged', disabled = step === 'disabled';
    for (const [i,page] of pages.entries()) {
      const j = swapped ? 1-i : i;
      await page.waitForFunction(text => document.querySelector('#panel-refresh-status')?.textContent === text,
        stale ? '面板刷新失败，正在显示上次结果。' : '');
      assert.equal(await page.locator('#panel-refresh-status').isVisible(),stale);
      if (disabled) {
        await tab(page).waitFor({state:'detached'});
        await page.locator('#activity-tab[aria-selected=true]').waitFor();
      } else await facts(page,projects[j],ids[j]);
      assert.equal(await active(page),ids[j]);
      assert.ok(await page.locator('#prompt').evaluate((n,v) => document.activeElement === n &&
        n.value === v && n.selectionStart === 1 && n.selectionEnd === 3,draft(i,j)));
      if (i) assert.ok(await page.evaluate(() => !window.yhcDesktop && ['browser','computer'].every(k =>
        document.getElementById('chat-'+k).hidden && document.getElementById('chat-'+k+'-state').dataset.active !== 'true')));
      observations.push({step,surface:surfaces[i],project:projects[j],sessionMatches:true,
        activeTab:disabled ? 'Activity' : 'Session facts',stale,ownDraftAndFocus:true,selection:[1,3],
        ...(i ? {noDesktopBridge:true} : {})});
    }
    verifyListener(step);
  }
  for (const [i,page] of pages.entries()) await select(page,i,i);
  command('install',plugin);
  if (transition) {
    const {transitions} = require('./paired-transition.cjs');
    const checks = [];
    const modes = transition === 'wait' ? ['release','timeout','edit'] : [null];
    for (const mode of modes) {
      checks.push(...await transitions({
        pages,desktop,ids,command,file,good,verifyListener,tab,facts,projects,select,draft,mode,diagnostics,
      }));
    }
    await browser.close();
    assert.ok(pages[1].isClosed() && !browser.isConnected());
    await facts(pages[0],projects[0],ids[0]);
    verifyListener('web-closed');
    return {checks,webClosed:true,desktopResponsive:true};
  }
  for (const [i,page] of pages.entries()) {
    await tab(page).click();
    await prepare(page,i,i);
  }
  await check('installed',false);
  const gates = [];
  try {
    for (const host of [desktop,pages[1]]) gates.push(await holdCatalog(host));
    await Promise.all(gates.map(g => g.wait()));
    for (const [i,page] of pages.entries()) await select(page,i,1-i,'swapped');
    await check('swapped',true);
  } finally {
    await Promise.all(gates.map(g => g.release()));
  }
  await check('released',true);
  fs.writeFileSync(file,'{');
  await check('damaged',true);
  fs.writeFileSync(file,good);
  await check('repaired',true);
  for (const [i,page] of pages.entries()) await select(page,i,i,'restored');
  await check('restored',false);
  command('disable','session-facts');
  await check('disabled',false);

  // A Web disconnect must not close the desktop's server. This time remove
  // the selected panel while the tab itself owns focus.
  await browser.close();
  assert.ok(pages[1].isClosed() && !browser.isConnected());
  const page = pages[0];
  command('enable','session-facts');
  await tab(page).click();
  await facts(page,projects[0],ids[0]);
  await tab(page).focus();
  command('disable','session-facts');
  await tab(page).waitFor({state:'detached'});
  await page.locator('#activity-tab[aria-selected=true]:focus').waitFor();
  assert.equal(await active(page),ids[0]);
  assert.equal(await page.locator('#prompt').inputValue(),draft(0,0));
  verifyListener('web-closed');
  return {observations,switches,returns,realResponsesReleasedAfterSwitch:gates.length,
    webClosed:true,desktopResponsive:true,fallbackFocused:true};
}

async function pairedPanels({executable,chromiumPath,cli,offlineWorkbenchEnvironment,transition = false,diagnostics = {}}) {
  const root = fs.mkdtempSync('/private/tmp/yhc-panel-pair-');
  let desktop, browser, backendPID, page;
  Object.assign(diagnostics,{start:performance.now(),step:'launch',groups:[],cleanup:{}});
  const result = await withCleanup(diagnostics, async () => {
    const environment = offlineWorkbenchEnvironment(root);
    assert.equal(environment.HOME,path.join(root,'home'));
    desktop = await _electron.launch({executablePath:executable,env:environment,cwd:root,timeout:35_000,
      args:['--user-data-dir='+path.join(root,'profile'),'--use-mock-keychain']});
    page = await desktop.firstWindow();
    page.setDefaultTimeout(16_000);
    await (await desktop.browserWindow(page)).evaluate(w => w.setSize(1520,980,false));
    await page.setViewportSize({width:1520,height:980});
    await page.locator('html[data-yhc-bootstrap=ready].native-mac').waitFor({state:'attached'});
    const ids = await createSessions(desktop,page,root);
    await desktop.evaluate(({shell}) => { shell.openExternal = async url => { globalThis.testPair = url; }; });
    assert.ok(await page.evaluate(() => window.yhcDesktop.openWeb()));
    const pair = await desktop.evaluate(() => {
      const link = globalThis.testPair;
      delete globalThis.testPair;
      return link;
    });
    const {origin,hash,protocol} = new URL(pair);
    assert.ok(protocol === 'http:' && hash.startsWith('#pair=') && hash.length > 6);
    const pid = desktop.process().pid;
    backendPID = listenerFor(pid,origin);
    browser = await chromium.launch({executablePath:chromiumPath,headless:!transition,env:environment,args:['--use-mock-keychain']});
    const web = transition ? await (await browser.newContext({viewport:{width:1520,height:980}})).newPage() :
      await browser.newPage({viewport:{width:1520,height:980}});
    web.setDefaultTimeout(16_000);
    await web.goto(pair);
    await web.locator('html[data-yhc-bootstrap=ready]').waitFor({state:'attached'});
    const verified = [];
    function verifyListener(step) {
      if (step !== 'web-closed') {
        const url = new URL(web.url());
        assert.ok(url.origin === origin && !url.hash);
      }
      assert.equal(listenerFor(pid,origin),backendPID);
      verified.push(step);
    }
    verifyListener('paired');
    diagnostics.step = 'exercise';
    const result = await exercise({root,desktop,pages:[page,web],ids,cli,environment,verifyListener,browser,transition,diagnostics});
    result.sharedListener = verified;
    result.pairFragmentCleared = true;
    return result;
  },{
    browser:async () => {
      if (!browser) return null;
      if (browser.isConnected()) await browser.close();
      assert.ok(!browser.isConnected());
    },
    desktop:async () => {
      if (!desktop) return null;
      await closeElectron(desktop);
      if (!page) return null;
      assert.ok(page.isClosed());
    },
    fixture:() => {
      fs.rmSync(root,{recursive:true,force:true,maxRetries:3});
      assert.ok(!fs.existsSync(root));
    },
    backend:() => {
      if (!backendPID) return null;
      assert.throws(() => process.kill(backendPID,0),{code:'ESRCH'});
    },
  }).finally(() => {
    diagnostics.elapsedMs = Math.round(performance.now()-diagnostics.start);
    delete diagnostics.start;
    delete diagnostics.step;
  });
  return {...result,backendExited:true,fixtureRemoved:true};
}

module.exports = {pairedPanels};
