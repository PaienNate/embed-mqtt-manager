// Message pools live outside Vue's reactivity on purpose.
//
// Vue 2 walks every property of a reactive object to install getters; with
// thousands of messages that is the exact cost that made the original MQTTX
// client unusable at scale. The pool is a plain array of frozen rows and the
// list component re-renders from a version counter instead.

const MAX_ROWS = 2000;

const pools = new Map();

function blank() {
  return { list: [], seen: Object.create(null) };
}

export function pool(connID) {
  let p = pools.get(connID);
  if (!p) {
    p = blank();
    pools.set(connID, p);
  }
  return p;
}

export function resetPool(connID) {
  pools.set(connID, blank());
}

export function frozen(entry) {
  return Object.freeze(entry);
}

// appendRows adds newer messages, keeping the newest MAX_ROWS rows.
export function appendRows(connID, entries) {
  const p = pool(connID);
  let added = 0;
  for (let i = 0; i < entries.length; i++) {
    const entry = entries[i];
    if (p.seen[entry.seq]) {
      continue;
    }
    p.seen[entry.seq] = true;
    p.list.push(frozen(entry));
    added++;
  }
  if (p.list.length > MAX_ROWS) {
    p.list = p.list.slice(p.list.length - MAX_ROWS);
    p.seen = Object.create(null);
    for (let i = 0; i < p.list.length; i++) {
      p.seen[p.list[i].seq] = true;
    }
  }
  return added;
}

// prependRows adds older messages (paging upwards) at the front.
export function prependRows(connID, entries) {
  const p = pool(connID);
  const fresh = [];
  for (let i = 0; i < entries.length; i++) {
    const entry = entries[i];
    if (p.seen[entry.seq]) {
      continue;
    }
    p.seen[entry.seq] = true;
    fresh.push(frozen(entry));
  }
  if (fresh.length) {
    p.list = fresh.concat(p.list);
    if (p.list.length > MAX_ROWS * 2) {
      p.list = p.list.slice(p.list.length - MAX_ROWS * 2);
    }
  }
  return fresh.length;
}

// setRows replaces the whole pool (history reload or search results).
export function setRows(connID, entries) {
  const p = blank();
  for (let i = 0; i < entries.length; i++) {
    const entry = entries[i];
    if (p.seen[entry.seq]) {
      continue;
    }
    p.seen[entry.seq] = true;
    p.list.push(frozen(entry));
  }
  pools.set(connID, p);
  return p.list.length;
}

export function rows(connID) {
  return pool(connID).list;
}

export function firstSeq(connID) {
  const list = pool(connID).list;
  return list.length ? list[0].seq : 0;
}

export function lastSeq(connID) {
  const list = pool(connID).list;
  return list.length ? list[list.length - 1].seq : 0;
}

// removeRow drops one row (single message delete) from the pool.
export function removeRow(connID, seq) {
  const p = pool(connID);
  let index = -1;
  for (let i = 0; i < p.list.length; i++) {
    if (p.list[i].seq === seq) {
      index = i;
      break;
    }
  }
  if (index < 0) {
    return false;
  }
  p.list.splice(index, 1);
  delete p.seen[seq];
  return true;
}

export function clearPool(connID) {
  resetPool(connID);
}
