<template>
  <div class="msg-type-tabs">
    <a :class="['msg-type-item', { active: value === 'all' }]" href="javascript:;" @click="change('all')">
      {{ $t('message.all') }}
    </a>
    <a :class="['msg-type-item', { active: value === 'received' }]" href="javascript:;" @click="change('received')">
      {{ $t('message.received') }}
    </a>
    <a :class="['msg-type-item', { active: value === 'published' }]" href="javascript:;" @click="change('published')">
      {{ $t('message.published') }}
    </a>
  </div>
</template>

<script>
export default {
  name: 'MsgTypeTabs',
  props: {
    value: { type: String, default: 'all' },
  },
  methods: {
    change(value) {
      this.$emit('input', value);
      this.$emit('change', value);
    },
  },
};
</script>
