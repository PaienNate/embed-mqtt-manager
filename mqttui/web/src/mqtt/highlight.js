// JSON syntax highlighting for message bubbles.
//
// Only the JSON grammar is registered (highlight.js core + one language), which
// keeps the bundle small and matches what MQTTX highlights in its message list.
// highlight.js 10 is the line the MQTTX web client ships; 11 requires newer
// language features that IE11 cannot run.
import hljs from 'highlight.js/lib/core';
import json from 'highlight.js/lib/languages/json';

hljs.registerLanguage('json', json);

const MAX_CACHE = 120;
const cache = new Map();

export function escapeHTML(text) {
  return String(text)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

// looksLikeJSON is a cheap gate so plain text never reaches the highlighter.
export function looksLikeJSON(text) {
  const trimmed = String(text || '').trim();
  if (!trimmed) {
    return false;
  }
  const first = trimmed.charAt(0);
  const last = trimmed.charAt(trimmed.length - 1);
  if (!((first === '{' && last === '}') || (first === '[' && last === ']'))) {
    return false;
  }
  try {
    JSON.parse(trimmed);
    return true;
  } catch (err) {
    return false;
  }
}

// highlightJSON returns highlighted HTML for a JSON string. Invalid JSON (or a
// highlighter failure) falls back to escaped text so nothing can inject markup.
export function highlightJSON(text) {
  const source = String(text || '');
  if (!source) {
    return '';
  }
  const cached = cache.get(source);
  if (cached !== undefined) {
    return cached;
  }
  let html;
  if (!looksLikeJSON(source)) {
    html = escapeHTML(source);
  } else {
    try {
      html = hljs.highlight(source, { language: 'json', ignoreIllegals: true }).value;
    } catch (err) {
      html = escapeHTML(source);
    }
  }
  if (cache.size >= MAX_CACHE) {
    const firstKey = cache.keys().next().value;
    cache.delete(firstKey);
  }
  cache.set(source, html);
  return html;
}

export default hljs;
