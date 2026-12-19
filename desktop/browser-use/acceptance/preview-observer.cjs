'use strict';

// Installed by Playwright only inside the temporary test process. Observe the
// original handlers, including failures. Never grant a tool or synthesize a frame.
async function observePreviews(app) {
  await app.evaluate(({ app, ipcMain }) => {
    const handlers = ipcMain._invokeHandlers;
    const channels = ['app:chat-browser', 'app:browser-use', 'app:computer-use'];
    if (!handlers?.has('preview:frame') || channels.some((key) => !handlers.has(key))) {
      throw new Error('Unsupported Electron test instrumentation');
    }
    const { AsyncLocalStorage } = process.getBuiltinModule('node:async_hooks');
    const calls = new AsyncLocalStorage();
    const owners = new Map(),
      mounts = new Map(),
      windows = new WeakMap();
    const start = performance.now();
    const now = () => Math.round(performance.now() - start);
    const trace = (globalThis.yhcPreviewTrace = { windows: [], denials: [], inactivePolls: 0 });
    let selected;
    const select = handlers.get('app:select-preview-chat');
    handlers.set('app:select-preview-chat', function (event, id) {
      const result = select.call(this, event, id);
      selected = id;
      return result;
    });
    for (const key of channels) {
      const invoke = handlers.get(key);
      handlers.set(key, async function (...args) {
        const [, action, id] = args;
        if (!owners.has(id)) owners.set(id, owners.size === 0 ? 'A' : owners.size === 1 ? 'B' : 'other');
        const call = { owner: owners.get(id), action, windows: [] };
        try {
          const reply = await calls.run(call, () => invoke.apply(this, args));
          if (reply?.id && !mounts.has(reply.id)) mounts.set(reply.id, mounts.size + 1);
          for (const row of call.windows) {
            row.kind = reply?.kind;
            row.generation = mounts.get(reply?.id);
          }
          return reply;
        } catch (error) {
          // A's renderer still polls while the test temporarily selects B.
          // Count that specific rejection separately from the eight deliberate probes.
          if (
            action === 'status' &&
            id !== selected &&
            call.owner === 'A' &&
            error.message === 'Select this conversation first.'
          ) {
            trace.inactivePolls++;
            throw error;
          }
          const code = ['browser_changed', 'browser_busy'].includes(error.code) ? error.code : undefined;
          const stale = error.message === 'Refresh the selected window before changing control.';
          trace.denials.push({
            owner: call.owner,
            action,
            reason: code && error.status === 409 ? code : stale ? 'stale-window' : 'unexpected',
          });
          throw error;
        }
      });
    }
    app.on('browser-window-created', (_, win) => {
      const call = calls.getStore();
      const row = {
        owner: call?.owner,
        action: call?.action,
        created: now(),
        requested: 0,
        replies: 0,
        late: 0,
        focused: win.isFocused(),
        replyAfterClose: 0,
      };
      trace.windows.push(row);
      call?.windows.push(row);
      windows.set(win.webContents, row);
      win.on('focus', () => {
        row.focused = true;
      });
      win.once('show', () => {
        row.focused ||= win.isFocused();
        row.shown = now();
      });
      win.once('closed', () => {
        row.closed = now();
      });
      win.webContents.once('did-finish-load', async () => {
        if (!win.webContents.getURL().endsWith('/floating-preview/index.html')) return;
        try {
          await win.webContents.executeJavaScript(`new Promise(resolve => {
            const frame = document.getElementById('frame');
            if (frame.classList.contains('ready')) return resolve(true);
            const observer = new MutationObserver(() => {
              if (frame.classList.contains('ready')) { observer.disconnect(); resolve(true); }
            });
            observer.observe(frame,{attributes:true,attributeFilter:['class']});
          })`);
          row.renderReady = now();
        } catch {
          /* Closing during the first request is observable separately. */
        }
      });
    });
    const frame = handlers.get('preview:frame');
    handlers.set('preview:frame', async function (event, ...args) {
      const row = windows.get(event.sender);
      if (!row) trace.unattributedRequest = true;
      else {
        row.requested++;
        row.firstRequest ??= now();
        row.lastRequest = now();
        if (row.closed !== undefined) row.late++;
      }
      const result = await frame.apply(this, [event, ...args]);
      if (row) {
        row.replies++;
        if (row.closed !== undefined) row.replyAfterClose++;
        row.firstReply ??= now();
      }
      return result;
    });
  });
}

function traceFor(app) {
  return app.evaluate(() => globalThis.yhcPreviewTrace);
}

module.exports = { observePreviews, traceFor };
