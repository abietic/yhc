function messagePresentation(message) {
  return {
    role: message.role,
    readAloud: message.readAloud === true,
    content: message.content,
    reasoningContent: message.reasoningContent,
    toolLabels: JSON.stringify((message.toolCalls || []).map((call) => (
      call.name || call.function?.name || 'Tool'
    ))),
  };
}

function samePresentation(left, right) {
  return left.role === right.role &&
    left.readAloud === right.readAloud &&
    left.content === right.content &&
    left.reasoningContent === right.reasoningContent &&
    left.toolLabels === right.toolLabels;
}

function sameMessageShell(left, right) {
  return left.role === right.role &&
    left.readAloud === right.readAloud &&
    left.reasoningContent === right.reasoningContent &&
    left.toolLabels === right.toolLabels;
}

function keyFor(identity, occurrences) {
  const group = JSON.stringify(identity);
  const occurrence = occurrences.get(group) || 0;
  occurrences.set(group, occurrence + 1);
  return JSON.stringify([group, occurrence]);
}

function streamKey(message, occurrences) {
  // Sequence is deliberately excluded because it changes with each delta in
  // that same message. This is an alias for first durable-ID promotion only.
  return keyFor([
    'stream', message.turnID || '', message.role, message.toolCallID || '',
  ], occurrences);
}

function messageKey(message, occurrences) {
  return keyFor(['id', message.id], occurrences);
}

function disclosureStates(node) {
  const occurrences = new Map();
  return Array.from(node.querySelectorAll('details'), (details) => {
    const summary = details.querySelector('summary')?.textContent || '';
    const group = JSON.stringify([details.className, summary]);
    const occurrence = occurrences.get(group) || 0;
    occurrences.set(group, occurrence + 1);
    return [JSON.stringify([group, occurrence]), details];
  });
}

function retainDisclosures(previous, next) {
  const states = new Map(disclosureStates(previous).map(([key, details]) => (
    [key, details.open]
  )));
  for (const [key, details] of disclosureStates(next)) {
    if (states.has(key)) details.open = states.get(key);
  }
}

function savedDisclosures(node) {
  return new Map(disclosureStates(node).map(([key, details]) => [key, details.open]));
}

function restoreDisclosures(saved, node) {
  if (!saved) return;
  for (const [key, details] of disclosureStates(node)) {
    if (saved.has(key)) details.open = saved.get(key);
  }
}

const VIRTUAL_TIMELINE_THRESHOLD = 80;
const DEFAULT_MESSAGE_HEIGHT = 116;
const VIRTUAL_OVERSCAN = 800;

/**
 * Pick the variable-height rows that belong in the DOM for one scroll position.
 * Pinned indexes keep a native selection or focusable control connected while the
 * rest of a long transcript is windowed.
 */
export function virtualTimelineWindow(heights, scrollTop, viewportHeight, pinned = []) {
  const total = heights.length;
  const prefix = [0];
  for (const height of heights) prefix.push(prefix.at(-1) + height);
  const startAt = Math.max(0, scrollTop - VIRTUAL_OVERSCAN);
  const endAt = Math.max(startAt, scrollTop + viewportHeight + VIRTUAL_OVERSCAN);
  let start = 0;
  while (start < total && prefix[start + 1] <= startAt) start += 1;
  let end = start;
  while (end < total && prefix[end] < endAt) end += 1;
  for (const index of pinned) {
    if (!Number.isInteger(index) || index < 0 || index >= total) continue;
    start = Math.min(start, index);
    end = Math.max(end, index + 1);
  }
  return { start, end, before: prefix[start], after: prefix[total] - prefix[end], total: prefix[total] };
}

function containsNode(node, candidate) {
  return Boolean(node && candidate && (node === candidate || node.contains?.(candidate)));
}

