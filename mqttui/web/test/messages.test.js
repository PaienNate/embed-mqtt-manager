// @vitest-environment node
import { describe, expect, it, beforeEach } from 'vitest';

const pool = require('../src/mqtt/messages');

function rows(count, start) {
  const out = [];
  for (let i = 0; i < count; i++) {
    out.push({ seq: (start || 1) + i, topic: 't/' + i, payload: 'cGF5bG9hZA==', ts: 1 });
  }
  return out;
}

describe('message pool', () => {
  beforeEach(() => {
    pool.resetPool('conn1');
  });

  it('deduplicates by seq and keeps order', () => {
    pool.appendRows('conn1', rows(2));
    pool.appendRows('conn1', rows(2)); // same seqs again
    expect(pool.rows('conn1').map((r) => r.seq)).toEqual([1, 2]);
  });

  it('prepends older rows without duplicating', () => {
    pool.appendRows('conn1', rows(2, 3));
    pool.prependRows('conn1', rows(2, 1));
    expect(pool.rows('conn1').map((r) => r.seq)).toEqual([1, 2, 3, 4]);
    expect(pool.firstSeq('conn1')).toBe(1);
    expect(pool.lastSeq('conn1')).toBe(4);
  });

  it('freezes rows so Vue never installs reactivity on payloads', () => {
    pool.appendRows('conn1', rows(1));
    expect(Object.isFrozen(pool.rows('conn1')[0])).toBe(true);
  });

  it('caps the pool at 2000 rows', () => {
    pool.appendRows('conn1', rows(2100));
    const list = pool.rows('conn1');
    expect(list.length).toBe(2000);
    expect(list[0].seq).toBe(101);
  });

  it('replaces the pool on search results', () => {
    pool.appendRows('conn1', rows(5));
    pool.setRows('conn1', rows(2, 100));
    expect(pool.rows('conn1').map((r) => r.seq)).toEqual([100, 101]);
  });
});
