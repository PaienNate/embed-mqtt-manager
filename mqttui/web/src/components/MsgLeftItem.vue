<template>
  <div class="msg-left-item">
    <span class="topic-color" :style="{ background: color || '#34c388' }"></span>
    <div
      class="left-payload payload"
      @click="onClick"
      @contextmenu.prevent="$emit('contextmenu', $event)"
    >
      <p class="left-info">
        <span class="topic">Topic: {{ message.topic }}</span>
        <span class="qos">QoS: {{ message.qos }}</span>
        <span v-if="message.retain" class="retain">Retained</span>
        <span v-if="message.truncated" class="truncated">truncated</span>
      </p>
      <pre v-if="highlighted" class="hljs"><code v-html="highlighted"></code></pre>
      <pre v-else>{{ payload }}</pre>
    </div>
    <p class="left-time time">{{ time }}</p>
  </div>
</template>

<script>
import { displayPayload, formatTime } from '../mqtt/format';
import { highlightJSON } from '../mqtt/highlight';

export default {
  name: 'MsgLeftItem',
  props: {
    message: { type: Object, required: true },
    payloadType: { type: String, default: 'Plaintext' },
    maxPayload: { type: Number, default: 0 },
    color: { type: String, default: '#34c388' },
  },
  computed: {
    payload() {
      return displayPayload(this.message, this.payloadType, this.maxPayload);
    },
    time() {
      return formatTime(this.message.ts);
    },
    highlighted() {
      if (this.payloadType !== 'JSON') {
        return '';
      }
      return highlightJSON(this.payload);
    },
  },
  methods: {
    onClick() {
      const sel = window.getSelection && window.getSelection();
      if (sel && String(sel).length > 0) {
        return;
      }
      this.$emit('select');
    },
  },
};
</script>
