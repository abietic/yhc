import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { chooseReceiptWindow } from '../browser-use/acceptance/cross-window-fixture.cjs';

function temporary(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'picker-'));
  t.after(() => fs.rmSync(dir, {recursive:true, force:true}));
  return dir;
}

test('picker saves only bounded structural diagnostics on failure', t => {
  const dir = temporary(t);
  const pickerPath = path.join(dir, 'picker');
  const title = 'YHC Receipt FEEDFACE';
  const receipt = {};
  fs.writeFileSync(pickerPath, '#!/bin/sh\necho "popup one 16"\necho "target missing 25001"\necho "$2"\nexit 2\n',{mode:0o700});
  assert.throws(() => chooseReceiptWindow({pickerPath, pickerPID:1, title, receipt}),
    e => e.status === 2 && !String(e).includes(title));
  assert.deepEqual(receipt.pickers, [[
    {stage:'popup', result:'one', elapsedMs:16},
    {stage:'target', result:'missing', elapsedMs:25001},
  ]]);
  fs.writeFileSync(pickerPath, '#!/bin/sh\necho "target one 999999999"\necho "$2"\nexit 0\n');
  assert.throws(() => chooseReceiptWindow({pickerPath, pickerPID:1, title, receipt}));
  assert.deepEqual(receipt.pickers[1], []);
});

test('picker stops at the first failed AX step and shares a single deadline',
  {skip: process.platform !== 'darwin'}, t => {
    const dir = temporary(t);
    const main = path.join(dir,'main.swift');
    const executable = path.join(dir,'check');
    fs.writeFileSync(main, `
for fault in ["popup", "menu", "missing", "multiple", "mismatch", "allow", "pressPopup", "pressTarget", "pressAllow", "ok"] {
    var presses = [String]()
    var ms = 0
    var stages = [String]()
    let status = selectReceipt(
        popup: { fault == "popup" ? [] : ["Popup"] },
        menu: { _ in fault == "menu" ? [] : fault == "missing" ? ["Other"] :
                fault == "multiple" ? ["Target","Target"] : ["Target"] },
        matches: { $0 == "Target" },
        selected: { _ in fault != "mismatch" },
        allow: { fault == "allow" ? [] : ["Allow"] },
        press: { element in presses.append(element); return "press" + element != fault },
        elapsed: { ms }, sleep: { ms += $0 },
        record: { stages.append($0 + " " + $1) })
    print(fault, status, presses.joined(separator:","), stages.last!, ms, separator:"|")
}
`);
    execFileSync('xcrun',['swiftc',path.join(import.meta.dirname,'../browser-use/acceptance/PickerSteps.swift'),main,'-o',executable]);
    const rows = execFileSync(executable,{encoding:'utf8'}).trim().split('\n');
    assert.deepEqual(rows.map(row=>row.split('|').slice(0,4).join('|')),[
      'popup|2||popup missing','menu|2|Popup|target empty','missing|2|Popup|target missing',
      'multiple|2|Popup|target multiple','mismatch|5|Popup,Target|selection mismatch',
      'allow|2|Popup,Target|allow missing','pressPopup|3|Popup|popup pressFailed',
      'pressTarget|3|Popup,Target|target pressFailed','pressAllow|3|Popup,Target,Allow|allow pressFailed',
      'ok|0|Popup,Target,Allow|allow one',
    ]);
    for (const i of [0,1,2,5]) {
      const time = Number(rows[i].split('|').pop());
      assert.ok(time >= 25000 && time < 25120);
    }
  });

test('receipt publishes only when its own exact window is listed on screen',
  {skip: process.platform !== 'darwin'}, t => {
    const dir = temporary(t);
    const main = path.join(dir, 'main.swift');
    const executable = path.join(dir, 'ready');
    fs.writeFileSync(main, `
import AppKit
let row: [String:Any] = [
    kCGWindowOwnerPID as String: 77, kCGWindowNumber as String: 42,
    kCGWindowLayer as String: 0, kCGWindowName as String: "Receipt",
    kCGWindowIsOnscreen as String: true,
    kCGWindowBounds as String: CGRect(x: -200, y: 0, width: 300, height: 100).dictionaryRepresentation
]
func listed(_ rows: [[String:Any]]) -> Bool {
    receiptListed(rows, pid: 77, number: 42, title: "Receipt")
}
let other = row.merging([kCGWindowNumber as String: 43]) { _, value in value }
precondition([[], [other], [other, row]].map(listed) == [false, false, true])
for (key, value) in [(kCGWindowOwnerPID, 78 as Any), (kCGWindowName, "Other"),
                     (kCGWindowLayer, 1), (kCGWindowIsOnscreen, false),
                     (kCGWindowBounds, CGRect.zero.dictionaryRepresentation)] {
    let invalid = row.merging([key as String: value]) { _, new in new }
    precondition(!listed([invalid]))
    precondition(!listed([row.filter { $0.key != key as String }]))
}
precondition(!receiptListed([row], pid: 77, number: 0, title: "Receipt"))
`);
    execFileSync('xcrun', ['swiftc', path.join(import.meta.dirname,
      '../browser-use/acceptance/ReceiptReadiness.swift'), main, '-o', executable]);
    execFileSync(executable);
  });
