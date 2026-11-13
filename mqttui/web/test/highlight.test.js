// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { escapeHTML, highlightJSON, looksLikeJSON } from '../src/mqtt/highlight';

describe('json highlighting', () => {
  it('detects JSON payloads only', () => {
    expect(looksLikeJSON('{"a":1}')).toBe(true);
    expect(looksLikeJSON('[1,2,3]')).toBe(true);
    expect(looksLikeJSON('hello')).toBe(false);
    expect(looksLikeJSON('{"broken":}')).toBe(false);
    expect(looksLikeJSON('')).toBe(false);
  });

  it('emits highlight.js token spans for JSON', () => {
    const html = highlightJSON('{"device":"sensor-1","temp":24.5,"ok":true}');
    expect(html).toContain('hljs-attr');
    expect(html).toContain('hljs-string');
    expect(html).toContain('hljs-number');
    expect(html).toContain('hljs-literal');
  });

  it('escapes non-JSON text instead of injecting markup', () => {
    const html = highlightJSON('<script>alert(1)</script>');
    expect(html).not.toContain('<script>');
    expect(html).toContain('&lt;script&gt;');
  });

  it('escapes HTML special characters', () => {
    expect(escapeHTML(`<a href="x">'&'</a>`)).toBe(
      '&lt;a href=&quot;x&quot;&gt;&#39;&amp;&#39;&lt;/a&gt;',
    );
  });
});
