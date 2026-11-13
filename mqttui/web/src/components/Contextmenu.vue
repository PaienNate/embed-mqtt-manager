<template>
  <div v-show="visible" class="contextmenu" :style="{ left: x + 'px', top: y + 'px' }" @click.stop>
    <slot></slot>
  </div>
</template>

<script>
export default {
  name: 'Contextmenu',
  props: {
    visible: { type: Boolean, default: false },
    x: { type: Number, default: 0 },
    y: { type: Number, default: 0 },
  },
  mounted() {
    document.addEventListener('click', this.close);
    window.addEventListener('blur', this.close);
  },
  beforeDestroy() {
    document.removeEventListener('click', this.close);
    window.removeEventListener('blur', this.close);
  },
  methods: {
    close() {
      if (this.visible) {
        this.$emit('update:visible', false);
      }
    },
  },
};
</script>
