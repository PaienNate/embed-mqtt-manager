// MqttStream wraps sockjs-client for the backend's streaming channel.
//
// SockJS degrades from WebSocket to XHR-streaming/XHR-polling automatically, so
// the console keeps working behind proxies that block WebSocket or SSE.
//
// Server -> client frames (one JSON object per frame):
//   { type: "status",  status: {...} }
//   { type: "message", message: {...} }
//   { type: "stats",   received, bytesIn, dropped, storage }
//   { type: "overflow", dropped }
//   { type: "error",   error }
import SockJS from 'sockjs-client';
import { apiBase } from './api';

function query(params) {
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

export default class MqttStream {
  constructor(connID, options) {
    this.connID = connID;
    this.options = options || {};
    this.base = apiBase() + '/mqtt/' + encodeURIComponent(connID) + '/stream';
    this._listeners = { open: [], message: [], error: [], close: [] };
    this._sock = null;
    this._connected = false;
    this._closed = false;
  }

  url(params) {
    return this.base + query(params);
  }

  connect(params) {
    this.close();
    this._closed = false;
    const sock = new SockJS(this.url(params));
    this._sock = sock;
    sock.onopen = () => {
      this._connected = true;
      this._emit('open');
    };
    sock.onmessage = (event) => {
      let data;
      try {
        data = JSON.parse(event.data);
      } catch (err) {
        this._emit('error', new Error('mqtt stream: bad frame'));
        return;
      }
      this._emit('message', data);
    };
    sock.onerror = (err) => this._emit('error', err);
    sock.onclose = () => {
      this._connected = false;
      if (!this._closed) {
        this._emit('close');
      }
    };
  }

  isConnected() {
    return this._connected;
  }

  on(event, fn) {
    if (!this._listeners[event]) {
      this._listeners[event] = [];
    }
    this._listeners[event].push(fn);
    return this;
  }

  off(event, fn) {
    const list = this._listeners[event];
    if (!list) {
      return this;
    }
    const index = list.indexOf(fn);
    if (index >= 0) {
      list.splice(index, 1);
    }
    return this;
  }

  _emit(event, payload) {
    const list = this._listeners[event];
    if (!list) {
      return;
    }
    list.slice().forEach((fn) => {
      try {
        fn(payload);
      } catch (err) {
        // A listener must not break frame delivery.
        // eslint-disable-next-line no-console
        console.error(err);
      }
    });
  }

  close() {
    this._closed = true;
    if (this._sock) {
      try {
        this._sock.close();
      } catch (err) {
        // ignore: closing an already closed socket is fine
      }
      this._sock = null;
    }
    this._connected = false;
  }
}
