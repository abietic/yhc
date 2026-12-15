import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import test from 'node:test';

const source = path.resolve(import.meta.dirname, '..', 'ComputerWindow.swift');

test('computer-window stays window-scoped and does not synthesize global input', async () => {
  const swift = await readFile(source, 'utf8');
  for (const required of [
    'CommandLine.arguments[1] == "--pick"', 'CommandLine.arguments[1] == "--window"', 'case "bind"', 'case "observe"',
    'case "press"', 'case "type_text"', 'case "scroll"', 'case "press_key"',
    'SCScreenshotManager.captureImage', 'config.capturesAudio = false',
    'AXUIElementSetAttributeValue(retained.element, kAXValueAttribute',
  ]) assert.match(swift, new RegExp(required.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
  for (const forbidden of ['CGEvent(', 'CGEventPost', 'NSPasteboard.general', 'activate(options:']) {
    assert.equal(swift.includes(forbidden), false, forbidden);
  }
});

test('computer-window requires a fresh observation and consumes it before mutating', async () => {
  const swift = await readFile(source, 'utf8');
  const start = swift.indexOf('func perform(_ request:');
  const end = swift.indexOf('func frame()', start);
  assert.ok(start >= 0 && end > start);
  const perform = swift.slice(start, end);
  assert.match(perform, /observation\.revision == revision/);
  assert.match(perform, /contains\(current\.window, retained\.element\)/);
  assert.match(perform, /snapshot\(retained\.element\) == retained\.snapshot/);
  assert.ok(perform.indexOf('latest = nil') < perform.indexOf('switch action'));
});

test('readback receipts require the same element and exact UTF-8, not just canonical equivalence', async () => {
  const swift = await readFile(source, 'utf8');
  const observe = swift.slice(swift.indexOf('func observe()'), swift.indexOf('func perform(_ request:'));
  assert.match(observe, /CFEqual\(element, write\.element\),\s+let observed = output\["value"\] as\? String,\s+observed\.utf8\.elementsEqual\(write\.value\.utf8\)\s*\{\s*confirmedReceipt = write\.receipt/);
});

test('computer-window picker has no stdout path on cancellation', async () => {
  const swift = await readFile(source, 'utf8');
  const start = swift.indexOf('static func pick()');
  const end = swift.indexOf('func bind()', start);
  const picker = swift.slice(start, end);
  assert.match(picker, /guard alert\.runModal\(\) == \.alertFirstButtonReturn else \{ return nil \}/);
  assert.equal(picker.includes('print('), false);
});