function pinnedRanges(entries, ownerDocument) {
  if (!ownerDocument) return [];
  const selection = ownerDocument.getSelection?.();
  const indexFor = candidate => entries.findIndex((entry) => containsNode(entry.node, candidate));
  const anchor = indexFor(selection?.anchorNode);
  const focus = indexFor(selection?.focusNode);
  const active = indexFor(ownerDocument.activeElement);
  const ranges = [];
  if (anchor >= 0 && focus >= 0) ranges.push([Math.min(anchor, focus), Math.max(anchor, focus) + 1]);
  else if (anchor >= 0) ranges.push([anchor, anchor + 1]);
  else if (focus >= 0) ranges.push([focus, focus + 1]);
  if (active >= 0) ranges.push([active, active + 1]);
  return ranges;
}

function mergeRanges(ranges) {
  const merged = [];
  for (const [start, end] of ranges.filter(([start, end]) => end > start).sort((left, right) => left[0] - right[0])) {
    const previous = merged.at(-1);
    if (previous && start <= previous[1]) previous[1] = Math.max(previous[1], end);
    else merged.push([start, end]);
  }
  return merged;
}

/** Keep unchanged message nodes, including browser-owned disclosure state. */
// Coalesce paint work, while the caller applies backend events immediately.
export function createFrameBatch(request = callback => requestAnimationFrame(callback),
  cancelRequest = id => cancelAnimationFrame(id)) {
  let frame;
  let latest;
  return {
    queue(paint) {
      latest = paint;
      if (frame !== undefined) return;
      frame = request(() => {
        frame = undefined;
        const run = latest;
        latest = undefined;
        run?.();
      });
    },
    cancel() {
      if (frame !== undefined) cancelRequest(frame);
      frame = undefined;
      latest = undefined;
    },
  };
}

