// Shared UI state. Connections, colours, ordering and unread counters live here
// so the left connection list, the detail page and the settings page agree
// without prop drilling. Messages themselves stay outside Vue reactivity (see
// mqtt/messages.js).
import Vue from 'vue';
import * as api from './api';
import { loadSettings, saveSettings } from './settings';

const COLORS_KEY = 'mqttui.colors';
const ORDER_KEY = 'mqttui.order';
const SEEN_KEY = 'mqttui.seen';

function loadJSON(key, fallback) {
  try {
    const raw = localStorage.getItem(key);
    return raw ? JSON.parse(raw) : fallback;
  } catch (err) {
    return fallback;
  }
}

function saveJSON(key, value) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch (err) {
    // ignore storage failures
  }
}

export const state = Vue.observable({
  settings: loadSettings(),
  connections: [],
  certs: [],
  colors: loadJSON(COLORS_KEY, {}),
  order: loadJSON(ORDER_KEY, []),
  seen: loadJSON(SEEN_KEY, {}),
  loading: false,
  lastError: '',
});

export function setSetting(key, value) {
  state.settings[key] = value;
  saveSettings(state.settings);
}

export function colorOf(id) {
  return state.colors[id] || '#34c388';
}

export function setColor(id, color) {
  if (!id) {
    return;
  }
  state.colors[id] = color || '#34c388';
  saveJSON(COLORS_KEY, state.colors);
}

// orderedConnections sorts by the persisted drag order, then by name.
export function orderedConnections() {
  const list = state.connections.slice();
  const index = {};
  state.order.forEach((id, i) => {
    index[id] = i;
  });
  list.sort((a, b) => {
    const ai = index[a.id];
    const bi = index[b.id];
    if (ai === undefined && bi === undefined) {
      return (a.name || '').localeCompare(b.name || '');
    }
    if (ai === undefined) {
      return 1;
    }
    if (bi === undefined) {
      return -1;
    }
    return ai - bi;
  });
  return list;
}

export function setOrder(ids) {
  state.order = ids.slice();
  saveJSON(ORDER_KEY, state.order);
}

function connectionByID(id) {
  for (let i = 0; i < state.connections.length; i++) {
    if (state.connections[i].id === id) {
      return state.connections[i];
    }
  }
  return null;
}

export function unreadOf(id) {
  const conn = connectionByID(id);
  if (!conn) {
    return 0;
  }
  const seen = state.seen[id] || 0;
  return Math.max(0, (conn.received || 0) - seen);
}

export function markSeen(id) {
  const conn = connectionByID(id);
  if (!conn) {
    return;
  }
  state.seen[id] = conn.received || 0;
  saveJSON(SEEN_KEY, state.seen);
}

let refreshInFlight = null;

export function refreshConnections() {
  if (refreshInFlight) {
    return refreshInFlight;
  }
  state.loading = true;
  refreshInFlight = api
    .listConnections()
    .then((list) => {
      state.connections = list;
      state.lastError = '';
    })
    .catch((err) => {
      state.lastError = api.errorText(err);
    })
    .finally(() => {
      state.loading = false;
      refreshInFlight = null;
    });
  return refreshInFlight;
}

export async function refreshCerts() {
  try {
    const data = await api.listCerts();
    state.certs = data.certs || [];
  } catch (err) {
    state.certs = [];
  }
}

export function findConnection(id) {
  return connectionByID(id);
}
