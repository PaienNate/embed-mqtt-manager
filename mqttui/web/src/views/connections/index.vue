<template>
  <div class="connections-view">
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
</template>

<script>
import {
  state,
  orderedConnections,
  refreshConnections,
  refreshCerts,
  setColor,
  markSeen,
} from '../../mqtt/store';
import EmptyPage from '../../components/EmptyPage.vue';
import ConnectionForm from './ConnectionForm.vue';
import ConnectionsDetail from './ConnectionsDetail.vue';

export default {
  name: 'Connections',
  components: { EmptyPage, ConnectionForm, ConnectionsDetail },
  data() {
    return { state };
  },
  computed: {
    connections() {
      return orderedConnections();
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
    toNew() {
      this.$router.push('/recent_connections/new').catch(() => {});
    },
    backToList() {
      this.$router.push('/recent_connections').catch(() => {});
    },
    async onSaved(conn, options) {
      const opts = options || {};
      if (opts.color) {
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
  },
};
</script>
