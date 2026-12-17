'use strict';

// Narrow CDP facade for the Chromium process owned by browser-use.  It keeps
// protocol object IDs inside this module so model-visible code only receives
// the existing bounded BrowserUseSession operations.
const timeoutMillis = 5000;

function protocolError(result) {
  const message = result?.exceptionDetails?.exception?.description ||
    result?.exceptionDetails?.text || 'Chrome DevTools request failed';
  return new Error(message);
}

class LocalHandle {
  constructor(page, backendNodeId) {
    this.page = page;
    this.backendNodeId = backendNodeId;
  }

  async object() {
    const resolved = await this.page.send('DOM.resolveNode', { backendNodeId: this.backendNodeId });
    if (!resolved?.object?.objectId) throw new Error('stale element reference');
    return resolved.object.objectId;
  }

  async evaluate(fn, arg) {
    const objectId = await this.object();
    try {
      return await this.page.call(fn, arg, objectId);
    } finally {
      await this.page.send('Runtime.releaseObject', { objectId }).catch(() => {});
    }
  }

  async boundingBox() {
    const box = await this.page.send('DOM.getBoxModel', { backendNodeId: this.backendNodeId }).catch(() => null);
    const quad = box?.model?.border;
    if (!Array.isArray(quad) || quad.length !== 8) return null;
    const xs = [quad[0], quad[2], quad[4], quad[6]];
    const ys = [quad[1], quad[3], quad[5], quad[7]];
    return { x: Math.min(...xs), y: Math.min(...ys), width: Math.max(...xs) - Math.min(...xs), height: Math.max(...ys) - Math.min(...ys) };
  }

  async click() {
    await this.page.send('DOM.scrollIntoViewIfNeeded', { backendNodeId: this.backendNodeId });
    const box = await this.boundingBox();
    if (!box || box.width <= 0 || box.height <= 0) throw new Error('element has no visible bounds');
    const x = box.x + box.width / 2;
    const y = box.y + box.height / 2;
    if (!await this.evaluate((node, point) => {
      const target = document.elementFromPoint(point.x, point.y);
      return Boolean(target && (target === node || node.contains(target)));
    }, { x, y })) throw new Error('element is covered or outside the viewport');
    await this.page.send('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', clickCount: 1 });
    await this.page.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', clickCount: 1 });
    // Let Chromium enqueue a form navigation before BrowserUseSession declares
    // the click settled. A concurrent takeover then reports an unknown outcome.
    await this.page.afterInput();
  }

  async fill(value) {
    if (typeof value !== 'string') throw new Error('text must be a string');
    await this.page.send('DOM.scrollIntoViewIfNeeded', { backendNodeId: this.backendNodeId });
    const box = await this.boundingBox();
    if (!box || !await this.evaluate((node, point) => {
      const target = document.elementFromPoint(point.x, point.y);
      return Boolean(!node.disabled && target && (target === node || node.contains(target)));
    }, { x: box.x + box.width / 2, y: box.y + box.height / 2 })) {
      throw new Error('element is covered or disabled');
    }
    const focused = await this.evaluate(node => {
      const editable = () => node.isConnected && !node.matches(':disabled,[aria-disabled="true"],[aria-readonly="true"]') &&
        !node.readOnly && (node.isContentEditable || node instanceof HTMLTextAreaElement ||
          (node instanceof HTMLInputElement && ['text','search','url','tel','email','number'].includes(node.type)));
      if (!editable()) return false;
      node.focus();
      if (document.activeElement !== node || !editable()) return false;
      if (node.isContentEditable) document.execCommand('selectAll');
      else node.select?.();
      return document.activeElement === node && editable();
    });
    if (!focused) throw new Error('element focus changed');
    await this.page.send('Input.insertText', { text: value });
  }

  async dispose() {}
}

class LocalLocator {
  constructor(page, selector) {
    this.page = page;
    this.selector = selector;
  }

  async nodeIDs() {
    const document = await this.page.send('DOM.getDocument', { depth: 1 });
    const selector = this.selector.replace(/:visible\b/g, '');
    return this.page.send('DOM.querySelectorAll', { nodeId: document.root.nodeId, selector })
      .then(result => result.nodeIds || []);
  }

