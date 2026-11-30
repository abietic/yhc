import assert from 'node:assert/strict';
import test from 'node:test';

import { chromeTabSetupFeedback } from '../../internal/webui/assets/settings_view.mjs';

test('Chrome tab setup projects only bounded host outcomes', () => {
  assert.match(chromeTabSetupFeedback({ state: 'created' }), /Start a new YHC session/);
  assert.match(chromeTabSetupFeedback({ state: 'existing' }), /mcpServers/);
  assert.match(chromeTabSetupFeedback({ state: 'copied' }), /Server entry copied/);
  assert.match(chromeTabSetupFeedback({ state: 'node-missing' }), /includes npm/);
  assert.equal(chromeTabSetupFeedback({ state: 'canceled' }), 'Setup cancelled.');
  assert.equal(chromeTabSetupFeedback({ state: 'connected' }), 'Could not prepare the Chrome tab setup. Check the full Profile Path or use Copy server entry if the project is read-only.');
  assert.equal(chromeTabSetupFeedback(), 'Could not prepare the Chrome tab setup. Check the full Profile Path or use Copy server entry if the project is read-only.');
});
