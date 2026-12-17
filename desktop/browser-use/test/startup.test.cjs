'use strict';

const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { test } = require('node:test');

// Node also runs plain .cjs files under test/ when invoked without file names.
// Include those paths so helper code cannot silently acquire its own launcher.
const entries = fs.readdirSync(__dirname).filter(name => name.endsWith('.cjs') && name !== path.basename(__filename));

for (const [fault, reason, sessions, previews, closed] of [
  ['listen', 'injected EPERM on listen', 0, 0, 1],
  ['session', 'injected session startup failure', 1, 0, 2],
  ['preview', 'injected preview SIGABRT', 1, 1, 2],
]) {
  test('browser suite stops after failed ' + fault + ' setup', t => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'yhc-test-startup-'));
    t.after(() => fs.rmSync(tmp, { recursive:true, force:true }));
    const env = { ...process.env, TMPDIR:tmp, YHC_STARTUP_FAULT:fault,
      BROWSER_USE_CHROMIUM_EXECUTABLE:path.join(tmp, 'no-browser') };
    delete env.NODE_TEST_CONTEXT;
    const child = spawnSync(process.execPath, [
      '--require', '../test-support/inject-startup.cjs', '--test', '--test-reporter=tap',
      '--test-name-pattern=operator can finish typing|keyboard caret follows',
      ...entries,
    ], { cwd:__dirname, env, encoding:'utf8', timeout:15000 });
    assert.ifError(child.error);
    const report = child.stdout + child.stderr;
    assert.equal(child.status, 1, report);
    assert.equal(report.split('session-attempt').length - 1, sessions);
    assert.equal(report.split('preview-attempt').length - 1, previews);
    assert.equal(report.split('listener-closed').length - 1, closed);
    assert.ok(report.includes(reason), report);
    assert.match(report, /operator can finish typing before resume/);
    assert.match(report, /keyboard caret follows the scaled page/);
    assert.match(report, /# pass 0\b/);
    assert.deepEqual(fs.readdirSync(tmp), []);
  });
}
