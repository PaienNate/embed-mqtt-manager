<template>
  <div class="detail">
    <div class="detail-header">
      <div class="title-line">
        <span class="dot" :class="state"></span>
        <span class="name">{{ connection.name }}</span>
        <el-tag size="mini" :type="stateTagType">{{ stateText }}</el-tag>
        <span class="broker">{{ connection.broker }}</span>
        <el-button
          v-if="state !== 'connected'"
          type="primary"
          size="mini"
          :loading="busy"
          :disabled="readOnly"
          @click="connect"
        >{{ $t('common.connect') }}</el-button>
        <el-button v-else size="mini" :loading="busy" :disabled="readOnly" @click="disconnect">{{ $t('common.disconnect') }}</el-button>
        <el-button
          v-if="connection.source === 'store' && !readOnly"
          size="mini"
          icon="el-icon-edit"
          @click="$emit('edit', connection)"
        ></el-button>
        <el-button
          v-if="connection.source === 'store' && !readOnly"
          size="mini"
          type="danger"
          icon="el-icon-delete"
          @click="remove"
        ></el-button>
      </div>
      <div class="meta">
        <span v-if="status.lastError" class="error">{{ $t('info.lastError') }}: {{ status.lastError }}</span>
        <span v-else>Client ID: {{ connection.clientId || 'auto' }}</span>
        <span v-if="readOnly"> · {{ $t('common.readonly') }}</span>
      </div>
    </div>

    <div class="stats-bar">
      <span class="stat">{{ $t('message.received') }}: <b>{{ counters.received }}</b></span>
      <span class="stat">{{ $t('message.bytes') }}: <b>{{ formatBytes(counters.bytesIn) }}</b></span>
      <span class="stat">{{ $t('message.dropped') }}: <b>{{ counters.dropped }}</b></span>
      <template v-if="storage">
        <span class="stat">{{ $t('message.storage') }}: <b>{{ storage.files }}</b> {{ $t('message.files') }} / <b>{{ formatBytes(storage.bytes) }}</b></span>
        <span class="stat">{{ $t('message.rows') }}: <b>{{ storage.rows }}</b> ({{ $t('message.memRows') }} {{ storage.memRows }})</span>
        <span class="stat">{{ $t('message.maxSeq') }}: <b>{{ storage.maxSeq }}</b></span>
        <span v-if="storage.degraded" class="stat degraded">{{ $t('message.degraded') }}: {{ storage.lastError }}</span>
      </template>
    </div>

    <div class="detail-body">
      <el-tabs v-model="tab">
        <el-tab-pane :label="$t('message.title')" name="messages">
          <div class="panel">
            <div class="toolbar-row">
              <el-button size="mini" @click="togglePause">{{ paused ? $t('message.resume') : $t('message.pause') }}</el-button>
              <el-select v-model="sample" size="mini" class="tool" style="width: 110px" @change="changeSample">
                <el-option :value="1" :label="$t('message.sample') + ' 1'" />
                <el-option :value="10" :label="$t('message.sample') + ' 1/10'" />
                <el-option :value="100" :label="$t('message.sample') + ' 1/100'" />
                <el-option :value="1000" :label="$t('message.sample') + ' 1/1000'" />
              </el-select>
              <el-input
                v-model="topicFilter"
                size="mini"
                class="tool"
                style="width: 190px"
                :placeholder="$t('message.filterTopic')"
                clearable
                @change="changeTopicFilter"
              />
              <el-input
                v-model="searchText"
                size="mini"
                class="tool"
                style="width: 220px"
                :placeholder="$t('message.searchPlaceholder')"
                clearable
                @keyup.enter.native="doSearch"
              />
              <el-button size="mini" class="tool" icon="el-icon-search" @click="doSearch">{{ $t('common.search') }}</el-button>
              <el-button v-if="searchMode" size="mini" class="tool" @click="exitSearch">{{ $t('message.exitSearch') }}</el-button>
              <span class="grow"></span>
              <el-button size="mini" class="tool" icon="el-icon-delete" @click="clearMessages">{{ $t('message.clear') }}</el-button>
              <el-button size="mini" class="tool" icon="el-icon-download" @click="exportMessages">{{ $t('message.export') }}</el-button>
            </div>
            <div v-if="searchMode" class="toolbar-row">
              <el-tag size="mini" type="warning">{{ $t('message.searchResult') }}: {{ items.length }}</el-tag>
            </div>
            <message-list
              ref="list"
              :items="items"
              :version="version"
              :loading="loading"
              @load-more="loadMore"
              @select="openDetail"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane :label="$t('publish.title')" name="publish">
          <div class="panel">
            <publish-panel
              :client="client"
              :disabled="state !== 'connected' || readOnly"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane :label="$t('subscription.title')" name="subscriptions">
          <div class="panel">
            <subscriptions-panel
              :subscriptions="subscriptions"
              :disabled="readOnly || state !== 'connected'"
              @add="addSubscription"
              @remove="removeSubscription"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane :label="$t('info.title')" name="info">
          <div class="panel">
            <info-panel
              :connection="connection"
              :status="status"
              :storage="storage"
              :certs="certs"
              @certs-changed="$emit('refresh')"
            />
          </div>
        </el-tab-pane>
      </el-tabs>
    </div>

    <el-drawer :visible.sync="detailVisible" :title="$t('message.detail')" size="46%">
      <div v-if="detail" class="message-detail">
        <div class="row"><span class="label">{{ $t('message.seq') }}</span><span class="value">{{ detail.seq }}</span></div>
        <div class="row"><span class="label">{{ $t('message.time') }}</span><span class="value">{{ formatTime(detail.ts) }}</span></div>
        <div class="row"><span class="label">{{ $t('message.topic') }}</span><span class="value">{{ detail.topic }}</span></div>
        <div class="row"><span class="label">{{ $t('message.qos') }}</span><span class="value">{{ detail.qos }}</span></div>
        <div class="row"><span class="label">{{ $t('message.retain') }}</span><span class="value">{{ detail.retain ? $t('common.yes') : $t('common.no') }}</span></div>
        <div class="row"><span class="label">{{ $t('message.payload') }}</span><span class="value"></span></div>
        <pre class="payload-box">{{ detailText }}</pre>
        <div class="row"><span class="label">Base64</span><span class="value"></span></div>
        <pre class="payload-box">{{ detail.payload }}</pre>
        <div class="row"><span class="label">Hex</span><span class="value"></span></div>
        <pre class="payload-box">{{ detailHex }}</pre>
      </div>
    </el-drawer>
  </div>
