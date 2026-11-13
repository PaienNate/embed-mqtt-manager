<template>
  <div class="connections">
    <transition name="slide">
      <div v-show="showList" class="left-list">
        <div class="left-list-topbar">
          <h1 class="titlebar">{{ $t('connection.list') }}</h1>
          <div class="left-list-tailbar">
            <el-tooltip :content="$t('connection.search')" placement="bottom" :open-delay="400">
              <button class="icon-btn" @click="toggleSearch"><i class="el-icon-search"></i></button>
            </el-tooltip>
            <el-tooltip :content="$t('connection.hideList')" placement="bottom" :open-delay="400">
              <button class="icon-btn" @click="setShowList(false)"><i class="el-icon-d-arrow-left"></i></button>
            </el-tooltip>
          </div>
        </div>
        <div v-show="searchVisible" class="left-search">
          <el-input
            v-model="search"
            size="mini"
            clearable
            prefix-icon="el-icon-search"
            :placeholder="$t('connection.search')"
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
      </div>
    </transition>

    <div :class="['connections-view', { 'is-list-hidden': !showList }]">
      <button v-if="!showList" class="icon-btn show-list-btn" @click="setShowList(true)">
        <i class="el-icon-d-arrow-right"></i>
      </button>

      <EmptyPage v-if="showEmpty" @create="toNew" />
      <ConnectionForm
        v-else-if="oper"
        :mode="oper"
        :record="editingRecord"
        :certs="state.certs"
        @saved="onSaved"
        @cancel="backToList"
      />
      <ConnectionsDetail
        v-else-if="currentRecord"
        :key="currentRecord.id"
        :record="currentRecord"
        :certs="state.certs"
        :connect-on-open="connectOnOpen"
        @deleted="onDeleted"
        @changed="refresh"
      />
      <EmptyPage v-else @create="toNew" />
    </div>
  </div>
</template>

<script>
import * as api from '../../mqtt/api';
import {
  state,
  orderedConnections,
  unreadOf,
  markSeen,
  refreshConnections,
  refreshCerts,
  setOrder,
  setSetting,
  setColor,
} from '../../mqtt/store';
import EmptyPage from '../../components/EmptyPage.vue';
import ConnectionsList from './ConnectionsList.vue';
import ConnectionForm from './ConnectionForm.vue';
import ConnectionsDetail from './ConnectionsDetail.vue';

export default {
  name: 'Connections',
  components: { EmptyPage, ConnectionsList, ConnectionForm, ConnectionsDetail },
  data() {
    return {
      state,
      search: '',
      searchVisible: false,
    };
  },
  computed: {
    showList() {
      return state.settings.showList !== false;
    },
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
    currentRecord() {
      return this.connections.find((c) => c.id === this.currentId) || null;
    },
    oper() {
      if (this.$route.name === 'NewConnection') {
        return 'new';
      }
      if (this.$route.name === 'EditConnection') {
        return 'edit';
      }
      return '';
    },
    editingRecord() {
      return this.oper === 'edit' ? this.currentRecord : null;
    },
    showEmpty() {
      return !this.oper && !this.currentRecord;
    },
    connectOnOpen() {
      return this.$route.query && this.$route.query.connect === '1';
    },
    unreadMap() {
      const map = {};
      this.connections.forEach((c) => {
        map[c.id] = unreadOf(c.id);
      });
      return map;
    },
  },
  watch: {
    currentId(id) {
      if (id && this.$route.name === 'ConnectionDetails') {
        markSeen(id);
      }
    },
  },
  created() {
    this.refresh();
    if (this.currentId) {
      markSeen(this.currentId);
    }
  },
  methods: {
    async refresh() {
      await Promise.all([refreshConnections(), refreshCerts()]);
      if (this.currentId) {
        markSeen(this.currentId);
      }
    },
    open(id) {
      if (this.$route.params.id === id && this.$route.name === 'ConnectionDetails') {
        return;
      }
      this.$router.push('/recent_connections/' + encodeURIComponent(id)).catch(() => {});
    },
    toNew() {
      this.$router.push('/recent_connections/new').catch(() => {});
    },
    backToList() {
      this.$router.push('/recent_connections').catch(() => {});
    },
    async onSaved(conn, options) {
      const opts = options || {};
      if (opts.color) {
        // Colour is a UI concern; keep it beside the connection.
        setColor(conn.id, opts.color);
      }
      await refreshConnections();
      const target = '/recent_connections/' + encodeURIComponent(conn.id);
      this.$router.push(opts.connect ? target + '?connect=1' : target).catch(() => {});
    },
    async onDeleted() {
      await refreshConnections();
      this.backToList();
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
          this.backToList();
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    reorder(ids) {
      setOrder(ids);
    },
    toggleSearch() {
      this.searchVisible = !this.searchVisible;
      if (!this.searchVisible) {
        this.search = '';
      }
    },
    setShowList(value) {
      setSetting('showList', value);
    },
  },
};
</script>
