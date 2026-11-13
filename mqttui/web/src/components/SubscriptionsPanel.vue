<template>
  <div class="subscriptions-panel">
    <div class="add-row">
      <el-input v-model="topic" size="small" :placeholder="$t('subscription.topic')" @keyup.enter.native="add" />
      <el-select v-model="qos" size="small" style="width: 90px">
        <el-option :value="0" label="QoS 0" />
        <el-option :value="1" label="QoS 1" />
        <el-option :value="2" label="QoS 2" />
      </el-select>
      <el-button type="primary" size="small" :disabled="disabled || !topic" @click="add">
        {{ $t('subscription.add') }}
      </el-button>
    </div>

    <div v-if="!subscriptions.length" class="empty">{{ $t('subscription.empty') }}</div>
    <div v-for="sub in subscriptions" :key="sub.topic" class="sub-item">
      <span class="topic">{{ sub.topic }}</span>
      <el-tag size="mini" type="info">QoS {{ sub.qos }}</el-tag>
      <el-button
        type="text"
        size="mini"
        :disabled="disabled"
        icon="el-icon-delete"
        @click="$emit('remove', sub.topic)"
      >{{ $t('subscription.remove') }}</el-button>
    </div>
  </div>
</template>

<script>
export default {
  name: 'SubscriptionsPanel',
  props: {
    subscriptions: { type: Array, default: () => [] },
    disabled: { type: Boolean, default: false },
  },
  data() {
    return { topic: '', qos: 0 };
  },
  methods: {
    add() {
      const topic = (this.topic || '').trim();
      if (!topic) {
        return;
      }
      this.$emit('add', { topic: topic, qos: this.qos });
      this.topic = '';
    },
  },
};
</script>