export function createTimelineRenderer(container, renderMessage, updateMessage) {
  let activeSessionID;
  let rendered = new Map();
  let ordered = [];
  let heightByKey = new Map();
  let resizeObserver;
  const observedKeys = new Map();
  let pendingPaint;
  const spacers = new Map();

  const ownerDocument = container.ownerDocument;
  const supportsVirtualTimeline = Boolean(
    ownerDocument?.createElement && typeof container.addEventListener === 'function',
  );

  const ResizeObserver = ownerDocument?.defaultView?.ResizeObserver;

  function materialize(entry) {
    if (!entry.node) {
      entry.node = renderMessage(entry.message);
      restoreDisclosures(entry.disclosures, entry.node);
      entry.disclosures = undefined;
    } else if (entry.needsUpdate) {
      if (entry.message.role === 'assistant' &&
        sameMessageShell(entry.previousPresentation, entry.presentation) && updateMessage) {
        entry.node = updateMessage(entry.node, entry.message) || entry.node;
      } else {
        const replacement = renderMessage(entry.message);
        retainDisclosures(entry.node, replacement);
        entry.node = replacement;
      }
    }
    entry.needsUpdate = false;
    return entry.node;
  }

  function measuredHeight(entry) {
    const measured = entry.node?.getBoundingClientRect?.().height || entry.node?.offsetHeight;
    if (Number.isFinite(measured) && measured > 0) {
      heightByKey.set(entry.key, measured + 20);
    }
    return heightByKey.get(entry.key) || DEFAULT_MESSAGE_HEIGHT;
  }

  function spacer(slot, height) {
    let node = spacers.get(slot);
    if (!node) {
      node = ownerDocument.createElement('div');
      node.className = 'timeline-spacer';
      node.setAttribute('aria-hidden', 'true');
      spacers.set(slot, node);
    }
    const value = `${Math.max(0, height)}px`;
    if (node.style.height !== value) node.style.height = value;
    return node;
  }

  function release(entry) {
    if (!entry.node) return;
    entry.disclosures = savedDisclosures(entry.node);
    entry.node = undefined;
  }

  function observeMounted(entries) {
    if (!ResizeObserver) return;
    if (!resizeObserver) resizeObserver = new ResizeObserver(changes => {
      let changed = false;
      for (const {target, borderBoxSize} of changes) {
        const key = observedKeys.get(target);
        if (key === undefined) continue;
        const size = borderBoxSize?.[0]?.blockSize ?? target.getBoundingClientRect().height;
        if (size > 0 && heightByKey.get(key) !== size + 20) {
          heightByKey.set(key, size + 20);
          changed = true;
        }
      }
      if (changed) queueVirtualPaint();
    });
    const next = new Set();
    for (const {node, key} of entries) {
      next.add(node);
      if (!observedKeys.has(node)) resizeObserver.observe(node, {box: 'border-box'});
      observedKeys.set(node, key);
    }
    for (const node of observedKeys.keys()) {
      if (!next.has(node)) {
        resizeObserver.unobserve(node);
        observedKeys.delete(node);
      }
    }
  }

  function paintVirtual() {
    pendingPaint = undefined;
    if (!supportsVirtualTimeline || ordered.length < VIRTUAL_TIMELINE_THRESHOLD) return;
    container.classList?.add('virtualized');
    const nearBottom = container.scrollHeight - container.scrollTop - container.clientHeight < 80;
    // Layout reads are limited to rows currently mounted in the scrollport.
    if (!ResizeObserver) {
      for (const entry of ordered) {
        if (entry.node?.parentNode === container) measuredHeight(entry);
      }
    }
    const heights = ordered.map((entry) => heightByKey.get(entry.key) || DEFAULT_MESSAGE_HEIGHT);
    const window = virtualTimelineWindow(
      heights,
      container.scrollTop,
      container.clientHeight || DEFAULT_MESSAGE_HEIGHT * 6,
    );
    const ranges = mergeRanges([[window.start, window.end], ...pinnedRanges(ordered, ownerDocument)]);
    const mounted = new Set(ranges.flatMap(([start, end]) => ordered.slice(start, end)));
    for (const entry of ordered) {
      if (entry.node?.parentNode === container && !mounted.has(entry)) release(entry);
    }
    const prefix = [0];
    for (const height of heights) prefix.push(prefix.at(-1) + height);
    const desired = [];
    let cursor = 0;
    for (const [index, [start, end]] of ranges.entries()) {
      desired.push(spacer(index, prefix[start] - prefix[cursor]));
      desired.push(...ordered.slice(start, end).map(materialize));
      cursor = end;
    }
    desired.push(spacer(ranges.length, prefix.at(-1) - prefix[cursor]));
    const wanted = new Set(desired);
    for (const child of Array.from(container.childNodes)) {
      if (!wanted.has(child)) container.removeChild(child);
    }
    // Insert/move gaps separately. Moving an already selected card with
    // insertBefore clears its native Range even when the final order is identical.
    const gaps = new Set(spacers.values());
    const nextCard = node => {
      while (gaps.has(node)) node = node.nextSibling;
      return node;
    };
    let anchor = nextCard(container.firstChild);
    for (const node of desired) {
      if (gaps.has(node)) continue;
      if (node === anchor) anchor = nextCard(node.nextSibling);
      else container.insertBefore(node, anchor);
    }
    anchor = null;
    for (let index = desired.length - 1; index >= 0; index--) {
      const node = desired[index];
      if (gaps.has(node) && (node.parentNode !== container || node.nextSibling !== anchor)) {
        container.insertBefore(node, anchor);
      }
      anchor = node;
    }
    if (ResizeObserver) {
      observeMounted(mounted);
    } else {
      // Older engines without ResizeObserver must measure newly inserted rows.
      const beforeHeight = prefix[window.start];
      for (const entry of mounted) measuredHeight(entry);
      const nextPrefix = [0];
      for (const entry of ordered) nextPrefix.push(nextPrefix.at(-1) + (heightByKey.get(entry.key) || DEFAULT_MESSAGE_HEIGHT));
      cursor = 0;
      for (const [index, [start, end]] of ranges.entries()) {
        spacer(index, nextPrefix[start] - nextPrefix[cursor]);
        cursor = end;
      }
      spacer(ranges.length, nextPrefix.at(-1) - nextPrefix[cursor]);
      if (!nearBottom) container.scrollTop += nextPrefix[window.start] - beforeHeight;
    }
    if (nearBottom) container.scrollTop = container.scrollHeight;
  }

  function queueVirtualPaint() {
    if (pendingPaint || !supportsVirtualTimeline || ordered.length < VIRTUAL_TIMELINE_THRESHOLD) return;
    // A synchronous render may already paint the latest scroll position.
    const paint = () => { if (pendingPaint === paint) paintVirtual(); };
    pendingPaint = paint;
    if (ownerDocument.defaultView?.requestAnimationFrame) ownerDocument.defaultView.requestAnimationFrame(paint);
    else queueMicrotask(paint);
  }

  if (supportsVirtualTimeline) {
    container.addEventListener('scroll', () => queueVirtualPaint(), { passive: true });
  }

  function reset() {
    container.replaceChildren();
    rendered.clear();
    ordered = [];
    heightByKey.clear();
    resizeObserver?.disconnect();
    resizeObserver = undefined;
    observedKeys.clear();
    pendingPaint = undefined;
    spacers.clear();
    container.classList?.remove('virtualized');
    activeSessionID = undefined;
  }

  function render(sessionID, messages) {
    if (sessionID !== activeSessionID) {
      reset();
      activeSessionID = sessionID;
    }
    const occurrences = new Map();
    const streamOccurrences = new Map();
    const next = new Map();
    const nextOrdered = [];
    for (const message of messages) {
      const streamAlias = streamKey(message, streamOccurrences);
      const key = message.id
        ? messageKey(message, occurrences)
        : streamAlias;
      const presentation = messagePresentation(message);
      let previous = rendered.get(key);
      if (!previous && message.id) {
        const streamed = rendered.get(streamAlias);
        if (streamed?.streaming) previous = streamed;
      }
      const changed = !previous || !samePresentation(previous.presentation, presentation);
      if (previous && previous.key !== key && heightByKey.has(previous.key)) {
        heightByKey.set(key, heightByKey.get(previous.key));
      }
      const entry = {
        key, presentation, message, streaming: !message.id,
        node: previous?.node,
        disclosures: previous?.disclosures,
        previousPresentation: previous?.presentation,
        needsUpdate: changed && Boolean(previous?.node),
      };
      next.set(key, entry);
      nextOrdered.push(entry);
    }

    rendered = next;
    ordered = nextOrdered;
    for (const key of heightByKey.keys()) {
      if (!next.has(key)) heightByKey.delete(key);
    }
    if (supportsVirtualTimeline && ordered.length >= VIRTUAL_TIMELINE_THRESHOLD) {
      paintVirtual();
      return;
    }
    resizeObserver?.disconnect();
    observedKeys.clear();
    pendingPaint = undefined;
    container.classList?.remove('virtualized');
    const nodes = ordered.map(materialize);
    const known = new Set(nodes);
    for (const child of Array.from(container.childNodes)) {
      if (!known.has(child)) container.removeChild(child);
    }
    let cursor = container.firstChild;
    for (const node of nodes) {
      if (node === cursor) cursor = cursor.nextSibling;
      else container.insertBefore(node, cursor);
    }
  }

  // applyEvent appends streaming text to the tail. When that row is outside
  // the window, keep its model fresh and let the next mount create its DOM.
  function updateOffscreenTail(sessionID, messages) {
    const entry = ordered.at(-1);
    const message = messages.at(-1);
    if (activeSessionID !== sessionID || messages.length !== ordered.length || !entry ||
        entry.node || message.role !== 'assistant' || message.completed ||
        entry.message.role !== message.role || entry.message.id !== message.id ||
        entry.message.turnID !== message.turnID || entry.message.toolCallID !== message.toolCallID) return false;
    entry.message = message;
    entry.presentation = messagePresentation(message);
    return true;
  }

  return { render, reset, updateOffscreenTail };
}
