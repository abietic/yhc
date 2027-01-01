'use strict';

// The operator and target share one macOS application but not a field editor.
// Use the packaged stdio MCP and the real picker, never global keystrokes.
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { once } = require('node:events');
const fs = require('node:fs');
const path = require('node:path');
const { setTimeout: delay } = require('node:timers/promises');
const { Client } = require('@modelcontextprotocol/sdk/client/index.js');
const { StdioClientTransport } = require('@modelcontextprotocol/sdk/client/stdio.js');
const { chooseReceiptWindow, startReceiptFixture } = require('./cross-window-fixture.cjs');
const { until } = require('./packaged-cleanup.cjs');

async function pick(helper, env, pickerPath, title, receipt) {
  const picker = spawn(helper, ['--pick'], { env, stdio:['ignore','pipe','ignore'], timeout:35000 });
  const exit = once(picker, 'close');
  let id = '';
  picker.stdout.on('data', chunk => { id += chunk; });
  try {
    chooseReceiptWindow({ pickerPath, pickerPID:picker.pid, title, receipt });
    assert.equal((await exit)[0], 0);
    assert.match(id.trim(), /^\d+:\d+:\d+$/);
    return id.trim();
  } finally {
    if (picker.exitCode === null && !picker.signalCode) picker.kill();
    await exit;
  }
}

async function withMount(bin, env, id, directory, run) {
  fs.mkdirSync(directory, {mode:0o700});
  const transport = new StdioClientTransport({
    command:path.join(bin,'yhc'), env, stderr:'ignore',
    args:['serve','native-use','--helper',path.join(bin,'yhc-computer'),'--window',id,'--control-dir',directory],
  });
  const client = new Client({name:'ownership-check',version:'1'});
  async function call(name, args, rejection) {
    const result = await client.callTool({name, arguments:args}, undefined, {timeout:10000});
    const part = result.content[0];
    assert.equal(part.type, 'text');
    if (rejection) {
      assert.equal(result.isError, true);
      assert.match(part.text, rejection);
      assert.equal(result._meta?.['io.github.abietic.yhc/outcomeUnknown'], undefined);
      return;
    }
    assert.ok(!result.isError);
    return JSON.parse(part.text);
  }
  async function observe() {
    const state = await call('observe', {});
    const fields = state.elements.filter(e => e.actions?.includes('type_text'));
    assert.equal(fields.length, 1);
    const {ref, value} = fields[0];
    assert.ok(ref && state.revision);
    return {args:{revision:state.revision, ref, text:'agent'}, value, receipt:state.readbackReceipt};
  }
  try {
    await client.connect(transport);
    return await run(observe, (args, rejection) => call('type_text', args, rejection),
      () => call('observe', {}, /^(The approved window is unavailable|Observe the window again before acting)\.$/));
  } finally {
    await client.close();
    assert.ok(!fs.existsSync(directory) || !fs.readdirSync(directory).length, 'native socket survived');
  }
}

async function exerciseNative({root, paths, compiled, signal, receipt, phase}) {
  const dir = fs.mkdtempSync(path.join(root,'owned-'));
  const env = {HOME:path.join(dir,'home'), TMPDIR:path.join(dir,'tmp'), PATH:'/usr/bin:/bin:/usr/sbin:/sbin', LANG:'en_US.UTF-8'};
  const bin = path.join(paths.app, 'Contents/Resources/bin');
  const report = receipt.native = {};
  fs.writeFileSync(path.join(dir,'enable-concurrent-editor'), '');
  const fixture = await startReceiptFixture(dir, compiled);
  async function editor(command) {
    const file = path.join(dir,'editor-result');
    const request = path.join(dir,'editor-request');
    fs.writeFileSync(request + '.tmp', command);
    fs.renameSync(request + '.tmp', request);
    await until(() => fs.existsSync(file), 'foreground editor', signal, 4000);
    const result = fs.readFileSync(file,'utf8');
    fs.unlinkSync(file);
    if (command !== 'stop') assert.equal(result, command);
    await delay(200);
    return result;
  }
  const bind = async () => {
    signal.throwIfAborted();
    try {
      return await pick(path.join(bin,'yhc-computer'), env, compiled.pickerPath, fixture.title, receipt);
    } catch (error) {
      report.changesAtPickFailure = fixture.readField().changes;
      throw error;
    }
  };
  try {
    phase('native-pick');
    const id = await bind();
    const prior = await withMount(bin, env, id, path.join(dir,'first'), async observe => (await observe()).args);
    phase('native-reconnect');
    assert.equal(await bind(), id);
    await withMount(bin, env, id, path.join(dir,'second'), async (observe, write, expectGone) => {
      const stale = /observe the window again/i;
      await write(prior, stale);
      const current = await observe();
      assert.equal(current.args.ref, prior.ref);
      assert.notEqual(current.args.revision, prior.revision);
      await write(prior, stale);
      assert.equal(fixture.readField().changes, 0);
      report.oldAuthorizationRejected = true;
      phase('native-concurrent-input');
      await editor('cover');
      await editor('start');
      const before = await observe();
      const result = await write(before.args);
      assert.ok(result.performed && result.writeReceipt);
      await until(() => fixture.readField().value === 'agent', 'one field change', signal, 3000);
      const read = await observe();
      assert.equal(read.receipt, result.writeReceipt);
      assert.equal(read.value, 'agent');
      report.foregroundCharacters = Number(await editor('stop'));
      assert.ok(report.foregroundCharacters >= 3);
      report.pairedReadback = true;
      await write(before.args, stale);
      report.replayRejected = true;
      phase('native-replacement');
      const last = await observe();
      await editor('replace');
      // Swift verifies the original window before attempting the AX write.
      await write(last.args, /^(The approved window is unavailable|Observe the window again before acting)\.$/);
      await expectGone();
      await editor('verify');
      assert.deepEqual(fixture.readField(), {value:'agent', changes:1});
      report.replacementOutcome = 'rejected';
      report.originalUnavailable = true;
      report.replacementUnchanged = true;
      report.changes = 1;
    });
    report.socketsRemoved = true;
  } finally {
    await fixture.close();
  }
}

module.exports = { exerciseNative };
