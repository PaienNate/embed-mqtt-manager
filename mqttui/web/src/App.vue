<template>
  <div class="home-view">
    <connection-panel />
    <main class="app-main">
      <router-view />
    </main>
    <perf-hud v-if="showPerf" @close="closePerf" />
  </div>
</template>

<script>
import ConnectionPanel from './components/ConnectionPanel.vue';
import PerfHud from './components/PerfHud.vue';
import { refreshConnections, state, markSeen, setSetting } from './mqtt/store';
import { setLocale } from './i18n/i18n';

export default {
  name: 'App',
  components: { ConnectionPanel, PerfHud },
  data() {
    return { timer: null };
  },
  computed: {
    showPerf() {
      return !!state.settings.showPerf;
    },
  },
  created() {
    setLocale(state.settings.lang);
    if (typeof window.globalChangeTheme === 'function') {
      window.globalChangeTheme(state.settings.theme);
    }
    refreshConnections();
    this.timer = window.setInterval(() => {
      refreshConnections();
      const id = this.$route && this.$route.params ? this.$route.params.id : '';
      if (id) {
        markSeen(id);
      }
    }, 4000);
  },
  beforeDestroy() {
    if (this.timer) {
      window.clearInterval(this.timer);
    }
  },
  methods: {
    closePerf() {
      setSetting('showPerf', false);
    },
  },
};
</script>
