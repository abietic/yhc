'use strict';

// Only the scripted /second page and its returned viewer are instrumented.
// No extra capture, IPC request, click, retry or change to the pixel deadline.
function observeReplies({ ipcMain, nativeImage, BrowserWindow }, { start }) {
  const handlers = ipcMain._invokeHandlers;
  const original = handlers.get('preview:frame');
  const viewer = BrowserWindow.getAllWindows().find(w => w.webContents.getURL().endsWith('/floating-preview/index.html'));
  const sender = viewer.webContents;
  // ChromePreview owns the viewer socket (epoch 0). Pause/resume uses a
  // separate backend binding. Compare replies only within this viewer.
  let viewerSession;
  const rows = [];
  const now = () => Date.now() - start;
  async function observed(event, ...args) {
    if (event.sender !== sender || rows.length >= 128) return original.call(this, event, ...args);
    const row = { seq: rows.length + 1, request: now() };
    rows.push(row);
    let value;
    try {
      value = await original.call(this, event, ...args);
    } catch (error) {
      row.rejected = now();
      throw error;
    }
    row.reply = now();
    if (value?.kind === 'chrome' && typeof value.session === 'string' && value.epoch === 0) {
      viewerSession ??= value.session;
    }
    row.sameViewer = viewerSession !== undefined && value?.kind === 'chrome' &&
      value.session === viewerSession && value.epoch === 0;
    if (row.sameViewer) {
      row.previewEpoch = value.epoch;
      row.document = value.document;
      row.second = value.page === '/second';
      // Defer the test-only JPEG probe until the handler has returned.
      if (row.second) setImmediate(() => {
        try {
          const image = nativeImage.createFromBuffer(Buffer.from(value.jpeg, 'base64'));
          const [b, g, r] = image.crop({ x: 4, y: 4, width: 1, height: 1 }).toBitmap();
          if (r !== undefined) row.rgb = [r, g, b];
        } catch { /* unavailable samples stay absent */ }
      });
    }
    return value;
  }
  handlers.set('preview:frame', observed);
  globalThis.finishHandoffReplies = () => {
    if (handlers.get('preview:frame') === observed) handlers.set('preview:frame', original);
    delete globalThis.finishHandoffReplies;
    return rows;
  };
}

function observeViewer(start) {
  const frame = document.getElementById('frame');
  const rows = [];
  const original = HTMLImageElement.prototype.decode;
  function record(event, image) {
    if (rows.length >= 256) return;
    const row = { event, ms: Date.now() - start };
    rows.push(row);
    if (!image) return;
    try {
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = 1;
      const ctx = canvas.getContext('2d');
      ctx.drawImage(image, 4, 4, 1, 1, 0, 0, 1, 1);
      row.rgb = [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3);
    } catch { /* keep the event even if the image was replaced */ }
  }
  function loaded() { record('load', frame); }
  frame.addEventListener('load', loaded);
  HTMLImageElement.prototype.decode = async function () {
    try {
      await original.call(this);
    } catch (error) {
      record('decodeError');
      throw error;
    }
    record('decode', this);
  };
  globalThis.finishHandoffViewer = () => {
    HTMLImageElement.prototype.decode = original;
    frame.removeEventListener('load', loaded);
    delete globalThis.finishHandoffViewer;
    return rows;
  };
}

async function observeHandoff(app, page, viewer, returned, state) {
  const start = Date.now();
  const trace = { handbackEpoch: returned.epoch, samples: [] };
  state.mark = name => { trace[name] = Date.now() - start; };
  await page.evaluate(start => {
    const changes = [], buttonEvents = [];
    const button = document.getElementById('agent');
    function clicked(event) {
      if (buttonEvents.length < 16) buttonEvents.push({ms:Date.now()-start, trusted:event.isTrusted});
    }
    button.addEventListener('click', clicked, true);
    const observer = new MutationObserver(() => {
      if (changes.length < 16) changes.push({ ms: Date.now() - start, purple: getComputedStyle(document.body).backgroundColor === 'rgb(218, 170, 223)' });
    });
    observer.observe(document.body, { attributeFilter: ['style'] });
    globalThis.finishHandoffSource = () => {
      observer.disconnect();
      delete globalThis.finishHandoffSource;
      button.removeEventListener('click', clicked, true);
      return {changes, buttonEvents};
    };
  }, start);
  await app.evaluate(observeReplies, { start });
  await viewer.evaluate(observeViewer, start);
  return {
    sample(color) {
      if (trace.samples.length < 128) trace.samples.push({ ms: Date.now() - start, color });
    },
    async finish() {
      const [source, replies, viewerEvents] = await Promise.all([
        page.evaluate(() => globalThis.finishHandoffSource()).catch(() => null),
        app.evaluate(() => globalThis.finishHandoffReplies()).catch(() => null),
        viewer.evaluate(() => globalThis.finishHandoffViewer()).catch(() => null),
      ]);
      return {...trace, source:source?.changes ?? null, buttonEvents:source?.buttonEvents, replies, viewer:viewerEvents};
    },
  };
}

module.exports = { observeHandoff, observeReplies };