  async count() { return (await this.nodeIDs()).length; }

  async elementHandles() {
    const ids = await this.nodeIDs();
    const descriptions = [];
    for (const nodeId of ids) descriptions.push(await this.page.send('DOM.describeNode', { nodeId }));
    return descriptions.map(description => new LocalHandle(this.page, description.node.backendNodeId));
  }

  async evaluateAll(fn, arg) {
    const selector = this.selector.replace(/:visible\b/g, '');
    return this.page.evaluate(function evaluateSelected([selector, source, value]) {
      const invoke = (0, eval)(`(${source})`);
      const nodes = Array.from(document.querySelectorAll(selector)).filter(node => {
        const style = getComputedStyle(node);
        return style.display !== 'none' && style.visibility !== 'hidden' &&
          Boolean(node.offsetWidth || node.offsetHeight || node.getClientRects().length);
      });
      return invoke(nodes, value);
    }, [selector, fn.toString(), arg]);
  }

  async textContent() {
    return this.page.evaluate(selector => document.querySelector(selector)?.textContent || '', this.selector);
  }

  async inputValue() {
    return this.page.evaluate(selector => {
      const input = document.querySelector(selector);
      if (!input || !('value' in input)) throw new Error('locator is not an input');
      return input.value;
    }, this.selector);
  }

  getByText(text) {
    return {
      waitFor: () => this.page.waitForFunction(([selector, expected]) =>
        Array.from(document.querySelectorAll(selector)).some(node => node.textContent?.includes(expected)),
      [this.selector, text]),
    };
  }
}

// Run in an isolated world. Ask Chromium to hit-test its actual text layout
// (including wrapping and scrolling), without copying values or changing DOM.
function visibleCaret() {
  const field = document.activeElement;
  if (!(field instanceof HTMLTextAreaElement ||
        (field instanceof HTMLInputElement && ['text', 'search', 'url', 'tel'].includes(field.type))) ||
      field.readOnly || field.disabled || !document.caretPositionFromPoint) return;
  const offset = field.selectionStart;
  if (offset == null || field.selectionEnd !== offset) return;
  const style = getComputedStyle(field);
  if (style.direction !== 'ltr' || style.writingMode !== 'horizontal-tb') return;
  const box = field.getBoundingClientRect();
  const left = Math.max(0, Math.ceil(box.left));
  const right = Math.min(innerWidth, Math.floor(box.right)) - 1;
  let top = Math.max(0, Math.ceil(box.top));
  let bottom = Math.min(innerHeight, Math.floor(box.bottom)) - 1;
  const hit = (x, y) => {
    const pos = document.caretPositionFromPoint(x, y);
    return pos?.offsetNode === field ? pos : null;
  };
  // Only an exact offset is usable. Occlusion, complex bidi and clipped
  // content can prevent a match; keep the operator's click in that case.
  while (top <= bottom && left <= right) {
    const y = (top + bottom) >> 1;
    const start = hit(left, y), end = hit(right, y);
    if (!start || !end) return;
    if (offset < start.offset) { bottom = y - 1; continue; }
    if (offset > end.offset) { top = y + 1; continue; }
    let lo = left, hi = right;
    while (lo <= hi) {
      const x = (lo + hi) >> 1;
      const pos = hit(x, y);
      if (!pos) return;
      if (pos.offset < offset) { lo = x + 1; continue; }
      if (pos.offset > offset) { hi = x - 1; continue; }
      const rect = pos.getClientRect();
      if (!rect?.height) return;
      const point = {x:rect.left, y:rect.top + rect.height / 2};
      if (document.elementFromPoint(point.x, point.y) === field) return point;
      return;
    }
    return;
  }
}

