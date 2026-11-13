// Topic matching for the client-side "only this topic" filter. Mirrors the Go
// matcher: '+' is one level, '#' is the rest.
// matchSearchTopic mirrors MQTTX's topic search: lower case, strip spaces and
// treat the query as a regular expression with the special characters escaped.
export function matchSearchTopic(topic, query) {
  if (!query) {
    return true;
  }
  const key = String(topic || '')
    .toLowerCase()
    .replace(/\s+/g, '');
  const needle = String(query)
    .toLowerCase()
    .replace(/\s+/g, '')
    .replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  try {
    return new RegExp(needle).test(key);
  } catch (err) {
    return key.indexOf(needle) >= 0;
  }
}

export function matchTopic(pattern, topic) {
  if (!pattern) {
    return true;
  }
  if (!topic) {
    return false;
  }
  const p = String(pattern).split('/');
  const t = String(topic).split('/');
  for (let i = 0; i < p.length; i++) {
    if (p[i] === '#') {
      return true;
    }
    if (i >= t.length) {
      return false;
    }
    if (p[i] === '+') {
      continue;
    }
    if (p[i] !== t[i]) {
      return false;
    }
  }
  return p.length === t.length;
}
