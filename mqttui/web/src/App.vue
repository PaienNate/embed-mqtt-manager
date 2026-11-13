<template>
  <div class="home-view">
    <leftbar />
    <router-view />
  </div>
</template>

<script>
import Leftbar from './components/Leftbar.vue';
import { refreshConnections, state, markSeen } from './mqtt/store';
import i18n, { setLocale } from './i18n/i18n';

export default {
  name: 'App',
  components: { Leftbar },
  data() {
    return { timer: null };
  },
  created() {
    // Keep the settings page's language/theme in sync with the persisted values.
    setLocale(state.settings.lang);
    if (typeof window.globalChangeTheme === 'function') {
      window.globalChangeTheme(state.settings.theme);
    }
    refreshConnections();
    this.timer = window.setInterval(() => {
      refreshConnections();
      const id = this.$route && this.$route.params ? this.$route.params.id : '';
      if (id && this.$route.name === 'ConnectionDetails') {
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
