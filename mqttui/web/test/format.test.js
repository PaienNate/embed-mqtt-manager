// @vitest-environment node
import { describe, expect, it, beforeAll } from 'vitest';

// format.js uses window.atob/btoa (IE11 has them, Node has Buffer), so install
// a tiny window shim before importing the module.
beforeAll(() => {
  globalThis.window = {
    atob: (s) => Buffer.from(s, 'base64').toString('binary'),
    btoa: (s) => Buffer.from(s, 'binary').toString('base64'),
  };
});

describe('format helpers', () => {
  it('round trips UTF-8 including astral code points', () => {
    const { utf8Encode, utf8Decode } = require('../src/mqtt/format');
    const text = '你好 MQTT 🌍';
    const bytes = utf8Encode(text);
    expect(bytes.length).toBeGreaterThan(text.length);
    expect(utf8Decode(bytes)).toBe(text);
  });

  it('encodes and decodes base64 payloads', () => {
    const { base64Encode, base64Decode, payloadText } = require('../src/mqtt/format');
    const encoded = base64Encode('hello 世界');
    const bytes = base64Decode(encoded);
    expect(Buffer.from(bytes).toString('utf8')).toBe('hello 世界');
    expect(payloadText({ payload: encoded })).toBe('hello 世界');
    expect(payloadText({ payload: encoded, text: 'preferred' })).toBe('preferred');
  });

  it('renders a hex dump and truncation marker', () => {
    const { base64Encode, hexDump } = require('../src/mqtt/format');
    const dump = hexDump({ payload: base64Encode('abcdef') }, 4);
    expect(dump).toContain('61 62 63 64');
    expect(dump).toContain('(6 bytes)');
  });

  it('formats byte counts', () => {
    const { formatBytes } = require('../src/mqtt/format');
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(2048)).toBe('2.0 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB');
  });
});
