// Use product copy only. The tool inventory describes a target, not permission
// to dispatch an action or a guarantee about the next observed element.
const labels = {
  preview: {
    observe:'observe', click:'click', type:'replace text', select_text:'select text',
    insert_text:'insert text', drag:'drag inside a canvas', scroll:'scroll an observed element',
  },
  computer: {
    observe:'observe', press:'press', type_text:'replace text', scroll:'scroll', press_key:'press Enter or Escape',
  },
  textedit: {observe_document:'observe the document', append_text:'append text'},
};

export function supportedActions(value, base) {
  if (!['active','ready'].includes(base.state) || !base.id || !base.session ||
      !Object.hasOwn(labels, base.kind) || !Array.isArray(value.supportedActions)) return [];
  const allowed = labels[base.kind];
  return [...new Set(value.supportedActions.filter(name => typeof name === 'string' && Object.hasOwn(allowed, name)))];
}

export function actionSummary(kind, actions) {
  if (!actions?.length || !Object.hasOwn(labels, kind)) return '';
  const names = actions.filter(key => Object.hasOwn(labels[kind], key)).map(key => labels[kind][key]);
  return names.length ? 'Available when observed: ' + names.join(', ') + '. Current references and permissions still apply.' : '';
}

export function capabilityLabel(state, hidden) {
  if (hidden || state === 'unavailable' || state === 'unsupported') return 'Unavailable';
  if (state === 'connecting') return 'Connecting';
  if (state === 'active') return 'Active';
  if (state === 'pausing') return 'Pausing';
  if (state === 'paused') return 'You control';
  return state === 'ready' ? 'Ready' : 'Ready to connect';
}
