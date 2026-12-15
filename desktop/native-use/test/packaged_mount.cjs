#!/usr/bin/env node
// Called with the synthetic document and matching window token from the native fixture.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {spawn} = require('node:child_process');
const {once} = require('node:events');
const {createInterface} = require('node:readline');
const {setTimeout: delay} = require('node:timers/promises');
const {makeIsolatedEnvironment, activeTurnFixtureEnvironment} = require('../../scripts/unpacked_lifecycle_smoke.cjs');

async function check(app, document, window) {
  const resources = path.join(app, 'Contents/Resources');
  const bin = path.join(resources, 'bin');
  const {browserControl, previewFrame} = require(path.join(resources, 'chat-browser/browser_control.cjs'));
  const root = fs.mkdtempSync('/private/tmp/yhc-mount-');
  const env = activeTurnFixtureEnvironment(makeIsolatedEnvironment(root), 'http://127.0.0.1:1');
  const records = {};
  const proc = spawn(path.join(bin, 'yhc'), ['serve', 'app', '--exit-on-stdin-close'], {
    cwd: root, stdio: ['pipe', 'pipe', 'ignore'], env: {...env, YHC_DESKTOP_COMPUTER_HELPER: path.join(bin, 'yhc-computer'),
      YHC_DESKTOP_TEXTEDIT_HELPER: path.join(bin, 'yhc-textedit'), YHC_DESKTOP_BROWSER_FLOATING: '1'},
  });
  const exited = once(proc, 'exit');
  const lines = createInterface({input: proc.stdout});
  const timer = setTimeout(() => proc.kill('SIGTERM'), 45_000);
  try {
    const [line] = await Promise.race([once(lines, 'line'), exited.then(() => { throw Error('bootstrap exited'); })]);
    const {url, token} = JSON.parse(line);
    assert.equal(new URL(url).hostname, '127.0.0.1');
    async function api(route, method = 'GET', body) {
      const r = await fetch(url + route, {method, headers: {Authorization: 'Bearer ' + token, 'Content-Type':'application/json'},
        body: body && JSON.stringify(body), signal: AbortSignal.timeout(5000)});
      assert.ok(r.ok, method + ' ' + r.status);
      return r.json();
    }
    const {workspace_handle} = await api('/v1/workspaces', 'POST', {cwd: root});
    const {id} = await api('/v1/sessions', 'POST', {workspace_handle});
    const cap = '/v1/sessions/' + encodeURIComponent(id) + '/capabilities/computer-use';
    for (const target of [{kind:'computer', window}, {kind:'textedit', document}]) {
      const mount = await api(cap, 'POST', target);
      let current = mount;
      const until = Date.now() + 8000;
      while (current.state === 'connecting' && Date.now() < until) {
        await delay(50);
        current = await api(cap);
      }
      assert.equal(current.state, target.kind === 'computer' ? 'ready' : 'active');
      assert.equal(current.floating, true);
      const handle = await browserControl(current.directory, 'status', undefined, target.kind);
      const frame = await previewFrame(current.directory, handle, target.kind);
      if (target.kind === 'computer') {
        const paused = await api(cap, 'PATCH', {id:current.id, epoch:current.epoch, action:'pause'});
        assert.equal(paused.state, 'paused');
        const resumed = await api(cap, 'PATCH', {id:current.id, epoch:paused.epoch, action:'resume'});
        assert.equal(resumed.state, 'ready');
      }
      const disconnected = await api(cap, 'DELETE', {id:current.id});
      assert.equal(disconnected.state, 'none');
      for (let i = 0; i < 80 && fs.existsSync(current.directory); i++) await delay(50);
      assert.equal(fs.existsSync(current.directory), false);
      records[target.kind] = {state:current.state, floatingPreview:[frame.width,frame.height], disconnected:true, controlDirectoryRemoved:true};
      if (target.kind === 'computer') records.computer.gatePauseResume = true;
    }
  } finally {
    lines.close();
    proc.stdin.end();
    const force = setTimeout(() => proc.kill('SIGKILL'), 5000);
    try { const [code] = await exited; assert.equal(code, 0, 'packaged server exit'); }
    finally { clearTimeout(force); clearTimeout(timer); fs.rmSync(root, {recursive:true, force:true}); }
  }
  return records;
}

if (require.main === module) check(...process.argv.slice(2)).then(records => console.log(JSON.stringify(records))).catch(err => {
  console.error(err.message); process.exitCode = 1;
});
