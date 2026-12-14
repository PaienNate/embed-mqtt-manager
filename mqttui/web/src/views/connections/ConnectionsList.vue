<template>
  <div class="connections-list">
    <div v-if="!data.length" class="no-data">{{ $t('common.noData') }}</div>
    <div
      v-for="item in data"
      :key="item.id"
      class="connection-item"
      :class="{ active: item.id === connectionId }"
      draggable="true"
      @click="$emit('select', item.id)"
      @contextmenu.prevent="openMenu(item, $event)"
      @dragstart="dragStart(item)"
      @dragover.prevent
      @drop="drop(item)"
    >
      <span class="color-line" :style="{ background: colors[item.id] || '#34c388' }"></span>
      <div class="client-info">
        <el-tooltip :content="item.name + ' · ' + item.broker" placement="top" :open-delay="500">
          <div class="client-name" :class="{ online: item.state === 'connected' }">
            {{ item.name || displayBroker(item.broker) }}
          </div>
        </el-tooltip>
        <div class="client-broker">{{ item.broker }}</div>
      </div>
      <el-tag v-if="item.tls" size="mini" type="info">TLS</el-tag>
      <span class="dot" :class="item.state"></span>
      <span v-if="unread[item.id]" class="new-msg-count">{{ unread[item.id] > 99 ? '99+' : unread[item.id] }}</span>
    </div>

    <Contextmenu :visible.sync="menuVisible" :x="menuX" :y="menuY">
      <a class="context-menu__item" @click="copy('host')">{{ $t('connection.copyHost') }}</a>
      <a class="context-menu__item" @click="copy('broker')">{{ $t('connection.copyBroker') }}</a>
      <a
        v-if="menuItem && menuItem.source === 'store' && !readOnly"
        class="context-menu__item danger"
        @click="remove"
      >{{ $t('common.delete') }}</a>
    </Contextmenu>
  </div>
</template>

<script>
import Contextmenu from '../../components/Contextmenu.vue';

export default {
  name: 'ConnectionsList',
  components: { Contextmenu },
  props: {
    data: { type: Array, default: () => [] },
    connectionId: { type: String, default: '' },
    colors: { type: Object, default: () => ({}) },
    unread: { type: Object, default: () => ({}) },
    readOnly: { type: Boolean, default: false },
  },
  data() {
    return {
      menuVisible: false,
      menuX: 0,
      menuY: 0,
      menuItem: null,
      dragId: '',
    };
  },
  methods: {
    displayBroker(broker) {
      return String(broker || '').replace(/^[a-z]+:\/\//i, '');
    },
    openMenu(item, event) {
      this.menuItem = item;
      this.menuX = event.clientX;
      this.menuY = event.clientY;
      this.menuVisible = true;
    },
    copy(target) {
      if (!this.menuItem) {
        return;
      }
      const broker = this.menuItem.broker || '';
      const host = String(broker).replace(/^[a-z]+:\/\//i, '').split('/')[0];
      this.writeClipboard(target === 'host' ? host : broker);
      this.menuVisible = false;
    },
    writeClipboard(text) {
      const done = () => this.$message.success(this.$t('common.copySuccess'));
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done).catch(() => this.fallbackCopy(text, done));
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
    remove() {
      const item = this.menuItem;
      this.menuVisible = false;
      if (item) {
        this.$emit('delete', item);
      }
    },
    dragStart(item) {
      this.dragId = item.id;
    },
    drop(target) {
      if (!this.dragId || this.dragId === target.id) {
        return;
      }
      const ids = this.data.map((c) => c.id);
      const from = ids.indexOf(this.dragId);
      const to = ids.indexOf(target.id);
      if (from < 0 || to < 0) {
        return;
      }
      ids.splice(from, 1);
      ids.splice(to, 0, this.dragId);
      this.dragId = '';
      this.$emit('reorder', ids);
    },
  },
};
</script>
