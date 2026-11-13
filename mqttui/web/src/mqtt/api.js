import axios from 'axios';

// window.__MQTTUI__ is injected by the Go handler when index.html is served, so
// the SPA works under any host prefix (mqttui, /ops/mqtt, ...).
function runtimeConfig() {
  return (typeof window !== 'undefined' && window.__MQTTUI__) || {};
}

export function apiBase() {
  const cfg = runtimeConfig();
  return String(cfg.apiBase || '/mqttui/api').replace(/\/+$/, '');
}

export function isReadOnly() {
  return !!runtimeConfig().readOnly;
}

export function storeEnabled() {
  return !!runtimeConfig().storeEnabled;
}

export function version() {
  return runtimeConfig().version || '';
}

export const http = axios.create({
  baseURL: apiBase(),
  timeout: 30000,
  // The Go API requires JSON bodies; axios sends this only when a body exists,
  // which is exactly what the handlers want.
  headers: { Accept: 'application/json' },
});

function unwrap(promise) {
  return promise.then((res) => res.data);
}

export function errorText(err) {
  if (!err) {
    return 'unknown error';
  }
  if (err.response && err.response.data && err.response.data.error) {
    return err.response.data.error;
  }
  if (err.message) {
    return err.message;
  }
  return String(err);
}

export function listConnections() {
  return unwrap(http.get('/connections')).then((data) => data.connections || []);
}

export function createConnection(body) {
  return unwrap(http.post('/connections', body));
}

export function updateConnection(id, body) {
  return unwrap(http.put('/connections/' + encodeURIComponent(id), body));
}

export function deleteConnection(id) {
  return unwrap(http.delete('/connections/' + encodeURIComponent(id)));
}

export function testConnection(body) {
  return unwrap(http.post('/connections/test', body));
}

export function connect(id, overrides) {
  return unwrap(http.post('/mqtt/' + encodeURIComponent(id) + '/connect', overrides || {}));
}

export function disconnect(id) {
  return unwrap(http.post('/mqtt/' + encodeURIComponent(id) + '/disconnect', {}));
}

export function status(id) {
  return unwrap(http.get('/mqtt/' + encodeURIComponent(id) + '/status'));
}

export function subscribe(id, topics) {
  return unwrap(http.post('/mqtt/' + encodeURIComponent(id) + '/subscribe', { topics: topics }));
}

export function unsubscribe(id, topics) {
  return unwrap(http.post('/mqtt/' + encodeURIComponent(id) + '/unsubscribe', { topics: topics }));
}

export function publish(id, body) {
  return unwrap(http.post('/mqtt/' + encodeURIComponent(id) + '/publish', body));
}

export function messages(id, params) {
  return unwrap(http.get('/mqtt/' + encodeURIComponent(id) + '/messages', { params: params })).then(
    (data) => data.messages || [],
  );
}

export function searchMessages(id, params) {
  return unwrap(http.get('/mqtt/' + encodeURIComponent(id) + '/messages/search', { params: params })).then(
    (data) => data.messages || [],
  );
}

export function deleteMessage(id, seq) {
  return unwrap(http.delete('/mqtt/' + encodeURIComponent(id) + '/messages', { params: { seq: seq } }));
}

export function clearMessages(id) {
  return unwrap(http.delete('/mqtt/' + encodeURIComponent(id) + '/messages', { params: { all: 1 } }));
}

export function deleteMessagesInRange(id, from, to) {
  return unwrap(http.delete('/mqtt/' + encodeURIComponent(id) + '/messages', { params: { from: from, to: to } }));
}

export function listCerts() {
  return unwrap(http.get('/tls/certs'));
}

export function uploadCert(body) {
  return unwrap(http.post('/tls/certs', body));
}

export function deleteCert(id) {
  return unwrap(http.delete('/tls/certs/' + encodeURIComponent(id)));
}

// buildQuery avoids URLSearchParams, which IE11 does not have.
export function buildQuery(params) {
  const parts = [];
  Object.keys(params || {}).forEach((key) => {
    const value = params[key];
    if (value === undefined || value === null || value === '') {
      return;
    }
    parts.push(encodeURIComponent(key) + '=' + encodeURIComponent(value));
  });
  return parts.length ? '?' + parts.join('&') : '';
}

export function exportUrl(id, params) {
  return apiBase() + '/mqtt/' + encodeURIComponent(id) + '/messages/export' + buildQuery(params);
}
