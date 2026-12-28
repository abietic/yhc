'use strict';

// Only synthetic local content. Both launches share one temporary profile.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { _electron } = require('playwright-core');
const { offlineWorkbenchEnvironment } = require('./workbench-panels.cjs');
const { closeElectron } = require('./packaged-cleanup.cjs');
const { packagedBrowserPaths, dailyChrome } = require('./run-packaged.cjs');
const { packageIdentity } = require('./package-identity.cjs');

const theme = { light: 'daybreak', dark: 'polar-night' };
const surface = { light: 'rgb(255, 255, 255)', dark: 'rgb(21, 29, 49)' };
const canvas = { light: 'rgb(249, 250, 252)', dark: 'rgb(16, 22, 38)' };

async function mainPage(app) {
  const page = await app.firstWindow({ timeout: 25000 });
  page.setDefaultTimeout(12000);
  await page.emulateMedia({ colorScheme: null });
  await page.locator('html[data-yhc-bootstrap=ready].native-mac').waitFor({ state: 'attached' });
  return page;
}

async function checkTheme(app, page, mode) {
  await page.waitForFunction(([name, color]) => document.documentElement.dataset.theme === name &&
    getComputedStyle(document.body).backgroundColor === color, [theme[mode], canvas[mode]]);
  const native = await app.evaluate(({ nativeTheme }) => nativeTheme.themeSource);
  assert.equal(native, mode);
  return { native, renderer: await page.locator('html').getAttribute('data-theme') };
}

async function setTheme(app, page, mode) {
  await page.locator('#settings-open').click();
  await page.getByRole('button', { name: 'Appearance & input', exact: true }).click();
  await page.locator('#setting-theme').selectOption(theme[mode]);
  await page.locator('#settings-save').click();
  await page.waitForFunction(() => document.querySelector('#settings-status').textContent.includes('Saved'));
  await page.locator('#settings-close').click();
  return checkTheme(app, page, mode);
}

async function measure(page) {
  const metrics = await page.evaluate(() => {
    const el = selector => document.querySelector(selector);
    const height = selector => el(selector).getBoundingClientRect().height;
    const composer = el('#composer');
    return {
      width: innerWidth, height: innerHeight, composer: height('#composer'), prompt: height('#prompt'),
      visible: [...document.querySelectorAll('.capability')].filter(node => node.getClientRects().length).length,
      cancel: height('#cancel'), bodyOverflow: document.body.scrollWidth - innerWidth,
      scrollOverflow: composer.scrollWidth - composer.clientWidth,
    };
  });
  assert.equal(metrics.visible, 0);
  assert.equal(metrics.cancel, 0);
  assert.equal(metrics.bodyOverflow, 0);
  assert.equal(metrics.scrollOverflow, 0);
  return metrics;
}

