<template>
  <div class="connections-detail">
    <div class="connections-topbar">
      <div class="connection-head">
        <span class="color-dot" :style="{ background: color }"></span>
        <h2 class="title-name" :class="{ offline: state !== 'connected' }">{{ record.name }}</h2>
        <el-tag size="mini" :type="stateTagType">{{ stateText }}</el-tag>
        <span class="broker">{{ record.broker }}</span>
        <div class="head-actions">
          <el-button
            v-if="state !== 'connected'"
            type="primary"
            size="mini"
            :loading="busy"
            :disabled="readOnly"
            @click="openInfo"
          >{{ $t('common.connect') }}</el-button>
          <el-button v-else size="mini" :loading="busy" :disabled="readOnly" @click="disconnect">{{ $t('common.disconnect') }}</el-button>
          <el-button v-if="record.source === 'store' && !readOnly" size="mini" icon="el-icon-edit" @click="edit"></el-button>
          <el-tooltip :content="$t('subscription.title')" placement="bottom" :open-delay="400">
            <el-button size="mini" icon="el-icon-tickets" @click="subsVisible = !subsVisible"></el-button>
          </el-tooltip>
          <el-dropdown trigger="click" @command="onCommand">
            <el-button size="mini" icon="el-icon-more"></el-button>
            <el-dropdown-menu slot="dropdown">
              <el-dropdown-item command="search">{{ $t('connection.searchByTopic') }}</el-dropdown-item>
              <el-dropdown-item command="disconnect" :disabled="state !== 'connected'">
                {{ $t('common.disconnect') }}
              </el-dropdown-item>
              <el-dropdown-item command="delete" divided :disabled="record.source !== 'store' || readOnly">
                {{ $t('connection.deleteConnect') }}
              </el-dropdown-item>
            </el-dropdown-menu>
          </el-dropdown>
        </div>
      </div>
      <div class="connection-meta">
        <span v-if="status.lastError" class="error">{{ status.lastError }}</span>
        <span v-else>Client ID: {{ record.clientId || 'auto' }}</span>
        <span class="stats">
          <span>{{ $t('message.received') }}: {{ counters.received }}</span>
          <span>{{ $t('message.bytes') }}: {{ formatBytes(counters.bytesIn) }}</span>
          <span>{{ $t('message.dropped') }}: {{ counters.dropped }}</span>
          <span v-if="storage">{{ $t('message.rows') }}: {{ storage.rows }} · {{ storage.files }} {{ $t('message.files') }}</span>
          <span v-if="storage && storage.degraded" class="degraded">{{ $t('message.degraded') }}</span>
        </span>
      </div>
    </div>

    <div class="connections-body">
      <subscriptions-list
        v-show="subsVisible"
        :subs="subs"
        :active-topic="activeTopic"
        :disabled="readOnly"
        @add="addSub"
        @edit="editSub"
        @delete="deleteSub"
        @toggle="toggleSub"
        @select="selectTopic"
      />

      <div class="messages-area">
        <div class="filter-bar">
          <el-select v-model="payloadType" size="mini" class="payload-type">
            <el-option value="Plaintext" :label="$t('message.plaintext')" />
            <el-option value="JSON" label="JSON" />
            <el-option value="Base64" label="Base64" />
            <el-option value="Hex" label="Hex" />
          </el-select>

          <span v-if="activeTopic" class="topic-filter-chip">
            <span class="chip-dot" :style="{ background: activeTopicColor }"></span>
            <span class="chip-value" :title="activeTopic">{{ activeTopic }}</span>
            <button type="button" class="chip-clear" @click="clearTopic"><i class="el-icon-close"></i></button>
          </span>

          <msg-type-tabs v-model="msgType" />

          <span class="grow"></span>
          <el-button v-if="searchMode" size="mini" @click="exitSearch">{{ $t('message.exitSearch') }}</el-button>
          <el-button size="mini" icon="el-icon-search" @click="toggleSearch">{{ $t('common.search') }}</el-button>
          <el-button size="mini" icon="el-icon-download" @click="exportMessages">{{ $t('message.export') }}</el-button>
          <el-button size="mini" icon="el-icon-delete" :disabled="readOnly" @click="clearHistory">{{ $t('message.clear') }}</el-button>
        </div>

        <div v-if="searchVisible" class="search-bar">
          <el-input
            v-model="searchText"
            size="mini"
            clearable
            :placeholder="$t('message.searchPlaceholder')"
            @keyup.enter.native="doSearch"
          />
          <el-button size="mini" type="primary" @click="doSearch">{{ $t('common.search') }}</el-button>
        </div>

        <message-list
          ref="messages"
          :messages="visibleMessages"
          :payload-type="payloadType"
          :auto-scroll="settings.autoScroll"
          :auto-scroll-interval="settings.autoScrollInterval"
          :subscriptions="subs"
          @select="openDetail"
          @contextmenu="openMessageMenu"
        />
      </div>
    </div>

    <div class="connections-footer">
      <div class="publish-toggle" @click="publishCollapsed = !publishCollapsed">
        <i :class="publishCollapsed ? 'el-icon-arrow-up' : 'el-icon-arrow-down'"></i>
        {{ $t('publish.title') }}
      </div>
      <msg-publish
        v-show="!publishCollapsed"
        :client="client"
        :disabled="state !== 'connected' || readOnly"
        :multi-topics="settings.multiTopics"
        @published="onPublished"
      />
    </div>

    <connection-info
      :visible.sync="infoVisible"
      :record="record"
      :state="state"
      :loading="busy"
      @connect="onInfoConnect"
      @disconnect="disconnect"
    />

    <contextmenu :visible.sync="messageMenuVisible" :x="menuX" :y="menuY">
      <a class="context-menu__item" @click="copyPayload">{{ $t('message.copyPayload') }}</a>
      <a class="context-menu__item" @click="copyTopic">{{ $t('message.copyTopic') }}</a>
      <a class="context-menu__item" @click="showDetail">{{ $t('message.view') }}</a>
      <a class="context-menu__item danger" @click="deleteMessage">{{ $t('message.deleteOne') }}</a>
    </contextmenu>

    <el-dialog :visible.sync="detailVisible" :title="$t('message.detail')" width="760px">
      <div v-if="detailMessage" class="message-detail">
        <div class="row"><span class="label">{{ $t('message.seq') }}</span><span class="value">{{ detailMessage.seq }}</span></div>
        <div class="row"><span class="label">{{ $t('message.time') }}</span><span class="value">{{ formatTime(detailMessage.ts) }}</span></div>
        <div class="row"><span class="label">{{ $t('message.topic') }}</span><span class="value">{{ detailMessage.topic }}</span></div>
        <div class="row"><span class="label">{{ $t('message.qos') }}</span><span class="value">{{ detailMessage.qos }}</span></div>
        <div class="row"><span class="label">{{ $t('message.retain') }}</span><span class="value">{{ detailMessage.retain ? $t('common.yes') : $t('common.no') }}</span></div>
        <div class="section">{{ $t('message.plaintext') }}</div>
        <pre v-if="detailHighlighted" class="payload-box hljs"><code v-html="detailHighlighted"></code></pre>
        <pre v-else class="payload-box">{{ detailText }}</pre>
        <div class="section">Base64</div>
        <pre class="payload-box">{{ detailMessage.payload }}</pre>
        <div class="section">Hex</div>
        <pre class="payload-box">{{ detailHex }}</pre>
      </div>
    </el-dialog>
  </div>
