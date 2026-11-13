<template>
  <div class="perf-hud">
    <div class="hud-head">
      <span>{{ $t('perf.title') }}</span>
      <button class="hud-close" @click="$emit('close')">×</button>
    </div>

    <div class="hud-grid">
      <span>FPS</span><b>{{ fps }}</b>
      <span>DOM</span><b>{{ domNodes }}</b>
      <span>{{ $t('perf.heap') }}</span><b>{{ heapText }}</b>
      <span>{{ $t('perf.uiRate') }}</span><b>{{ uiRate }}/s</b>
      <span>{{ $t('perf.serverRate') }}</span><b>{{ serverRate }}/s</b>
      <span>{{ $t('perf.dropped') }}</span><b>{{ droppedText }}</b>
      <span>{{ $t('perf.storage') }}</span><b>{{ storageText }}</b>
      <span>{{ $t('perf.pool') }}</span><b>{{ poolSize }}</b>
    </div>

    <div class="hud-load">
      <button @click="startLoad(presets.small)">{{ $t('perf.presetSmall') }}</button>
      <button @click="startLoad(presets.mixed)">{{ $t('perf.presetMixed') }}</button>
      <button @click="startLoad(presets.big)">{{ $t('perf.presetBig') }}</button>
      <button class="danger" @click="stopLoad">{{ $t('perf.stop') }}</button>
    </div>
    <div class="hud-note">{{ loadText }}</div>
  </div>
</template>

<script>
import * as api from '../mqtt/api';
import { snapshot } from '../mqtt/metrics';
import { rows } from '../mqtt/messages';

// Presets mirror the traffic pattern under test: many small JSON payloads, a
// mixed stream, and a large-payload stream (512 KB each).
const PRESETS = {
  small: { rate: 3000, smallBytes: 1024, bigBytes: 0, bigEvery: 0 },
  mixed: { rate: 1000, smallBytes: 2048, bigBytes: 524288, bigEvery: 100 },
  big: { rate: 300, smallBytes: 512, bigBytes: 524288, bigEvery: 10 },
};

function loadURL() {
  return window.location.origin + '/demo/load';
}

export default {
  name: 'PerfHud',
  data() {
    return {
      presets: PRESETS,
      fps: 0,
      domNodes: 0,
      heapText: '-',
      uiRate: 0,
      serverRate: 0,
      serverReceived: 0,
      serverDropped: 0,
      storageText: '-',
      poolSize: 0,
      load: null,
      loadNote: '',
      frames: 0,
      lastSample: 0,
      lastReceived: 0,
      lastServerReceived: 0,
      lastServerAt: 0,
      destroyed: false,
    };
  },
  computed: {
    loadText() {
      if (this.load && this.load.running) {
        const cfg = this.load.config || {};
        return (
          this.$t('perf.running', { rate: cfg.rate || 0 }) +
          ' · ' +
          this.load.published +
          ' msg / ' +
          Math.round((this.load.bytes || 0) / (1024 * 1024)) +
          ' MB'
        );
      }
      return this.loadNote || this.$t('perf.idle');
    },
    droppedText() {
      return this.serverDropped + ' / ' + snapshot().dropped;
    },
  },
  created() {
    this.lastSample = Date.now();
    this.lastReceived = snapshot().received;
    this.raf = this.loopFPS.bind(this);
    window.requestAnimationFrame(this.raf);
    this.sampleTimer = window.setInterval(this.sample, 1000);
    this.loadTimer = window.setInterval(this.fetchLoad, 2000);
    this.fetchLoad();
  },
  beforeDestroy() {
    this.destroyed = true;
    window.clearInterval(this.sampleTimer);
    window.clearInterval(this.loadTimer);
  },
  methods: {
    loopFPS() {
      if (this.destroyed) {
        return;
      }
      this.frames++;
      window.requestAnimationFrame(this.raf);
    },
    async sample() {
      const now = Date.now();
      const dt = (now - this.lastSample) / 1000;
      this.fps = Math.round(this.frames / Math.max(dt, 0.001));
      this.frames = 0;
      this.lastSample = now;

      const snap = snapshot();
      this.uiRate = Math.round((snap.received - this.lastReceived) / Math.max(dt, 0.001));
      this.lastReceived = snap.received;
      this.domNodes = document.getElementsByTagName('*').length;
      if (window.performance && window.performance.memory) {
        this.heapText = Math.round(window.performance.memory.usedJSHeapSize / (1024 * 1024)) + ' MB';
      }

      const id = this.$route.params && this.$route.params.id;
      this.poolSize = id ? rows(id).length : 0;
      if (!id) {
        return;
      }
      try {
        const st = await api.status(id);
        const nowMs = Date.now();
        const delta = Math.max(0, (st.received || 0) - this.lastServerReceived);
        const seconds = this.lastServerAt ? Math.max((nowMs - this.lastServerAt) / 1000, 0.001) : 1;
        this.serverRate = Math.round(delta / seconds);
        this.lastServerReceived = st.received || 0;
        this.lastServerAt = nowMs;
        this.serverReceived = st.received || 0;
        this.serverDropped = st.dropped || 0;
        const storage = st.storage || {};
        this.storageText =
          (storage.files || 0) +
          'f/' +
          Math.round((storage.bytes || 0) / (1024 * 1024)) +
          'MB' +
          (storage.degraded ? '!' : '');
      } catch (err) {
        // keep the last values
      }
    },
    async fetchLoad() {
      try {
        this.load = await api.http.get(loadURL()).then((res) => res.data);
        this.loadNote = '';
      } catch (err) {
        this.load = null;
        if (err && err.response && err.response.status === 404) {
          this.loadNote = this.$t('perf.disabled');
        } else {
          this.loadNote = api.errorText(err);
        }
      }
    },
    async startLoad(cfg) {
      try {
        this.load = await api.http.post(loadURL(), cfg).then((res) => res.data);
        this.loadNote = '';
      } catch (err) {
        this.loadNote = api.errorText(err);
      }
    },
    async stopLoad() {
      try {
        await api.http.delete(loadURL());
        this.load = { running: false };
      } catch (err) {
        this.loadNote = api.errorText(err);
      }
    },
  },
};
</script>
