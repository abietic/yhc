import { activeInteraction, canEditDraft } from './state.mjs';

// The textarea is shared across sessions. Keep its positions in this document
// only, never in persisted drafts or in the backend's session state.
export function mountDraftSelection(input) {
  const saved = new Map();
  const doc = input.ownerDocument;
  let id, editing = false, composing = false, tab = false, allowed = false;
  // A read temporarily disables the shared textarea. Only retain the
  // position for an otherwise editable, unchanged saved draft.
  const reading = (session, loads, key) => session?.status === 'restoring' &&
    !session.live && session.durable && session.resumable && !session.import_required &&
    loads?.has(key) && canEditDraft({...session, status:'saved'});
  const eligible = (session, loads, key) => session?.draft && !activeInteraction(session) &&
    (canEditDraft(session) || reading(session, loads, key));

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
  return (sessions, next, enabled, loads) => {
    for (const [key, position] of saved) {
      if (!eligible(sessions[key], loads, key) || sessions[key].draft !== position.draft) saved.delete(key);
    }
    const previous = sessions[id];
    const paused = reading(sessions[next], loads, next);
    if ((id !== next || paused) && editing && !composing &&
        eligible(previous, loads, id) && previous.draft === input.value) {
      saved.set(id, {draft:input.value, start:input.selectionStart, end:input.selectionEnd,
        direction:input.selectionDirection});
    }
    if (id !== next) {
      editing = composing = tab = false;
      // Assigning an identical string is a no-op, even for a different session.
      if (input.value && input.value === sessions[next]?.draft) input.setSelectionRange(0,0);
      id = next;
    }
    allowed = enabled && !activeInteraction(sessions[id]);
    if (!allowed) {
      editing = false;
      if (!paused) saved.delete(id);
    }
  };
}
