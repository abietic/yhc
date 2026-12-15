// Usage: node webui/acceptance/workbench.cjs BACKEND ELECTRON CHROME [WK_RUNNER] [--packaged]
// Install desktop's pinned playwright-core first. Receipts contain no pairing URLs.
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawn} = require('node:child_process');
const {once} = require('node:events');
const {createInterface} = require('node:readline');
const {makeIsolatedEnvironment} = require('../../desktop/scripts/unpacked_lifecycle_smoke.cjs');
const {chromium, _electron} = require('../../desktop/node_modules/playwright-core');
const root = path.resolve(__dirname, '../..');
const options = process.argv.slice(2);
const packaged = options.includes('--packaged');
const [backend, electron, chrome, wk] = options.filter(v => v !== '--packaged').map(v => path.resolve(v));
const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'yhc-workbench-accept-'));
const env = makeIsolatedEnvironment(temp);
if (!packaged) env.YHC_BIN = backend;
const violations = () => {
  window.richViolations = [];
  document.addEventListener('securitypolicyviolation', e => window.richViolations.push(e.effectiveDirective));
};
async function inspect(page, theme, check) {
  await page.emulateMedia({colorScheme:theme});
  try {
    await page.waitForSelector('html[data-yhc-bootstrap=ready]', {state:'attached', timeout:20000});
  } catch (error) {
    console.error('bootstrap', await page.evaluate(() => ({protocol:location.protocol,
      state:document.documentElement.dataset.yhcBootstrap, bridge:!!window.yhcDesktop,
      status:document.querySelector('#status')?.textContent, notice:document.querySelector('#workbench-notice-copy')?.textContent,
      csp:window.richViolations})));
    throw error;
  }
  await page.evaluate(async theme => {
    const {applyAppearance} = await import('./settings_view.mjs');
    applyAppearance({fields:{theme:{effective_value:theme === 'light' ? 'daybreak' : 'polar-night'}}});
  }, theme);
  const result = await page.evaluate(check);
  result.csp = await page.evaluate(() => window.richViolations);
  result.theme = theme;
  result.backendRead = await page.evaluate(async () => window.yhcDesktop
    ? Array.isArray((await window.yhcDesktop.api('listSessions')).sessions)
    : (await fetch('/v1/sessions')).status === 200);
  return result;
}
async function paired() {
  const proc = spawn(backend, ['serve','app','--web','--exit-on-stdin-close'], {env, stdio:['pipe','pipe','ignore']});
  try {
    const [line] = await once(createInterface({input:proc.stdout}), 'line', {signal:AbortSignal.timeout(12000)});
    const url = JSON.parse(line).web_url;
    if (new URL(url).hostname !== '127.0.0.1' || !new URL(url).hash.startsWith('#pair=')) throw Error('Missing pairing');
    return {proc,url};
  } catch (error) { proc.stdin.end(); throw error; }
}
async function stopWeb(web) {
  if (!web || web.proc.exitCode !== null || web.proc.signalCode) return;
  const exit = once(web.proc, 'exit');
  const timeout = setTimeout(() => web.proc.kill('SIGTERM'), 5000);
  try { web.proc.stdin.end(); await exit; }
  finally { clearTimeout(timeout); }
}
async function run() {
  const {inspectRichText} = await import('./richtext.mjs');
  const check = '(async () => (' + inspectRichText.toString() + ')((await import("./markdown.mjs")).renderMessageContent))()';
  const results = {};
  let app;
  let browser;
  let web;
  try {
    app = await _electron.launch({executablePath:electron, args:[...(packaged ? [] : [path.join(root, 'desktop')]), '--user-data-dir=' + path.join(temp,'electron')], env});
    const page = await app.firstWindow();
    page.on('pageerror', err => console.error('desktop page error:', err.message));
    await page.waitForURL(url => url.pathname.endsWith('/index.html'), {timeout:15000});
    await page.context().addInitScript(violations);
    await page.reload({waitUntil:'domcontentloaded'});
    results.electron = [];
    for (const theme of ['light','dark']) results.electron.push(await inspect(page, theme, check));
    await app.close(); app = null;
    web = await paired();
    browser = await chromium.launch({executablePath:chrome, headless:true, env});
    const context = await browser.newContext();
    await context.addInitScript(violations);
    const pairedPage = await context.newPage();
    await pairedPage.goto(web.url);
    results.pairedWeb = [];
    for (const theme of ['light','dark']) results.pairedWeb.push(await inspect(pairedPage, theme, check));
    await browser.close(); browser = null;
    await stopWeb(web); web = null;
    if (wk) {
      results.wkwebview = [];
      for (const theme of ['light','dark']) {
        web = await paired();
        const native = spawn(wk, [theme], {stdio:['pipe','pipe','inherit'], env});
        const chunks = [];
        native.stdout.on('data', c => chunks.push(c));
        const exited = once(native,'exit');
        native.stdin.end(JSON.stringify({url:web.url, expression:check, init:'('+violations.toString()+')()'}));
        const [code] = await exited;
        if (code !== 0) throw new Error('WKWebView harness exited ' + code);
        results.wkwebview.push(JSON.parse(Buffer.concat(chunks)));
        await stopWeb(web); web = null;
      }
    }
    return results;
  } finally {
    if (browser) await browser.close();
    if (app) await app.close();
    await stopWeb(web);
  }
}
run().then(result => {
  process.stdout.write(JSON.stringify(result, null, 2) + '\n');
  const distinctThemes = Object.values(result).every(([light, dark]) =>
    light.drawings?.[0]?.background !== dark.drawings?.[0]?.background &&
    light.drawings?.[0]?.labelColor !== dark.drawings?.[0]?.labelColor);
  if (!distinctThemes || !Object.values(result).flat().every(r => r.passed && !r.csp?.length && r.dark === (r.theme === 'dark') && r.backendRead !== false)) process.exitCode = 1;
}).catch(error => { console.error(String(error.message).replace(/#pair=[^\s]+/g, '#pair=…')); process.exitCode = 1; })
  .finally(() => fs.rmSync(temp, {recursive:true, force:true}));
