// RemoteMqttClient is a shim with the MQTT.js surface the UI expects
// (connect/end/subscribe/unsubscribe/publish + on/off) backed by the Go HTTP
// API and a SockJS stream.
//
// Keeping the same shape as MQTT.js is what makes the connection UI portable:
// the components talk to `client.connected`, `client.on('message', ...)` and
// friends without knowing whether a browser socket or the Go broker session is
// behind them.
import * as api from './api';
import MqttStream from './stream';
import { base64Encode } from './format';
import { bumpDropped } from './metrics';

const EVENT_NAMES = ['connect', 'reconnect', 'close', 'disconnect', 'error', 'message', 'status', 'stats'];

export default class RemoteMqttClient {
  constructor(connID, options) {
    this.connID = connID;
    this.options = Object.assign({ resubscribe: true }, options || {});
    this.connected = false;
    this.state = 'idle';
    this.status = null;
    this._listeners = {};
    this._stream = null;
    this._sample = 1;
    this._topics = '';
    this._paused = false;
    this._pending = [];
    this._frame = null;
    this._destroyed = false;
    this._reopenTimer = null;
    EVENT_NAMES.forEach((name) => {
      this._listeners[name] = [];
    });
  }

  // ---- event emitter -----------------------------------------------------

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

  removeAllListeners(event) {
    if (event) {
      this._listeners[event] = [];
    } else {
      EVENT_NAMES.forEach((name) => {
        this._listeners[name] = [];
      });
    }
    return this;
  }

  listenerCount(event) {
    return (this._listeners[event] || []).length;
  }

  _emit(event, payload) {
    const list = this._listeners[event];
    if (!list || !list.length) {
      return;
    }
    list.slice().forEach((fn) => {
      try {
        fn(payload);
      } catch (err) {
        // eslint-disable-next-line no-console
        console.error(err);
      }
    });
  }

  // ---- stream ------------------------------------------------------------

  _params() {
    const params = { sample: this._sample > 1 ? this._sample : '' };
    if (this._topics) {
      params.topics = this._topics;
    }
    return params;
  }

  openStream() {
    this.closeStream();
    if (this._destroyed) {
      return;
    }
    const stream = new MqttStream(this.connID);
    this._stream = stream;
    stream.on('message', (frame) => this._onFrame(frame));
    stream.on('error', (err) => this._emit('error', err));
    stream.on('close', () => {
      if (this._destroyed) {
        return;
      }
      if (this.connected) {
        this._emit('close');
        this._scheduleReopen();
      }
    });
    stream.connect(this._params());
  }

  // _scheduleReopen retries the SockJS channel after a backend restart or a
  // proxy hiccup, so the UI starts updating again without a page reload.
  _scheduleReopen() {
    if (this._reopenTimer || this._destroyed) {
      return;
    }
    this._reopenTimer = window.setTimeout(() => {
      this._reopenTimer = null;
      if (!this._destroyed && this.connected) {
        this.openStream();
      }
    }, 3000);
  }

  closeStream() {
    if (this._reopenTimer) {
      window.clearTimeout(this._reopenTimer);
      this._reopenTimer = null;
    }
    if (this._stream) {
      this._stream.close();
      this._stream = null;
    }
  }

  setSample(sample) {
    const next = Number(sample) || 1;
    if (next === this._sample) {
      return;
    }
    this._sample = next;
    if (this._stream) {
      this.openStream();
    }
  }

  setTopicFilter(filter) {
    const next = filter || '';
    if (next === this._topics) {
      return;
    }
    this._topics = next;
    if (this._stream) {
      this.openStream();
    }
  }

  // pause stops delivering live frames to the UI without closing the stream;
  // the server keeps storing messages, so resuming re-reads history.
  pause() {
    this._paused = true;
  }

  resume() {
    this._paused = false;
    this._flushPending();
  }

  isPaused() {
    return this._paused;
  }

  _onFrame(frame) {
    if (!frame) {
      return;
    }
    if (frame.type === 'status') {
      this._applyStatus(frame.status);
      return;
    }
    if (frame.type === 'message') {
      if (this._paused) {
        this._pending.push(frame.message);
        if (this._pending.length > 5000) {
          this._pending = this._pending.slice(-2000);
        }
        return;
      }
      this._deliver(frame.message);
      return;
    }
    if (frame.type === 'stats') {
      this._emit('stats', frame);
      return;
    }
    if (frame.type === 'overflow') {
      bumpDropped(frame.dropped || 0);
      this._emit('error', new Error('stream overflow: ' + frame.dropped + ' messages dropped'));
      return;
    }
    if (frame.type === 'error') {
      this._emit('error', new Error(frame.error || 'stream error'));
    }
  }

