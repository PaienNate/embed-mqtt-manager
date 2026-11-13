<template>
  <div class="message-list">
    <RecycleScroller
      v-if="items.length"
      ref="scroller"
      :items="items"
      :item-size="28"
      key-field="seq"
      class="scroller"
      @scroll="onScroll"
    >
      <template #default="{ item }">
        <div class="row" @click="$emit('select', item)">
          <span class="col-time">{{ formatTime(item.ts) }}</span>
          <span class="col-topic" :title="item.topic">{{ item.topic }}</span>
          <span class="col-qos">Q{{ item.qos }}</span>
          <span class="col-payload" :title="preview(item)">{{ preview(item) }}</span>
        </div>
      </template>
    </RecycleScroller>
    <div v-else class="empty">{{ $t('message.empty') }}</div>
  </div>
</template>

<script>
// Fixed row height keeps RecycleScroller on its fastest path: it only needs
// arithmetic, no measurement pass. vue-virtual-scroller 1.1.2 is the version
// redisui already ships and verifies on IE11 (with intersection-observer).
import { RecycleScroller } from 'vue-virtual-scroller';
import 'vue-virtual-scroller/dist/vue-virtual-scroller.css';
import { formatTime, payloadText, truncate } from '../mqtt/format';

export default {
  name: 'MessageList',
  components: { RecycleScroller },
  props: {
    items: { type: Array, default: () => [] },
    version: { type: Number, default: 0 },
    loading: { type: Boolean, default: false },
  },
  data() {
    return { atBottom: true };
  },
  watch: {
    version() {
      if (this.atBottom) {
        this.$nextTick(() => this.scrollToBottom());
      }
    },
  },
  methods: {
    formatTime,
    preview(item) {
      return truncate(payloadText(item).replace(/\s+/g, ' '), 220);
    },
    onScroll(event) {
      const el = (event && event.target) || (this.$refs.scroller && this.$refs.scroller.$el);
      if (!el) {
        return;
      }
      const scrollTop = el.scrollTop;
      this.atBottom = scrollTop + el.clientHeight >= el.scrollHeight - 8;
      if (scrollTop < 60) {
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
    },
  },
};
</script>
