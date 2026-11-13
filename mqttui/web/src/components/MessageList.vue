<template>
  <div class="message-list">
    <RecycleScroller
      v-if="messages.length"
      ref="scroller"
      :items="messages"
      :item-size="28"
      key-field="seq"
      class="scroller"
      @scroll="onScroll"
    >
      <template #default="{ item }">
        <div
          class="row"
          :class="{ out: item.out }"
          @click="$emit('select', item)"
          @contextmenu.prevent="$emit('contextmenu', item, $event)"
        >
          <span class="col-dir">
            <i :class="item.out ? 'el-icon-top-right' : 'el-icon-bottom-left'"></i>
          </span>
          <span class="col-time">{{ formatTime(item.ts) }}</span>
          <span class="col-topic" :title="item.topic">{{ item.topic }}</span>
          <span class="col-qos">Q{{ item.qos }}</span>
          <span v-if="item.retain" class="col-retain">R</span>
          <span class="col-payload" :title="preview(item)">{{ preview(item) }}</span>
        </div>
      </template>
    </RecycleScroller>
    <div v-else class="empty">{{ $t('message.empty') }}</div>

    <button v-if="newCount > 0" class="new-messages" @click="jumpToBottom">
      {{ $t('message.newMessages', { n: newCount }) }}
    </button>
  </div>
</template>

<script>
// Fixed-height rows keep RecycleScroller on its fastest path (no measurement).
// vue-virtual-scroller@1.1.2 is the version redisui already ships and verifies
// on IE11 (with the intersection-observer polyfill).
import { RecycleScroller } from 'vue-virtual-scroller';
import 'vue-virtual-scroller/dist/vue-virtual-scroller.css';
import { formatTime, payloadText, hexDump, truncate } from '../mqtt/format';

export default {
  name: 'MessageList',
  components: { RecycleScroller },
  props: {
    messages: { type: Array, default: () => [] },
    payloadType: { type: String, default: 'Plaintext' },
    autoScroll: { type: Boolean, default: true },
    autoScrollInterval: { type: Number, default: 200 },
  },
  data() {
    return { atBottom: true, newCount: 0, scrollTimer: null };
  },
  watch: {
    'messages.length'(next, prev) {
      const delta = Math.max(0, next - prev);
      if (!delta) {
        return;
      }
      if (this.atBottom && this.autoScroll) {
        this.scheduleScroll();
      } else {
        this.newCount += delta;
      }
    },
  },
  beforeDestroy() {
    if (this.scrollTimer) {
      window.clearTimeout(this.scrollTimer);
    }
  },
  methods: {
    formatTime,
    preview(item) {
      const type = this.payloadType;
      if (type === 'Base64') {
        return truncate(item.payload || '', 220);
      }
      if (type === 'Hex') {
        return truncate(hexDump(item, 32), 220).replace(/\n/g, ' ');
      }
      const text = payloadText(item).replace(/\s+/g, ' ');
      return truncate(text, 220);
    },
    scheduleScroll() {
      if (this.scrollTimer) {
        window.clearTimeout(this.scrollTimer);
      }
      this.scrollTimer = window.setTimeout(() => {
        this.scrollToBottom();
      }, Math.max(0, this.autoScrollInterval || 0));
    },
    onScroll(event) {
      const el = (event && event.target) || (this.$refs.scroller && this.$refs.scroller.$el);
      if (!el) {
        return;
      }
      this.atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 8;
      if (this.atBottom) {
        this.newCount = 0;
      }
      if (el.scrollTop < 60) {
        this.$emit('load-more');
      }
    },
    scrollToBottom() {
      const el = this.$refs.scroller && this.$refs.scroller.$el;
      if (!el) {
        return;
      }
      el.scrollTop = el.scrollHeight;
      this.atBottom = true;
      this.newCount = 0;
    },
    jumpToBottom() {
      this.scrollToBottom();
      this.$emit('load-more');
    },
  },
};
</script>