  _deliver(message) {
    this._emit('message', message);
  }

  _flushPending() {
    if (!this._pending.length) {
      return;
    }
    const pending = this._pending;
    this._pending = [];
    pending.forEach((message) => this._deliver(message));
  }

  _applyStatus(status, opts) {
    if (!status) {
      return;
    }
    const silentError = !!(opts && opts.silentError);
    const previous = this.state;
    const previousError = this.status ? this.status.lastError : '';
    this.status = status;
    this.state = status.state;
    this.connected = status.state === 'connected';
    this._emit('status', status);
    if (this.connected && previous !== 'connected') {
      this._emit(previous === 'reconnecting' ? 'reconnect' : 'connect', status);
    }
    if (status.state === 'disconnected' && previous !== 'disconnected') {
      this._emit('disconnect', status);
    }
    if (!silentError && status.state === 'error' && (previous !== 'error' || status.lastError !== previousError)) {
      this._emit('error', new Error(status.lastError || 'connection error'));
    }
  }

  // ---- commands ----------------------------------------------------------

  async connect(overrides) {
    const res = await api.connect(this.connID, overrides || {});
    if (res && res.status) {
      // The caller inspects res.ok / res.error and reports connect failures directly;
      // emitting an 'error' event here too would produce a duplicate error toast.
      this._applyStatus(res.status, { silentError: true });
    }
    if (!res || res.ok !== false) {
      this.openStream();
    }
    return res;
  }

  end(force, cb) {
    const done = typeof cb === 'function' ? cb : function noop() {};
    api
      .disconnect(this.connID)
      .then((res) => {
        this.closeStream();
        this.connected = false;
        this.state = 'disconnected';
        done();
        return res;
      })
      .catch((err) => done(err));
  }

  async refreshStatus() {
    const st = await api.status(this.connID);
    // Initial/passive status refreshes should not toast historical lastError values.
    this._applyStatus(st, { silentError: true });
    return st;
  }

  subscribe(topic, opts, cb) {
    const callback = typeof cb === 'function' ? cb : function noop() {};
    const qos = (opts && opts.qos) || 0;
    const topics = Array.isArray(topic) ? topic : [topic];
    const filters = topics.map((t) => (typeof t === 'string' ? { topic: t, qos: qos } : t));
    api
      .subscribe(this.connID, filters)
      .then((res) => {
        if (res && res.subscriptions) {
          this.status = Object.assign({}, this.status, { subscriptions: res.subscriptions });
        }
        callback(null, filters.map(() => qos));
        return res;
      })
      .catch((err) => callback(err));
  }

  unsubscribe(topics, cb) {
    const callback = typeof cb === 'function' ? cb : function noop() {};
    api
      .unsubscribe(this.connID, Array.isArray(topics) ? topics : [topics])
      .then((res) => {
        if (res && res.subscriptions) {
          this.status = Object.assign({}, this.status, { subscriptions: res.subscriptions });
        }
        callback();
        return res;
      })
      .catch((err) => callback(err));
  }

  publish(topic, payload, opts, cb) {
    const callback = typeof cb === 'function' ? cb : function noop() {};
    const options = opts || {};
    let body;
    if (payload && payload.length !== undefined && typeof payload !== 'string') {
      // Uint8Array/Buffer: send base64 so binary payloads survive.
      let text = '';
      for (let i = 0; i < payload.length; i++) {
        text += String.fromCharCode(payload[i]);
      }
      body = { topic: topic, payload: window.btoa(text), encoding: 'base64' };
    } else {
      body = { topic: topic, payload: payload === undefined || payload === null ? '' : String(payload), encoding: 'utf8' };
    }
    body.qos = options.qos || 0;
    body.retain = !!options.retain;
    api
      .publish(this.connID, body)
      .then((res) => {
        callback();
        return res;
      })
      .catch((err) => callback(err));
  }

  // publishText is a convenience used by the publish panel: it lets the user
  // send text or a base64 payload without going through MQTT.js semantics.
  publishText(topic, payload, qos, retain, encoding) {
    return api.publish(this.connID, {
      topic: topic,
      payload: payload,
      encoding: encoding === 'base64' ? 'base64' : 'utf8',
      qos: qos || 0,
      retain: !!retain,
    });
  }

  destroy() {
    this._destroyed = true;
    this.closeStream();
    this.removeAllListeners();
  }
}

export { base64Encode };