async function exercise(app, root, output, report) {
  const page = await mainPage(app);
  const snapshot = (target, name) => target.screenshot({
    path: path.join(output, name + '.png'), scale: 'css', animations: 'disabled',
  });
  const win = await app.browserWindow(page);
  async function resize(width, height) {
    await win.evaluate((w, size) => w.setSize(...size, false), [width, height]);
    await page.waitForFunction(w => innerWidth === w, width);
  }
  assert.equal(await app.evaluate(({ app }) => app.isPackaged), true);
  report.initial = await checkTheme(app, page, 'light');
  await resize(1220, 810);
  await snapshot(page, 'home-light');
  const workspace = path.join(root, 'project');
  fs.mkdirSync(workspace, { mode: 0o700 });
  await app.evaluate(({ dialog }, dir) => {
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] });
  }, workspace);
  await page.locator('[data-empty-action=workspace]').click();
  const text = '请帮我看看这个工作区的结构。';
  const draft = page.locator('#prompt');
  await draft.fill(text);
  report.draft = await measure(page);
  await snapshot(page, 'composer');
  const toggle = page.locator('#tools-toggle');
  await toggle.press('Enter');
  assert.equal(await toggle.getAttribute('aria-expanded'), 'true');
  assert.equal(await page.locator('.capability:visible').count(), 4);
  assert.equal(await page.locator('#browser-capability > summary:focus').count(), 1);
  await page.locator('#computer-capability > summary').press('Enter');
  await page.locator('#chat-computer').waitFor();
  await snapshot(page, 'tools');
  await page.keyboard.press('Escape');
  assert.equal(await toggle.evaluate(el => el === document.activeElement), true);
  assert.equal(await toggle.getAttribute('aria-expanded'), 'false');
  assert.equal(await draft.inputValue(), text);
  report.keyboard = true;
  const long = Array(10).fill(text).join('\n');
  await draft.fill(long);
  await resize(700, 560);
  await page.waitForFunction(h => document.querySelector('#prompt').getBoundingClientRect().height > h, report.draft.prompt);
  report.narrow = await measure(page);
  assert.equal(await draft.inputValue(), long);
  await snapshot(page, 'narrow-draft');
  await resize(1220, 810);
  await draft.fill(text);

  const server = http.createServer((req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end('<!doctype html><title>Workspace</title><h1>Local workspace</h1>');
  });
  try {
    await new Promise((resolve, reject) => server.on('error', reject).listen(0, '127.0.0.1', resolve));
    await toggle.click();
    const browser = page.locator('#browser-capability > summary');
    await browser.click();
    await page.locator('#chat-browser-port').fill(String(server.address().port));
    const [viewer] = await Promise.all([
      app.waitForEvent('window', { timeout: 24000 }), page.locator('#chat-browser-preview').click(),
    ]);
    await viewer.emulateMedia({ colorScheme: null });
    await viewer.locator('#frame.ready').waitFor({ timeout: 15000 });
    await page.waitForSelector('#chat-browser-state[data-active=true]');
    await toggle.click();
    report.collapsedVisible = await page.locator('.capability-state:visible').count();
    assert.equal(report.collapsedVisible, 0);
    await snapshot(page, 'attached');
    report.viewer = [];
    for (const mode of ['light', 'dark', 'light']) {
      const host = report.viewer.length ? await setTheme(app, page, mode) : await checkTheme(app, page, mode);
      await viewer.waitForFunction(([dark, color]) =>
        matchMedia('(prefers-color-scheme: dark)').matches === dark &&
        ['header', 'footer'].every(s => getComputedStyle(document.querySelector(s)).backgroundColor === color),
      [mode === 'dark', surface[mode]], { timeout: 4500 });
      const colors = await viewer.evaluate(() => ['header','footer'].map(s => getComputedStyle(document.querySelector(s)).backgroundColor));
      assert.equal(await viewer.locator('#frame.ready').count(), 1);
      report.viewer.push({ mode, ...host, colors });
      await snapshot(viewer, 'preview-' + report.viewer.length + '-' + mode);
    }
    await page.locator('#settings-open').click();
    await page.locator('#settings-tools').click();
    await browser.waitFor();
    assert.equal(await page.locator('.capability-state[data-active=true]:visible').count(), 1);
    assert.ok(await page.locator('#chat-browser-state[data-active=true]').isVisible());
    report.activeVisible = true;
    await snapshot(page, 'connected-tools');
    await browser.click();
    await page.locator('#chat-browser-disconnect').click();
    await page.waitForSelector('#chat-browser-state[data-active=false]', { state: 'attached' });
    await browser.click();
    await toggle.click();
    await page.locator('#browser-capability').waitFor({ state: 'hidden' });
    assert.equal(await draft.inputValue(), text);
    report.disconnect = true;
    await setTheme(app, page, 'dark');
  } finally {
    server.closeAllConnections();
    server.close();
  }
}

async function main() {
  const { app, executable, chromiumPath } = packagedBrowserPaths();
  const output = path.resolve(__dirname, '../../../build/desktop/browser-acceptance/runs');
  fs.mkdirSync(output, { recursive: true });
  const out = fs.mkdtempSync(path.join(output, 'appearance-'));
  const before = dailyChrome();
  const report = { mode: 'local-scenario', fixture: 'appearance', passed: false, package: await packageIdentity(app) };
  const root = fs.mkdtempSync('/tmp/yhc-appearance-');
  const file = path.join(out, 'appearance.json');
  console.log(file);
  try {
    const env = offlineWorkbenchEnvironment(root);
    env.BROWSER_USE_CHROMIUM_EXECUTABLE = chromiumPath;
    for (const restart of [false, true]) {
      const desktop = await _electron.launch({ executablePath: executable, env, cwd: root, timeout: 35000,
        args: ['--user-data-dir=' + path.join(root, 'profile'), '--use-mock-keychain'] });
      try {
        if (restart) report.restart = await checkTheme(desktop, await mainPage(desktop), 'dark');
        else await exercise(desktop, root, out, report);
      } finally {
        await closeElectron(desktop);
      }
    }
    assert.deepEqual(await packageIdentity(app), report.package);
    assert.deepEqual(dailyChrome(), before);
    report.dailyChromePreserved = true;
    report.passed = true;
  } finally {
    fs.rmSync(root, { recursive: true, force: true, maxRetries: 3 });
    report.fixtureRemoved = !fs.existsSync(root);
    report.passed &&= report.fixtureRemoved;
    fs.writeFileSync(file, JSON.stringify(report, null, 2) + '\n', { mode: 0o600 });
  }
}

if (require.main === module) main().catch(error => { console.error(error); process.exitCode = 1; });