class LocalPage {
  constructor(connection, approvedOrigin, changed) {
    this.connection = connection;
    this.approvedOrigin = approvedOrigin;
    this.changed = changed;
    this.events = new Map();
    this.closed = false;
    this.targetID = '';
    this.sessionID = '';
    this.browserContextID = '';
    this.pendingAttachments = new Map();
    this.currentURL = 'about:blank';
    this.mainFrameID = '';
    this.mainFrameObject = { id: '' };
    this.navigation = 0;
    this.domContentLoaded = 0;
    this.viewport = null;
    this.pointer = { x: 0, y: 0 };
    this.onEvent = this.onEvent.bind(this);
  }

  async start({ floatingPreview = false } = {}) {
    this.connection.on('event', this.onEvent);
    const context = await this.connection.send('Target.createBrowserContext');
    this.browserContextID = context.browserContextId;
    // Create a named private context before attaching, so startup pages and
    // component targets can never become the page controlled by this session.
    const filters = ['page', 'iframe', 'worker', 'shared_worker', 'service_worker']
      .map(type => ({ type, exclude: false }));
    filters.push({ exclude: true });
    const attachment = { autoAttach: true, waitForDebuggerOnStart: true, flatten: true, filter: filters };
    await this.connection.send('Target.setAutoAttach', attachment);
    const target = await this.connection.send('Target.createTarget', {
      url: 'about:blank', browserContextId: this.browserContextID,
    });
    this.targetID = target.targetId;
    const pending = this.pendingAttachments.get(this.targetID);
    if (pending) this.bind(pending);
    await this.waitFor(() => this.sessionID, 'isolated page attachment');
    await this.send('Page.enable');
    await this.send('Runtime.enable');
    await this.send('DOM.enable');
    await this.send('Network.enable');
    await this.send('Network.setBypassServiceWorker', { bypass: true });
    await this.connection.send('Browser.setDownloadBehavior', {
      behavior: 'deny', eventsEnabled: false,
      ...(this.browserContextID ? { browserContextId: this.browserContextID } : {}),
    });
    await this.send('Page.setLifecycleEventsEnabled', { enabled: true });
    // The isolated preview has no user-resizable browser window. Pin the desktop
    // viewport before measuring it so PNG, JPEG and pointer coordinates agree.
    if (floatingPreview) {
      await this.send('Emulation.setDeviceMetricsOverride', {
        width: 1280, height: 720, deviceScaleFactor: 1, mobile: false,
      });
    }
    await this.refreshViewport();
    await this.send('Target.setAutoAttach', attachment);
    await this.send('Fetch.enable', { patterns: [{ urlPattern: '*' }] });
    await this.send('Page.addScriptToEvaluateOnNewDocument', { source:
      'globalThis.__yhcBrowserUseGeneration=0;addEventListener("DOMContentLoaded",()=>new MutationObserver(()=>globalThis.__yhcBrowserUseGeneration++).observe(document,{attributes:true,characterData:true,childList:true,subtree:true}),{once:true});' });
    await this.evaluate(() => { globalThis.__yhcBrowserUseGeneration = 0; });
    await this.connection.send('Runtime.runIfWaitingForDebugger', {}, this.sessionID);
    return this;
  }

  isConnected() { return !this.closed && this.connection.isConnected(); }
  isClosed() { return this.closed; }
  url() { return this.currentURL; }
  mainFrame() { return this.mainFrameObject; }
  locator(selector) { return new LocalLocator(this, selector); }

  on(name, listener) {
    const set = this.events.get(name) || new Set();
    set.add(listener);
    this.events.set(name, set);
    return this;
  }

  off(name, listener) { this.events.get(name)?.delete(listener); return this; }
  emit(name, value) { for (const listener of this.events.get(name) || []) listener(value); }

  async send(method, params = {}, sessionId = this.sessionID) {
    if (!this.isConnected()) throw new Error('session is closed');
    return this.connection.send(method, params, sessionId);
  }

  async call(fn, arg, objectId) {
    const declaration = `function(value){return (${fn.toString()})(this,value)}`;
    const result = await this.send('Runtime.callFunctionOn', {
      objectId, functionDeclaration: declaration, arguments: [{ value: arg }], returnByValue: true,
      awaitPromise: true, userGesture: true,
    });
    if (result.exceptionDetails) throw protocolError(result);
    return result.result?.value;
  }

