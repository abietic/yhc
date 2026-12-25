import { activeInteraction, canEditDraft } from './state.mjs';

// The textarea is shared across sessions. Keep its positions in this document
// only, never in persisted drafts or in the backend's session state.
export function mountDraftSelection(input) {
  const saved = new Map();
  const doc = input.ownerDocument;
  let id, editing = false, composing = false, tab = false, allowed = false;
  const eligible = session => session?.draft && canEditDraft(session) && !activeInteraction(session);

  doc.addEventListener('keydown', event => {
    tab = event.key === 'Tab' && !event.defaultPrevented && !event.isComposing &&
      !event.metaKey && !event.ctrlKey && !event.altKey;
  });
  doc.addEventListener('keyup', () => { tab = false; });
  doc.addEventListener('pointerdown', () => {
    tab = false;
    if (composing) editing = false;
  }, true);
  input.addEventListener('compositionstart', () => { composing = true; saved.delete(id); });
  input.addEventListener('compositionend', () => { composing = false; });
  doc.addEventListener('focusin', event => {
    const keyboard = tab;
    tab = false;
    if (event.target !== input) return;
    const position = saved.get(id);
    saved.delete(id);
    editing = allowed && !input.disabled && !composing;
    if (keyboard && editing && position && position.draft === input.value) {
      input.setSelectionRange(position.start, position.end, position.direction);
    }
  });

  // Called before render replaces the previous draft. A passive render must
  // neither focus the input nor overwrite a pending position with 0–0.
  return (sessions, next, enabled) => {
    for (const [key, position] of saved) {
      if (!eligible(sessions[key]) || sessions[key].draft !== position.draft) saved.delete(key);
    }
    if (id !== next) {
      const previous = sessions[id];
      if (editing && !composing && eligible(previous) && previous.draft === input.value) {
        saved.set(id, {draft:input.value, start:input.selectionStart, end:input.selectionEnd,
          direction:input.selectionDirection});
      }
      editing = composing = tab = false;
      // Assigning an identical string is a no-op, even for a different session.
      if (input.value && input.value === sessions[next]?.draft) input.setSelectionRange(0,0);
      id = next;
    }
    allowed = enabled && !activeInteraction(sessions[id]);
    if (!allowed) {
      editing = false;
      saved.delete(id);
    }
  };
}
