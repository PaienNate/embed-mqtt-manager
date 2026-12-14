<template>
  <div v-show="visible" class="contextmenu" :style="{ left: posX + 'px', top: posY + 'px' }" @click.stop>
    <slot></slot>
  </div>
</template>

<script>
const MARGIN = 8;

export default {
  name: 'Contextmenu',
  props: {
    visible: { type: Boolean, default: false },
    x: { type: Number, default: 0 },
    y: { type: Number, default: 0 },
  },
  data() {
    return { posX: 0, posY: 0 };
  },
  watch: {
    visible(next) {
      if (next) {
        this.clampPosition();
      }
    },
    x() {
      if (this.visible) {
        this.clampPosition();
      }
    },
    y() {
      if (this.visible) {
        this.clampPosition();
      }
    },
  },
  mounted() {
    document.addEventListener('click', this.close);
    window.addEventListener('blur', this.close);
    window.addEventListener('keydown', this.onKeydown);
    window.addEventListener('resize', this.close);
  },
  beforeDestroy() {
    document.removeEventListener('click', this.close);
    window.removeEventListener('blur', this.close);
    window.removeEventListener('keydown', this.onKeydown);
    window.removeEventListener('resize', this.close);
  },
  methods: {
    clampPosition() {
      this.posX = this.x;
      this.posY = this.y;
      this.$nextTick(() => {
        const el = this.$el;
        if (!el || !el.offsetWidth) {
          return;
        }
        const maxX = Math.max(MARGIN, window.innerWidth - el.offsetWidth - MARGIN);
        const maxY = Math.max(MARGIN, window.innerHeight - el.offsetHeight - MARGIN);
        this.posX = Math.min(Math.max(MARGIN, this.x), maxX);
        this.posY = Math.min(Math.max(MARGIN, this.y), maxY);
      });
    },
    onKeydown(event) {
      if (event && event.key === 'Escape') {
        this.close();
      }
    },
    close() {
      if (this.visible) {
        this.$emit('update:visible', false);
      }
    },
  },
};
</script>