  async evaluate(fn, arg) {
    const expression = `(${fn.toString()})(${JSON.stringify(arg)})`;
    const result = await this.send('Runtime.evaluate', {
      expression, returnByValue: true, awaitPromise: true, userGesture: true,
    });
    if (result.exceptionDetails) throw protocolError(result);
    return result.result?.value;
  }

  async previewCaret() {
    if (!this.caretContext) {
      const frameId = this.mainFrameID;
      const nav = this.navigation;
      const world = await this.send('Page.createIsolatedWorld', { frameId, worldName:'yhc-preview-caret' });
      if (nav !== this.navigation) return;
      this.caretContext = world.executionContextId;
    }
    const { result } = await this.send('Runtime.evaluate', {
      contextId:this.caretContext, expression:'(' + visibleCaret.toString() + ')()', returnByValue:true,
    });
    return result?.value;
  }

  async refreshViewport() {
    const metrics = await this.send('Page.getLayoutMetrics');
    const viewport = metrics.cssVisualViewport;
    this.viewport = viewport ? { width: Math.round(viewport.clientWidth), height: Math.round(viewport.clientHeight) } : null;
  }

  viewportSize() {
    return this.viewport;
  }

  async screenshot(options = {}) {
    const result = await this.send('Page.captureScreenshot', {
      format: options.type === 'jpeg' ? 'jpeg' : 'png', quality: options.type === 'jpeg' ? options.quality : undefined,
      fromSurface: true, captureBeyondViewport: false,
    });
    return Buffer.from(result.data || '', 'base64');
  }

  async goto(url) {
    const before = this.domContentLoaded;
    const result = await this.send('Page.navigate', { url });
    if (result.errorText) return null;
    await this.waitFor(() => this.domContentLoaded > before, 'DOMContentLoaded navigation');
    this.currentURL = await this.evaluate(() => location.href);
    return { ok: () => true };
  }

  async waitForFunction(fn, arg) {
    await this.waitFor(async () => await this.evaluate(fn, arg), 'page predicate');
  }
  async waitForTimeout(milliseconds) { await new Promise(resolve => setTimeout(resolve, milliseconds)); }
  async afterInput() { await new Promise(resolve => setTimeout(resolve, 100)); }

