// Subscription metadata (colour, alias, enabled) is a UI concern, so it lives in
// localStorage keyed by connection id. The server only knows topic + QoS; after
// editing we reconcile the server subscription set with this list.
const KEY_PREFIX = 'mqttui.subs.';

export const predefinedColors = [
  '#34c388',
  '#2f7fd8',
  '#d99a2b',
  '#cf4b4b',
  '#8e6ad8',
  '#3aa7a7',
  '#d4693f',
  '#7a8699',
];

export function loadSubs(connID) {
  if (!connID) {
    return [];
  }
  try {
    const raw = localStorage.getItem(KEY_PREFIX + connID);
    const list = raw ? JSON.parse(raw) : [];
    return Array.isArray(list) ? list : [];
  } catch (err) {
    return [];
  }
}

export function saveSubs(connID, subs) {
  if (!connID) {
    return;
  }
  try {
    localStorage.setItem(KEY_PREFIX + connID, JSON.stringify(subs));
  } catch (err) {
    // storage unavailable: keep in memory only
  }
}

// mergeServerSubs adds entries the server knows but the local metadata does not,
// so a session created elsewhere still shows up with sane defaults.
export function mergeServerSubs(subs, serverSubs, colorFor) {
  const out = (subs || []).slice();
  const seen = {};
  out.forEach((s) => {
    seen[s.topic] = true;
  });
  (serverSubs || []).forEach((s) => {
    if (seen[s.topic]) {
      return;
    }
    out.push({
      topic: s.topic,
      qos: s.qos || 0,
      alias: '',
      color: colorFor ? colorFor(out.length) : predefinedColors[out.length % predefinedColors.length],
      disabled: false,
    });
  });
  return out;
}

export function nextColor(subs) {
  const used = (subs || []).map((s) => s.color);
  for (let i = 0; i < predefinedColors.length; i++) {
    if (used.indexOf(predefinedColors[i]) < 0) {
      return predefinedColors[i];
    }
  }
  return predefinedColors[(subs || []).length % predefinedColors.length];
}
