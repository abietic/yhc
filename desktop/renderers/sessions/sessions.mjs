const list = document.querySelector('#sessions');
const status = document.querySelector('#status');
const refresh = document.querySelector('#refresh');
const more = document.querySelector('#more');
let cursor = '';
let rows = [];
let backendStopped = false;

function timestamp(value) {
  if (typeof value !== 'string' || !value) return '';
  const parsed = new Date(value);
  return Number.isNaN(parsed.valueOf()) ? '' : parsed.toLocaleString();
}

function sessionRows(payload) {
  if (!Array.isArray(payload?.sessions)) throw new Error('Invalid session catalog');
  return payload.sessions;
}

function render() {
  list.replaceChildren(...rows.map((session) => {
    const row = document.createElement('li');
    const title = document.createElement('strong');
    title.textContent = session.workspace_label || session.id;
    const detail = document.createElement('small');
    detail.textContent = [session.git_branch, session.id, timestamp(session.updated_at)].filter(Boolean).join(' · ');
    row.append(title, detail);
    return row;
  }));
}

async function load(replace) {
  refresh.disabled = true;
  more.disabled = true;
  status.textContent = 'Loading sessions…';
  try {
    const payload = await window.yhcDesktop.api('listDurableSessions', {
      cursor: replace ? '' : cursor,
      limit: 50,
    });
    if (backendStopped) return;
    const page = sessionRows(payload);
    rows = replace ? page : [...rows, ...page];
    cursor = typeof payload?.next_cursor === 'string' ? payload.next_cursor : '';

    render();
    status.textContent = rows.length ? `${rows.length} saved session${rows.length === 1 ? '' : 's'}` : 'No saved sessions.';
    more.hidden = !(payload.has_more && cursor);
  } catch {
    if (backendStopped) return;
    if (replace) {
      rows = [];
      render();
    }
    more.hidden = true;
    status.textContent = 'Sessions are unavailable. Refresh after the local backend is ready.';
  } finally {
    refresh.disabled = backendStopped;
    more.disabled = backendStopped;
  }
}

window.yhcDesktop.onBackendExit(() => {
  backendStopped = true;
  refresh.disabled = true;
  more.hidden = true;
  status.textContent = 'The local backend stopped. Restart Desktop to refresh saved sessions.';
});
refresh.addEventListener('click', () => { void load(true); });
more.addEventListener('click', () => { void load(false); });
void load(true);
