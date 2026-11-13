<template>
  <div class="home-view">
    <connection-panel />
    <main class="app-main">
      <router-view />
    </main>
  </div>
</template>

<script>
import ConnectionPanel from './components/ConnectionPanel.vue';
import { refreshConnections, state, markSeen } from './mqtt/store';
import { setLocale } from './i18n/i18n';

export default {
  name: 'App',
  components: { ConnectionPanel },
  data() {
    return { timer: null };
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
};
</script>
