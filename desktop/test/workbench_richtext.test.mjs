import assert from 'node:assert/strict';
import test from 'node:test';
import {themePairPassed} from '../../webui/acceptance/richtext.mjs';

test('workbench probes require host appearance, applied palette and painted colors to agree', () => {
  const light = {theme:'light', dark:false, appliedTheme:'daybreak', drawings:[{background:'white', labelColor:'black'}]};
  const dark = {theme:'dark', dark:true, appliedTheme:'polar-night', drawings:[{background:'black', labelColor:'white'}]};
  assert.ok(themePairPassed([light, dark]));
  // Changing only the native appearance left WKWebView diagrams on the light palette.
  for (const mismatch of [
    {dark:false}, {appliedTheme:'daybreak'}, {drawings:light.drawings}, {drawings:[]},
    {drawings:[{background:'black', labelColor:'black'}]}, {drawings:[{background:'black'}]},
  ]) {
    assert.equal(themePairPassed([light, {...dark, ...mismatch}]), false);
  }
});
