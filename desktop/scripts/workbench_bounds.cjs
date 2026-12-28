'use strict';

// BrowserWindow reports the content area in DIP, independent of any renderer
// viewport override. At the fixture's default zoom one DIP is one CSS pixel.
function boundsIssue(sample, viewport) {
  const host = sample?.content;
  if (!Number.isSafeInteger(host?.width) || !Number.isSafeInteger(host.height) ||
      host.width <= 0 || host.height <= 0 || sample.visible !== true || sample.zoom !== 1) return 'window';
  for (const size of [viewport, sample.viewport]) {
    if (size?.width !== host.width || size.height !== host.height) return 'viewport';
  }
  const inside = (rect, outer) => rect && [rect.left, rect.top, rect.right, rect.bottom].every(Number.isFinite) &&
    rect.left < rect.right && rect.top < rect.bottom && rect.left >= outer.left && rect.top >= outer.top &&
    rect.right <= outer.right && rect.bottom <= outer.bottom;
  const frame = {left:0, top:0, right:host.width, bottom:host.height};
  const {timeline, composer} = sample;
  if (!inside(timeline, frame)) return 'timeline';
  if (!inside(composer, frame) || host.height - composer.bottom < 8) return 'composer';
  if (host.width >= 760 && !inside(sample.footer, frame)) return 'footer';
  for (const key of ['prompt', 'send']) {
    if (!inside(sample[key], composer)) return key;
  }
  const insets = [composer.left - timeline.left, timeline.right - composer.right];
  if (!insets.every(px => px >= 0 && px <= 16)) return 'insets';
  if (composer.top - timeline.bottom < 8) return 'history gap';
  return null;
}

async function checkWorkbenchBounds(desktop, page, viewport) {
  const window = await desktop.browserWindow(page);
  try {
    const sample = await window.evaluate(w => {
      const {width, height} = w.getContentBounds();
      return {content:{width,height}, visible:w.isVisible(), zoom:w.webContents.getZoomFactor()};
    });
    Object.assign(sample, await page.evaluate(() => {
      function box(id) {
        const {left, top, right, bottom} = document.getElementById(id).getBoundingClientRect();
        return {left, top, right, bottom};
      }
      return {
        viewport:{width:innerWidth, height:innerHeight},
        timeline:box('timeline'), composer:box('composer'), prompt:box('prompt'), send:box('send'),
        footer:box('build-identity'),
      };
    }));
    const issue = boundsIssue(sample, viewport ?? sample.viewport);
    if (issue) {
      const error = new Error('workbench bounds: ' + issue);
      error.boundsFailure = {issue, sample, viewport};
      throw error;
    }
    return sample;
  } finally {
    await window.dispose();
  }
}

module.exports = {boundsIssue, checkWorkbenchBounds};