  mouse = {
    move: async (x, y, options = {}) => {
      const steps = Math.max(1, Math.min(32, Number(options.steps) || 1));
      const start = this.pointer;
      for (let step = 1; step <= steps; step++) {
        const next = { x: start.x + (x - start.x) * step / steps, y: start.y + (y - start.y) * step / steps };
        await this.send('Input.dispatchMouseEvent', { type: 'mouseMoved', ...next, buttons: this.mouseButtons || 0 });
      }
      this.pointer = { x, y };
    },
    down: async () => {
      this.mouseButtons = 1;
      await this.send('Input.dispatchMouseEvent', { type: 'mousePressed', ...this.pointer, button: 'left', buttons: 1, clickCount: 1 });
    },
    up: async () => {
      await this.send('Input.dispatchMouseEvent', { type: 'mouseReleased', ...this.pointer, button: 'left', buttons: this.mouseButtons || 1, clickCount: 1 });
      this.mouseButtons = 0;
    },
    click: async (x, y) => {
      this.pointer = { x, y };
      await this.send('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', clickCount: 1 });
      await this.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', clickCount: 1 });
    },
    wheel: (deltaX, deltaY) => this.send('Input.dispatchMouseEvent', { type: 'mouseWheel', ...this.pointer, deltaX, deltaY }),
  };

  keyboard = {
    insertText: text => this.send('Input.insertText', { text }),
    press: async key => {
      const parts = String(key).split('+');
      const named = parts.pop();
      const keyCode = {
        Enter: 13, Tab: 9, Escape: 27, Backspace: 8, Delete: 46, Home: 36, End: 35,
        ArrowLeft: 37, ArrowUp: 38, ArrowRight: 39, ArrowDown: 40,
      }[named];
      if (!keyCode) throw new Error('unsupported preview key');
      const modifiers = parts.reduce((value, part) => value | ({ Alt: 1, Control: 2, Meta: 4, Shift: 8 }[part] || 0), 0);
      const event = { key: named, code: named, modifiers, windowsVirtualKeyCode: keyCode };
      await this.send('Input.dispatchKeyEvent', { ...event, type: 'keyDown', text: named === 'Enter' ? '\r' : undefined });
      await this.send('Input.dispatchKeyEvent', { ...event, type: 'keyUp' });
    },
  };

  async close() {
    if (this.closed) return;
    this.closed = true;
    this.connection.off('event', this.onEvent);
    if (this.targetID) await this.connection.send('Target.closeTarget', { targetId: this.targetID }).catch(() => {});
  }

  async waitFor(check, label) {
    const deadline = Date.now() + timeoutMillis;
    while (Date.now() < deadline) {
      if (await check()) return;
      await new Promise(resolve => setTimeout(resolve, 25));
    }
    throw new Error(label + ' timed out');
  }

  bind(attachment) {
    if (this.sessionID) return;
    this.sessionID = attachment.sessionId;
  }

  onEvent(event) {
    const { method, params = {}, sessionId } = event || {};
    if (method === 'Target.attachedToTarget') {
      const info = params.targetInfo || {};
      if (info.type === 'page' && info.browserContextId === this.browserContextID && info.url === 'about:blank' && (!this.targetID || info.targetId === this.targetID) && !this.sessionID) {
        if (!this.targetID) this.pendingAttachments.set(info.targetId, params);
        else this.bind(params);
      } else if (params.sessionId && info.targetId !== this.targetID) {
        // No popup, worker, service worker, or extension target joins this context.
        void this.connection.send('Target.closeTarget', { targetId: info.targetId }).catch(() => {});
      }
      return;
    }
    if (sessionId !== this.sessionID) return;
    if (method === 'Page.frameNavigated' && !params.frame?.parentId) {
      this.caretContext = undefined;
      this.mainFrameID = params.frame.id;
      this.mainFrameObject.id = params.frame.id;
      this.currentURL = params.frame.url;
      this.navigation++;
      this.changed?.();
      this.emit('framenavigated', this.mainFrame());
    } else if (method === 'Page.navigatedWithinDocument' && params.frameId === this.mainFrameID) {
      this.currentURL = params.url;
      this.navigation++;
      this.changed?.();
      this.emit('framenavigated', this.mainFrame());
    } else if (method === 'Page.lifecycleEvent' && params.frameId === this.mainFrameID && params.name === 'DOMContentLoaded') {
      this.domContentLoaded++;
    } else if (method === 'Page.windowOpen') {
      this.emit('popup', { close: () => Promise.resolve() });
    } else if (method === 'Fetch.requestPaused') {
      const url = params.request?.url || '';
      let allowed = false;
      try { allowed = new URL(url).origin === this.approvedOrigin; } catch {}
      const command = allowed ? 'Fetch.continueRequest' : 'Fetch.failRequest';
      const body = allowed ? { requestId: params.requestId } : { requestId: params.requestId, errorReason: 'BlockedByClient' };
      void this.send(command, body).catch(() => {});
    } else if (method === 'Inspector.detached' || method === 'Target.detachedFromTarget') {
      this.closed = true;
    }
  }
}

async function createLocalPage(connection, approvedOrigin, onMainDocumentChanged, options) {
  if (!connection || typeof connection.send !== 'function' || typeof connection.on !== 'function' ||
      typeof connection.off !== 'function' || typeof connection.isConnected !== 'function') {
    throw new TypeError('bounded CDP connection required');
  }
  const url = new URL(approvedOrigin);
  if (url.protocol !== 'http:' || url.hostname !== '127.0.0.1' || !url.port || url.pathname !== '/') {
    throw new Error('exact loopback origin required');
  }
  return new LocalPage(connection, url.origin, onMainDocumentChanged).start(options);
}

module.exports = { createLocalPage, LocalPage, LocalHandle };
