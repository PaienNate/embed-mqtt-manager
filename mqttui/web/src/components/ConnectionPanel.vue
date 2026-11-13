<template>
  <aside class="connection-panel">
    <div class="panel-actions">
      <button class="action primary" @click="create">{{ $t('connection.addConnection') }}</button>
      <button class="action" :class="{ active: isSettings }" @click="go('/settings')">{{ $t('settings.settings') }}</button>
      <button class="action" :class="{ active: searchVisible }" @click="toggleSearch">{{ $t('common.search') }}</button>
      <button class="action" :class="{ active: isAbout }" @click="go('/about')">{{ $t('about.about') }}</button>
      <button class="action" :class="{ active: showPerf }" @click="togglePerf">{{ $t('perf.title') }}</button>
    </div>

    <div v-show="searchVisible" class="panel-search">
      <el-input
        v-model="search"
        size="mini"
        clearable
        :placeholder="$t('connection.search')"
        prefix-icon="el-icon-search"
      />
    </div>

    <ConnectionsList
      :data="filtered"
      :connection-id="currentId"
      :colors="state.colors"
      :unread="unreadMap"
      @select="open"
      @reorder="reorder"
      @delete="remove"
    />
  </aside>
</template>

<script>
import * as api from '../mqtt/api';
import {
  state,
  orderedConnections,
  unreadOf,
  markSeen,
  refreshConnections,
  setOrder,
  setSetting,
} from '../mqtt/store';
import ConnectionsList from '../views/connections/ConnectionsList.vue';

export default {
  name: 'ConnectionPanel',
  components: { ConnectionsList },
  data() {
    return { state, search: '', searchVisible: false };
  },
  computed: {
    connections() {
      return orderedConnections();
    },
    filtered() {
      const text = this.search.trim().toLowerCase();
      if (!text) {
        return this.connections;
      }
      return this.connections.filter(
        (c) =>
          (c.name || '').toLowerCase().indexOf(text) >= 0 ||
          (c.broker || '').toLowerCase().indexOf(text) >= 0,
      );
    },
    currentId() {
      return (this.$route.params && this.$route.params.id) || '';
    },
    unreadMap() {
      const map = {};
      this.connections.forEach((c) => {
        map[c.id] = unreadOf(c.id);
      });
      return map;
    },
    isSettings() {
      return this.$route.name === 'Settings';
    },
    isAbout() {
      return this.$route.name === 'About';
    },
    showPerf() {
      return !!state.settings.showPerf;
    },
  },
  watch: {
    currentId(id) {
      if (id) {
        markSeen(id);
      }
    },
  },
  created() {
    refreshConnections();
    if (this.currentId) {
      markSeen(this.currentId);
    }
  },
  methods: {
    create() {
      this.go('/recent_connections/new');
    },
    go(path) {
      if (this.$route.path !== path) {
        this.$router.push(path).catch(() => {});
      }
    },
    toggleSearch() {
      this.searchVisible = !this.searchVisible;
      if (!this.searchVisible) {
        this.search = '';
      }
    },
    open(id) {
      if (this.$route.name === 'ConnectionDetails' && this.currentId === id) {
        return;
      }
      this.$router.push('/recent_connections/' + encodeURIComponent(id)).catch(() => {});
    },
    reorder(ids) {
      setOrder(ids);
    },
    togglePerf() {
      setSetting('showPerf', !state.settings.showPerf);
    },
    async remove(conn) {
      try {
        await this.$confirm(this.$t('connection.deleteConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      try {
        await api.deleteConnection(conn.id);
        await refreshConnections();
        if (conn.id === this.currentId) {
          this.go('/recent_connections');
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
  },
};
</script>
