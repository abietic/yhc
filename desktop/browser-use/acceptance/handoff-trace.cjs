'use strict';

// Only the scripted /second page and its returned viewer are instrumented.
// No extra capture, IPC request, click, retry or change to the pixel deadline.
function observeReplies({ ipcMain, nativeImage, BrowserWindow }, { start, session, epoch }) {
  const handlers = ipcMain._invokeHandlers;
  const original = handlers.get('preview:frame');
  const viewer = BrowserWindow.getAllWindows().find(w => w.webContents.getURL().endsWith('/floating-preview/index.html'));
  const sender = viewer.webContents;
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
    row.bound = value?.kind === 'chrome' && value.session === session && value.epoch === epoch;
    if (row.bound) {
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
  const { session, epoch } = returned;
  const trace = { epoch, samples: [] };
  state.mark = name => { trace[name] = Date.now() - start; };
  await page.evaluate(start => {
    const changes = [];
    const observer = new MutationObserver(() => {
      if (changes.length < 16) changes.push({ ms: Date.now() - start, purple: getComputedStyle(document.body).backgroundColor === 'rgb(218, 170, 223)' });
    });
    observer.observe(document.body, { attributeFilter: ['style'] });
    globalThis.finishHandoffSource = () => {
      observer.disconnect();
      delete globalThis.finishHandoffSource;
      return changes;
    };
  }, start);
  await app.evaluate(observeReplies, { start, session, epoch });
  await viewer.evaluate(observeViewer, start);
  return {
    sample(color) {
      if (trace.samples.length < 128) trace.samples.push({ ms: Date.now() - start, color });
    },
    async finish() {
      [trace.source, trace.replies, trace.viewer] = await Promise.all([
        page.evaluate(() => globalThis.finishHandoffSource()).catch(() => null),
        app.evaluate(() => globalThis.finishHandoffReplies()).catch(() => null),
        viewer.evaluate(() => globalThis.finishHandoffViewer()).catch(() => null),
      ]);
      return trace;
    },
  };
}

module.exports = { observeHandoff, observeReplies };
