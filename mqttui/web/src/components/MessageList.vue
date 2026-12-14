<template>
  <div class="message-list" :class="isScrolling ? 'scrolling' : 'still'">
    <DynamicScroller
      v-if="messages.length"
      ref="scroller"
      :items="messages"
      :min-item-size="48"
      key-field="seq"
      class="scroller"
      @scroll.native="onScroll"
    >
      <template #default="{ item, active }">
        <DynamicScrollerItem
          :item="item"
          :active="active"
          :data-index="item.seq"
          :size-dependencies="[item.payload, item.topic, payloadType, maxPayload]"
        >
          <msg-right-item
            v-if="item.out"
            :message="item"
            :payload-type="payloadType"
            :max-payload="maxPayload"
            @select="$emit('select', item)"
            @contextmenu="(event) => $emit('contextmenu', item, event)"
          />
          <msg-left-item
            v-else
            :message="item"
            :payload-type="payloadType"
            :max-payload="maxPayload"
            :color="colorFor(item)"
            @select="$emit('select', item)"
            @contextmenu="(event) => $emit('contextmenu', item, event)"
          />
        </DynamicScrollerItem>
      </template>
    </DynamicScroller>
    <div v-else class="empty">{{ $t('message.empty') }}</div>

    <button v-if="newCount > 0" class="new-messages" @click="jumpToBottom">
      {{ $t('message.newMessages', { n: newCount }) }}
    </button>
  </div>
</template>

<script>
// Messages render as chat bubbles (received left, published right), the way
// MQTTX does it. Bubbles have variable height, so this uses DynamicScroller
// (measurement based) instead of the fixed-height RecycleScroller.
import { DynamicScroller, DynamicScrollerItem } from 'vue-virtual-scroller';
import 'vue-virtual-scroller/dist/vue-virtual-scroller.css';
import { matchTopic } from '../mqtt/topic';
import MsgLeftItem from './MsgLeftItem.vue';
import MsgRightItem from './MsgRightItem.vue';

export default {
  name: 'MessageList',
  components: { DynamicScroller, DynamicScrollerItem, MsgLeftItem, MsgRightItem },
  props: {
    messages: { type: Array, default: () => [] },
    payloadType: { type: String, default: 'Plaintext' },
    maxPayload: { type: Number, default: 0 },
    autoScroll: { type: Boolean, default: true },
    autoScrollInterval: { type: Number, default: 200 },
    subscriptions: { type: Array, default: () => [] },
  },
  data() {
    return {
      atBottom: true,
      newCount: 0,
      scrollTimer: null,
      scrollFollowTimer: null,
      isScrolling: false,
      scrollEndTimer: null,
    };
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
    if (this.scrollFollowTimer) {
      window.clearTimeout(this.scrollFollowTimer);
    }
    if (this.scrollEndTimer) {
      window.clearTimeout(this.scrollEndTimer);
    }
  },
  methods: {
    colorFor(item) {
      let color = '';
      for (let i = 0; i < this.subscriptions.length; i++) {
        const sub = this.subscriptions[i];
        if (sub && sub.color && matchTopic(sub.topic, item.topic)) {
          color = sub.color;
        }
      }
      return color || '#34c388';
    },
    scheduleScroll() {
      if (this.scrollTimer) {
        window.clearTimeout(this.scrollTimer);
      }
      this.scrollTimer = window.setTimeout(() => {
        this.scrollToBottom();
      }, Math.max(0, this.autoScrollInterval || 0));
    },
    scrollElement() {
      const scroller = this.$refs.scroller;
      return scroller ? scroller.$el : null;
    },
    onScroll(event) {
      const el = (event && event.target) || this.scrollElement();
      if (!el) {
        return;
      }
      this.atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 8;
      if (this.atBottom) {
        this.newCount = 0;
      }
      this.isScrolling = true;
      if (this.scrollEndTimer) {
        window.clearTimeout(this.scrollEndTimer);
      }
      this.scrollEndTimer = window.setTimeout(() => {
        this.isScrolling = false;
      }, 600);
      if (el.scrollTop < 60) {
        this.$emit('load-more');
      }
    },
    scrollToBottom() {
      const el = this.scrollElement();
      if (!el) {
        return;
      }
      // Bubbles are measured asynchronously; jump again after the measurement
      // pass so the newest message really ends up visible.
      el.scrollTop = el.scrollHeight;
      this.atBottom = true;
      this.newCount = 0;
      this.$nextTick(() => {
        const next = this.scrollElement();
        if (next) {
          next.scrollTop = next.scrollHeight;
        }
      });
      if (this.scrollFollowTimer) {
        window.clearTimeout(this.scrollFollowTimer);
      }
      this.scrollFollowTimer = window.setTimeout(() => {
        this.scrollFollowTimer = null;
        const again = this.scrollElement();
        if (again && this.atBottom) {
          again.scrollTop = again.scrollHeight;
        }
      }, 60);
    },
    jumpToBottom() {
      this.scrollToBottom();
    },
  },
};
</script>
