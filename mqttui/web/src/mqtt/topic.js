// Topic matching for the client-side "only this topic" filter. Mirrors the Go
// matcher: '+' is one level, '#' is the rest.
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