</template>

<script>
import * as api from '../mqtt/api';
import RemoteMqttClient from '../mqtt/remoteClient';
import * as pool from '../mqtt/messages';
import { payloadText, hexDump, formatTime, formatBytes } from '../mqtt/format';
import MessageList from './MessageList.vue';
import PublishPanel from './PublishPanel.vue';
import SubscriptionsPanel from './SubscriptionsPanel.vue';
import InfoPanel from './InfoPanel.vue';

export default {
  name: 'ConnectionDetail',
  components: { MessageList, PublishPanel, SubscriptionsPanel, InfoPanel },
  props: {
    connection: { type: Object, required: true },
    certs: { type: Array, default: () => [] },
    readOnly: { type: Boolean, default: false },
  },
  data() {
    return {
      client: null,
      status: {},
      storage: null,
      counters: { received: 0, bytesIn: 0, dropped: 0 },
      tab: 'messages',
      version: 0,
      busy: false,
      loading: false,
      paused: false,
      sample: 1,
      topicFilter: '',
      searchMode: false,
      searchText: '',
      detail: null,
      detailVisible: false,
      noMore: false,
      pending: [],
      rafScheduled: false,
    };
  },
  computed: {
    state() {
      return this.status.state || this.connection.state || 'idle';
    },
    stateText() {
      const map = {
        idle: 'common.idle',
        connecting: 'common.connecting',
        connected: 'common.connected',
        reconnecting: 'common.reconnecting',
        disconnected: 'common.disconnected',
        error: 'common.error',
      };
      return this.$t(map[this.state] || 'common.idle');
    },
    stateTagType() {
      return { connected: 'success', connecting: 'warning', reconnecting: 'warning', error: 'danger' }[this.state] || 'info';
    },
    subscriptions() {
      return this.status.subscriptions || [];
    },
    items() {
      // Touching `version` makes this computed re-run when the pool changes; the
      // slice gives RecycleScroller a new array reference. The pool itself stays
      // outside Vue's reactivity (see mqtt/messages.js).
      this.version;
      if (this.searchMode) {
        return this.searchResults || [];
      }
      return pool.rows(this.connection.id).slice();
    },
    detailText() {
      return this.detail ? payloadText(this.detail) : '';
    },
    detailHex() {
      return this.detail ? hexDump(this.detail, 512) : '';
    },
  },
  created() {
    this.searchResults = [];
    this.client = new RemoteMqttClient(this.connection.id);
    this.client.on('status', (st) => this.applyStatus(st));
    this.client.on('stats', (frame) => this.applyStats(frame));
    this.client.on('message', (msg) => this.onMessage(msg));
    this.client.on('error', (err) => {
      if (err && err.message) {
        this.$message.error(err.message);
      }
    });
    this.client
      .refreshStatus()
      .then(() => {
        this.loadHistory();
        if (this.state === 'connected') {
          this.client.openStream();
        }
      })
      .catch(() => this.loadHistory());
  },
  beforeDestroy() {
    if (this.client) {
      this.client.destroy();
    }
  },
  methods: {
    formatTime,
    formatBytes,
    applyStatus(st) {
      if (!st) {
        return;
      }
      this.status = st;
      this.counters.received = st.received || 0;
      this.counters.bytesIn = st.bytesIn || 0;
      this.counters.dropped = st.dropped || 0;
      if (st.storage) {
        this.storage = st.storage;
      }
    },
    applyStats(frame) {
      this.counters.received = frame.received || 0;
      this.counters.bytesIn = frame.bytesIn || 0;
      this.counters.dropped = frame.dropped || 0;
      if (frame.storage) {
        this.storage = frame.storage;
      }
    },
    async connect() {
      this.busy = true;
      try {
        const res = await this.client.connect();
        if (res && res.status) {
          this.applyStatus(res.status);
        }
        if (res && res.ok === false) {
          this.$message.error(res.error || this.$t('connection.connectFailed'));
        }
        await this.loadHistory();
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.busy = false;
      }
    },
    async disconnect() {
      this.busy = true;
      try {
        await api.disconnect(this.connection.id);
        this.client.closeStream();
        this.status = Object.assign({}, this.status, { state: 'disconnected' });
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.busy = false;
      }
    },
    async remove() {
      try {
        await this.$confirm(this.$t('connection.deleteConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      try {
        await api.deleteConnection(this.connection.id);
        this.$emit('deleted');
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    async loadHistory() {
      this.loading = true;
      this.searchMode = false;
      this.noMore = false;
      try {
        const rows = await api.messages(this.connection.id, { limit: 200 });
        pool.setRows(this.connection.id, rows);
        this.version++;
        this.$nextTick(() => {
          if (this.$refs.list) {
            this.$refs.list.scrollToBottom();
          }
        });
      } catch (err) {
        // A connection without a data directory still works: the ring lives in
        // the server process and /messages returns what it has.
        pool.resetPool(this.connection.id);
        this.version++;
      } finally {
        this.loading = false;
      }
    },
    onMessage(msg) {
      // Batch appends into one render per frame: a burst of a few hundred
      // messages must not trigger a few hundred re-renders (MQTTX's O(n) clone
      // per message is exactly what this avoids).
      this.pending.push(msg);
      if (this.rafScheduled) {
        return;
      }
      this.rafScheduled = true;
      const flush = () => {
        this.rafScheduled = false;
        const batch = this.pending;
        this.pending = [];
        if (!batch.length || this.searchMode) {
          return;
        }
        pool.appendRows(this.connection.id, batch);
        this.version++;
      };
      if (typeof window.requestAnimationFrame === 'function') {
        window.requestAnimationFrame(flush);
      } else {
        window.setTimeout(flush, 16);
      }
    },
    async loadMore() {
      if (this.searchMode || this.loading || this.noMore) {
        return;
      }
      const first = pool.firstSeq(this.connection.id);
      if (!first) {
        return;
      }
      this.loading = true;
      try {
        const rows = await api.messages(this.connection.id, { before: first, limit: 200 });
        if (!rows.length) {
          this.noMore = true;
        } else {
          pool.prependRows(this.connection.id, rows);
          this.version++;
        }
      } catch (err) {
        this.noMore = true;
      } finally {
        this.loading = false;
      }
    },
    togglePause() {
      this.paused = !this.paused;
      if (this.paused) {
        this.client.pause();
      } else {
        this.client.resume();
        // Fill the gap that accumulated while paused.
        const last = pool.lastSeq(this.connection.id);
        api
          .messages(this.connection.id, { after: last, limit: 500 })
          .then((rows) => {
            if (rows.length) {
              pool.appendRows(this.connection.id, rows);
              this.version++;
            }
          })
          .catch(() => {});
      }
    },
    changeSample(value) {
      this.client.setSample(value);
    },
    changeTopicFilter(value) {
      this.client.setTopicFilter(value);
    },
    async doSearch() {
      const text = (this.searchText || '').trim();
      if (!text) {
        this.exitSearch();
        return;
      }
      this.loading = true;
      try {
        const rows = await api.searchMessages(this.connection.id, { topic: text, limit: 200 });
        this.searchResults = rows.map((r) => Object.freeze(r));
        this.searchMode = true;
        this.version++;
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.loading = false;
      }
    },
    exitSearch() {
      this.searchText = '';
      this.loadHistory();
    },
    async clearMessages() {
      try {
        await this.$confirm(this.$t('message.clearConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      try {
        await api.clearMessages(this.connection.id);
        pool.resetPool(this.connection.id);
        this.searchMode = false;
        this.searchResults = [];
        this.version++;
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    async exportMessages() {
      const url = api.exportUrl(this.connection.id, {});
      try {
        const res = await api.http.get(url.replace(api.apiBase(), ''), { responseType: 'blob' });
        const blob = res.data;
        if (window.navigator && window.navigator.msSaveBlob) {
          window.navigator.msSaveBlob(blob, 'messages.ndjson');
          return;
        }
        const link = document.createElement('a');
        link.href = window.URL.createObjectURL(blob);
        link.download = 'messages.ndjson';
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        window.setTimeout(() => window.URL.revokeObjectURL(link.href), 1000);
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    openDetail(row) {
      this.detail = row;
      this.detailVisible = true;
    },
    async addSubscription(item) {
      try {
        await api.subscribe(this.connection.id, [{ topic: item.topic, qos: item.qos }]);
        this.$message.success(this.$t('subscription.added'));
        await this.refreshStatus();
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    async removeSubscription(topic) {
      try {
        await api.unsubscribe(this.connection.id, [topic]);
        this.$message.success(this.$t('subscription.removed'));
        await this.refreshStatus();
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    async refreshStatus() {
      try {
        const st = await api.status(this.connection.id);
        this.applyStatus(st);
      } catch (err) {
        // ignore
      }
    },
  },
};
</script>
