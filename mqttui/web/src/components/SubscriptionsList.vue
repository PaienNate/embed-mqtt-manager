<template>
  <div class="subscriptions-card">
    <div class="subs-header">
      <span>{{ $t('subscription.title') }}</span>
      <el-tooltip :content="$t('subscription.add')" placement="top" :open-delay="400">
        <button class="icon-btn" :disabled="disabled" @click="openDialog(null)">
          <i class="el-icon-plus"></i>
        </button>
      </el-tooltip>
    </div>

    <div class="subs-list">
      <div v-if="!subs.length" class="empty">{{ $t('subscription.empty') }}</div>
      <div
        v-for="sub in subs"
        :key="sub.topic"
        class="sub-item"
        :class="{ active: sub.topic === activeTopic, disabled: sub.disabled }"
        @click="$emit('select', sub.topic)"
        @contextmenu.prevent="openMenu(sub, $event)"
      >
        <span class="color-line" :style="{ background: sub.color || '#34c388' }"></span>
        <div class="sub-main">
          <div class="sub-topic" :title="sub.topic">{{ sub.alias || sub.topic }}</div>
          <div v-if="sub.alias" class="sub-topic-real" :title="sub.topic">{{ sub.topic }}</div>
        </div>
        <span class="sub-qos">Q{{ sub.qos }}</span>
      </div>
    </div>

    <contextmenu :visible.sync="menuVisible" :x="menuX" :y="menuY">
      <a class="context-menu__item" @click="editFromMenu">{{ $t('common.edit') }}</a>
      <a class="context-menu__item" @click="toggleFromMenu">
        {{ menuSub && menuSub.disabled ? $t('common.enable') : $t('common.disable') }}
      </a>
      <a class="context-menu__item" @click="copyTopic">{{ $t('subscription.copyTopic') }}</a>
      <a class="context-menu__item danger" @click="deleteFromMenu">{{ $t('common.delete') }}</a>
    </contextmenu>

    <el-dialog
      :visible.sync="dialogVisible"
      :title="isEdit ? $t('subscription.edit') : $t('subscription.add')"
      width="560px"
      :close-on-click-modal="false"
    >
      <el-form label-width="110px" size="small">
        <el-form-item label="Topic" required>
          <el-input v-model="form.topic" placeholder="demo/#" @input="onTopicInput" />
          <div v-if="topicHasWhitespace" class="topic-whitespace-hint">
            <span class="topic-whitespace-label">{{ $t('subscription.whitespaceHint') }}</span>
            <span class="topic-whitespace-marker">{{ markedTopic }}</span>
          </div>
        </el-form-item>
        <el-form-item label="QoS">
          <el-select v-model="form.qos">
            <el-option :value="0" label="QoS 0" />
            <el-option :value="1" label="QoS 1" />
            <el-option :value="2" label="QoS 2" />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('subscription.color')">
          <el-color-picker v-model="form.color" size="mini" :predefine="predefinedColors" />
          <el-input v-model="form.color" size="small" style="width: 140px; margin-left: 8px" />
        </el-form-item>
        <el-form-item :label="$t('subscription.alias')">
          <el-input v-model="form.alias" :placeholder="$t('subscription.aliasTip')" />
        </el-form-item>
        <el-form-item :label="$t('subscription.enabled')">
          <el-switch v-model="form.enabled" />
        </el-form-item>
        <el-alert :title="$t('subscription.mqtt5Later')" type="info" :closable="false" />
      </el-form>
      <span slot="footer">
        <el-button @click="dialogVisible = false">{{ $t('common.cancel') }}</el-button>
        <el-button type="primary" @click="submit">{{ $t('common.save') }}</el-button>
      </span>
    </el-dialog>
  </div>
</template>

<script>
import Contextmenu from './Contextmenu.vue';
import { predefinedColors, nextColor } from '../mqtt/subs';

function blankForm(subs) {
  return {
    topic: '',
    qos: 0,
    color: nextColor(subs),
    alias: '',
    enabled: true,
  };
}

export default {
  name: 'SubscriptionsList',
  components: { Contextmenu },
  props: {
    subs: { type: Array, default: () => [] },
    activeTopic: { type: String, default: '' },
    disabled: { type: Boolean, default: false },
    whitespaceDetection: { type: Boolean, default: false },
  },
  data() {
    return {
      predefinedColors,
      dialogVisible: false,
      isEdit: false,
      editTopic: '',
      form: blankForm([]),
      menuVisible: false,
      menuX: 0,
      menuY: 0,
      menuSub: null,
    };
  },
  computed: {
    topicHasWhitespace() {
      return this.whitespaceDetection && /\s/.test(this.form.topic || '');
    },
    markedTopic() {
      return String(this.form.topic || '').replace(/\s/g, '␣');
    },
  },
  methods: {
    // MQTTX trims the topic unless whitespace detection is on, in which case the
    // characters are kept (and marked) so a mismatch can be spotted.
    onTopicInput(value) {
      if (!this.whitespaceDetection) {
        this.form.topic = String(value || '').trim();
      }
    },
    openDialog(sub) {
      this.isEdit = !!sub;
      this.editTopic = sub ? sub.topic : '';
      this.form = sub
        ? { topic: sub.topic, qos: sub.qos || 0, color: sub.color || '#34c388', alias: sub.alias || '', enabled: !sub.disabled }
        : blankForm(this.subs);
      this.dialogVisible = true;
    },
    submit() {
      const rawTopic = this.form.topic || '';
      const topic = this.whitespaceDetection ? rawTopic : rawTopic.trim();
      if (!topic) {
        this.$message.error(this.$t('common.inputRequired'));
        return;
      }
      const sub = {
        topic: topic,
        qos: this.form.qos || 0,
        color: this.form.color || '#34c388',
        alias: (this.form.alias || '').trim(),
        disabled: !this.form.enabled,
      };
      this.dialogVisible = false;
      if (this.isEdit) {
        this.$emit('edit', this.editTopic, sub);
      } else {
        this.$emit('add', sub);
      }
    },
    openMenu(sub, event) {
      if (this.disabled) {
        return;
      }
      this.menuSub = sub;
      this.menuX = event.clientX;
      this.menuY = event.clientY;
      this.menuVisible = true;
    },
    editFromMenu() {
      this.menuVisible = false;
      this.openDialog(this.menuSub);
    },
    toggleFromMenu() {
      this.menuVisible = false;
      if (this.menuSub) {
        this.$emit('toggle', this.menuSub);
      }
    },
    deleteFromMenu() {
      this.menuVisible = false;
      if (this.menuSub) {
        this.$emit('delete', this.menuSub.topic);
      }
    },
    copyTopic() {
      this.menuVisible = false;
      if (!this.menuSub) {
        return;
      }
      const topic = this.menuSub.topic;
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(topic).then(
          () => this.$message.success(this.$t('common.copySuccess')),
          () => this.$message.error(this.$t('common.failed')),
        );
        return;
      }
      const area = document.createElement('textarea');
      area.value = topic;
      document.body.appendChild(area);
      area.select();
      try {
        document.execCommand('copy');
        this.$message.success(this.$t('common.copySuccess'));
      } catch (err) {
        this.$message.error(this.$t('common.failed'));
      }
      document.body.removeChild(area);
    },
  },
};
</script>