</template>

<script>
import * as api from '../../mqtt/api';
import RemoteMqttClient from '../../mqtt/remoteClient';
import * as pool from '../../mqtt/messages';
import { state as store, colorOf, markSeen, refreshConnections } from '../../mqtt/store';
import { loadSubs, saveSubs, mergeServerSubs, nextColor } from '../../mqtt/subs';
import { matchTopic } from '../../mqtt/topic';
import { base64Encode, payloadText, hexDump, formatTime, formatBytes } from '../../mqtt/format';
import { highlightJSON, looksLikeJSON } from '../../mqtt/highlight';
import MessageList from '../../components/MessageList.vue';
import MsgTypeTabs from '../../components/MsgTypeTabs.vue';
import MsgPublish from '../../components/MsgPublish.vue';
import SubscriptionsList from '../../components/SubscriptionsList.vue';
import ConnectionInfo from './ConnectionInfo.vue';
import Contextmenu from '../../components/Contextmenu.vue';

export default {
  name: 'ConnectionsDetail',
  components: { MessageList, MsgTypeTabs, MsgPublish, SubscriptionsList, ConnectionInfo, Contextmenu },
  props: {
    record: { type: Object, required: true },
    certs: { type: Array, default: () => [] },
    connectOnOpen: { type: Boolean, default: false },
  },
  data() {
    return {
      client: null,
      status: {},
      storage: null,
      counters: { received: 0, bytesIn: 0, dropped: 0 },
      busy: false,
      infoVisible: false,
      subsVisible: true,
      subs: [],
      activeTopic: '',
      msgType: 'all',
      payloadType: 'Plaintext',
      searchVisible: false,
      searchText: '',
      searchMode: false,
      searchResults: [],
      version: 0,
      pending: [],
      rafScheduled: false,
      publishCollapsed: false,
      localSeq: 0,
      messageMenuVisible: false,
      menuX: 0,
      menuY: 0,
      menuMessage: null,
      detailVisible: false,
      detailMessage: null,
      loadSeq: 0,
    };
  },
  computed: {
    state() {
      return this.status.state || this.record.state || 'idle';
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
      return (
        { connected: 'success', connecting: 'warning', reconnecting: 'warning', error: 'danger' }[this.state] || 'info'
      );
    },
    color() {
      return colorOf(this.record.id);
    },
    settings() {
      return store.settings;
    },
    readOnly() {
      return api.isReadOnly();
    },
    activeTopicColor() {
      const sub = this.subs.find((s) => s.topic === this.activeTopic);
      return (sub && sub.color) || '#34c388';
    },
    visibleMessages() {
      this.version;
      let list = this.searchMode ? this.searchResults : pool.rows(this.record.id);
      if (this.msgType === 'received') {
        list = list.filter((m) => !m.out);
      } else if (this.msgType === 'published') {
        list = list.filter((m) => m.out);
      }
      if (this.activeTopic) {
        list = list.filter((m) => matchTopic(this.activeTopic, m.topic));
      }
      return list.slice();
    },
    detailText() {
      return this.detailMessage ? payloadText(this.detailMessage) : '';
    },
    detailHex() {
      return this.detailMessage ? hexDump(this.detailMessage, 1024) : '';
    },
    detailHighlighted() {
      if (!this.detailMessage) {
        return '';
      }
      const text = payloadText(this.detailMessage);
      return looksLikeJSON(text) ? highlightJSON(text) : '';
    },
  },
  created() {
    this.subs = loadSubs(this.record.id);
    this.client = new RemoteMqttClient(this.record.id);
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
      .then((st) => {
        this.applyStatus(st);
        this.loadHistory();
        if (st && st.state === 'connected') {
          this.client.openStream();
          this.applySubscriptions();
        }
      })
      .catch(() => this.loadHistory());
    if (this.connectOnOpen) {
      this.infoVisible = true;
    }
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
      if (st.subscriptions) {
        const merged = mergeServerSubs(this.subs, st.subscriptions, () => nextColor(this.subs));
        if (merged.length !== this.subs.length) {
          this.subs = merged;
          saveSubs(this.record.id, this.subs);
        }
      }
      markSeen(this.record.id);
    },
    applyStats(frame) {
      this.counters.received = frame.received || 0;
      this.counters.bytesIn = frame.bytesIn || 0;
      this.counters.dropped = frame.dropped || 0;
      if (frame.storage) {
        this.storage = frame.storage;
      }
    },
    openInfo() {
      this.infoVisible = true;
    },
    async onInfoConnect(overrides) {
      this.busy = true;
      try {
        const payload = Object.assign({}, overrides, {
          disableAutoResub: !this.settings.autoResub,
          maxReconnectAttempts: Number(this.settings.maxReconnectTimes) || 0,
        });
        const res = await this.client.connect(payload);
        if (res && res.status) {
          this.applyStatus(res.status);
        }
        if (res && res.ok === false) {
          this.$message.error(res.error || this.$t('connection.connectFailed'));
        } else {
          this.infoVisible = false;
          await this.applySubscriptions();
          await this.refreshStatus();
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.busy = false;
      }
    },
    async disconnect() {
      this.busy = true;
      try {
        await api.disconnect(this.record.id);
        this.client.closeStream();
        this.status = Object.assign({}, this.status, { state: 'disconnected' });
        this.infoVisible = false;
        await refreshConnections();
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.busy = false;
      }
    },
    edit() {
      this.$router.push('/recent_connections/' + encodeURIComponent(this.record.id) + '/edit').catch(() => {});
    },
    async remove() {
      try {
        await this.$confirm(this.$t('connection.deleteConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      try {
        await api.deleteConnection(this.record.id);
        this.$emit('deleted');
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    onCommand(command) {
      if (command === 'search') {
        this.searchVisible = true;
      } else if (command === 'disconnect') {
        this.disconnect();
      } else if (command === 'delete') {
        this.remove();
      }
    },
    async refreshStatus() {
      try {
        const st = await api.status(this.record.id);
        this.applyStatus(st);
        return st;
      } catch (err) {
        return null;
      }
    },
    async loadHistory() {
      try {
        const rows = await api.messages(this.record.id, { limit: 200 });
        pool.setRows(this.record.id, rows);
        this.version++;
        this.searchMode = false;
        this.$nextTick(() => {
          if (this.$refs.messages) {
            this.$refs.messages.scrollToBottom();
          }
        });
      } catch (err) {
        pool.resetPool(this.record.id);
        this.version++;
      }
    },
    onMessage(msg) {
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
        pool.appendRows(this.record.id, batch);
        this.version++;
        markSeen(this.record.id);
      };
      if (typeof window.requestAnimationFrame === 'function') {
        window.requestAnimationFrame(flush);
      } else {
        window.setTimeout(flush, 16);
      }
    },
    onPublished(data) {
      this.localSeq -= 1;
      const entry = {
        seq: this.localSeq,
        ts: Date.now() * 1e6,
        topic: data.topic,
        payload: data.encoding === 'base64' ? data.payload : base64Encode(data.text || ''),
        text: data.encoding === 'utf8' ? data.text : '',
        qos: data.qos || 0,
        retain: !!data.retain,
        out: true,
      };
      pool.appendRows(this.record.id, [entry]);
      this.version++;
    },
    async applySubscriptions() {
      const enabled = this.subs.filter((s) => !s.disabled);
      const disabled = this.subs.filter((s) => s.disabled);
      try {
        if (enabled.length) {
          await api.subscribe(
            this.record.id,
            enabled.map((s) => ({ topic: s.topic, qos: s.qos || 0 })),
          );
        }
        if (disabled.length) {
          await api.unsubscribe(this.record.id, disabled.map((s) => s.topic));
        }
      } catch (err) {
        // A rejected filter (ACL) should not break the page.
      }
    },
    async addSub(sub) {
      if (!sub || !sub.topic) {
        return;
      }
      if (this.subs.some((s) => s.topic === sub.topic)) {
        this.$message.warning(this.$t('subscription.exists'));
        return;
      }
      this.subs = this.subs.concat([sub]);
      saveSubs(this.record.id, this.subs);
      if (this.state === 'connected') {
        if (sub.disabled) {
          return;
        }
        try {
          await api.subscribe(this.record.id, [{ topic: sub.topic, qos: sub.qos || 0 }]);
          this.$message.success(this.$t('subscription.added'));
        } catch (err) {
          this.$message.error(api.errorText(err));
        }
      }
    },
    async editSub(oldTopic, sub) {
      this.subs = this.subs.map((s) => (s.topic === oldTopic ? sub : s));
      saveSubs(this.record.id, this.subs);
      if (this.state !== 'connected') {
        return;
      }
      try {
        if (oldTopic !== sub.topic) {
          await api.unsubscribe(this.record.id, [oldTopic]).catch(() => {});
        }
        if (!sub.disabled) {
          await api.subscribe(this.record.id, [{ topic: sub.topic, qos: sub.qos || 0 }]);
        } else {
          await api.unsubscribe(this.record.id, [sub.topic]).catch(() => {});
        }
        if (this.activeTopic === oldTopic) {
          this.activeTopic = sub.topic;
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    async deleteSub(topic) {
      this.subs = this.subs.filter((s) => s.topic !== topic);
      saveSubs(this.record.id, this.subs);
      if (this.activeTopic === topic) {
        this.clearTopic();
      }
      if (this.state === 'connected') {
        try {
          await api.unsubscribe(this.record.id, [topic]);
        } catch (err) {
          this.$message.error(api.errorText(err));
        }
      }
    },
    async toggleSub(sub) {
      const next = Object.assign({}, sub, { disabled: !sub.disabled });
      this.subs = this.subs.map((s) => (s.topic === sub.topic ? next : s));
      saveSubs(this.record.id, this.subs);
      if (this.state !== 'connected') {
        return;
      }
      try {
        if (next.disabled) {
          await api.unsubscribe(this.record.id, [next.topic]);
        } else {
          await api.subscribe(this.record.id, [{ topic: next.topic, qos: next.qos || 0 }]);
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    selectTopic(topic) {
      if (!topic) {
        return;
      }
      if (this.activeTopic === topic) {
        this.clearTopic();
        return;
      }
      this.activeTopic = topic;
      this.searchMode = false;
      if (this.client) {
        this.client.setTopicFilter(topic);
      }
    },
    clearTopic() {
      this.activeTopic = '';
      if (this.client) {
        this.client.setTopicFilter('');
      }
    },
    toggleSearch() {
      this.searchVisible = !this.searchVisible;
      if (!this.searchVisible && this.searchMode) {
        this.exitSearch();
      }
    },
    async doSearch() {
      const text = (this.searchText || '').trim();
      if (!text) {
        this.exitSearch();
        return;
      }
      try {
        const rows = await api.searchMessages(this.record.id, { topic: text, limit: 200 });
        this.searchResults = rows.map((r) => Object.freeze(r));
        this.searchMode = true;
        this.version++;
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    exitSearch() {
      this.searchMode = false;
      this.searchResults = [];
      this.searchText = '';
      this.loadHistory();
    },
    async clearHistory() {
      try {
        await this.$confirm(this.$t('message.clearConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      try {
        await api.clearMessages(this.record.id);
        pool.clearPool(this.record.id);
        this.searchMode = false;
        this.searchResults = [];
        this.version++;
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    async exportMessages() {
      try {
        const path = '/mqtt/' + encodeURIComponent(this.record.id) + '/messages/export';
        const res = await api.http.get(path, { responseType: 'blob' });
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
    openMessageMenu(message, event) {
      this.menuMessage = message;
      this.menuX = event.clientX;
      this.menuY = event.clientY;
      this.messageMenuVisible = true;
    },
    copyPayload() {
      this.messageMenuVisible = false;
      if (this.menuMessage) {
        this.writeClipboard(payloadText(this.menuMessage));
      }
    },
    copyTopic() {
      this.messageMenuVisible = false;
      if (this.menuMessage) {
        this.writeClipboard(this.menuMessage.topic);
      }
    },
    writeClipboard(text) {
      const done = () => this.$message.success(this.$t('common.copySuccess'));
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done, () => this.fallbackCopy(text, done));
        return;
      }
      this.fallbackCopy(text, done);
    },
    fallbackCopy(text, done) {
      const area = document.createElement('textarea');
      area.value = text;
      area.style.position = 'fixed';
      area.style.opacity = '0';
      document.body.appendChild(area);
      area.select();
      try {
        document.execCommand('copy');
        done();
      } catch (err) {
        this.$message.error(this.$t('common.failed'));
      }
      document.body.removeChild(area);
    },
    showDetail() {
      this.messageMenuVisible = false;
      this.detailMessage = this.menuMessage;
      this.detailVisible = true;
    },
    async deleteMessage() {
      this.messageMenuVisible = false;
      const message = this.menuMessage;
      if (!message) {
        return;
      }
      try {
        await this.$confirm(this.$t('message.deleteOneConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      try {
        if (message.seq > 0) {
          await api.deleteMessage(this.record.id, message.seq);
        }
        pool.removeRow(this.record.id, message.seq);
        this.version++;
      } catch (err) {
        this.$message.error(api.errorText(err));
      }
    },
    openDetail(message) {
      this.detailMessage = message;
      this.detailVisible = true;
    },
    async loadMore() {
      if (this.searchMode) {
        return;
      }
      const first = pool.firstSeq(this.record.id);
      if (!first || first <= 0) {
        return;
      }
      const token = ++this.loadSeq;
      try {
        const rows = await api.messages(this.record.id, { before: first, limit: 200 });
        if (token !== this.loadSeq) {
          return;
        }
        if (rows.length) {
          pool.prependRows(this.record.id, rows);
          this.version++;
        }
      } catch (err) {
        // ignore paging failures; the next scroll retries
      }
    },
  },
};
</script>
