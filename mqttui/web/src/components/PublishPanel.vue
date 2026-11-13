<template>
  <div class="publish-panel">
    <el-form label-width="90px" size="small">
      <el-form-item :label="$t('publish.topic')">
        <el-input v-model="topic" :disabled="disabled" />
      </el-form-item>
      <el-form-item :label="$t('publish.qos')">
        <el-radio-group v-model="qos" :disabled="disabled">
          <el-radio-button :label="0">0</el-radio-button>
          <el-radio-button :label="1">1</el-radio-button>
          <el-radio-button :label="2">2</el-radio-button>
        </el-radio-group>
        <el-checkbox v-model="retain" :disabled="disabled" style="margin-left: 16px">
          {{ $t('publish.retain') }}
        </el-checkbox>
        <el-radio-group v-model="encoding" :disabled="disabled" style="margin-left: 16px">
          <el-radio-button label="utf8">{{ $t('publish.text') }}</el-radio-button>
          <el-radio-button label="base64">{{ $t('publish.base64') }}</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item :label="$t('publish.payload')">
        <el-input
          v-model="payload"
          type="textarea"
          :rows="10"
          :disabled="disabled"
          class="mono"
        />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :disabled="disabled" :loading="sending" @click="send">{{ $t('publish.send') }}</el-button>
        <el-button :disabled="disabled" @click="formatJson">{{ $t('publish.json') }}</el-button>
        <span class="hint">{{ payload ? payload.length + ' chars' : '' }}</span>
      </el-form-item>
    </el-form>
  </div>
</template>

<script>
import * as api from '../mqtt/api';

export default {
  name: 'PublishPanel',
  props: {
    client: { type: Object, default: null },
    disabled: { type: Boolean, default: false },
  },
  data() {
    return { topic: '', payload: '', qos: 0, retain: false, encoding: 'utf8', sending: false };
  },
  methods: {
    formatJson() {
      try {
        this.payload = JSON.stringify(JSON.parse(this.payload), null, 2);
      } catch (err) {
        this.$message.warning(err.message);
      }
    },
    async send() {
      if (!this.topic) {
        this.$message.error(this.$t('publish.emptyTopic'));
        return;
      }
      this.sending = true;
      try {
        await this.client.publishText(this.topic, this.payload, this.qos, this.retain, this.encoding);
        this.$message.success(this.$t('publish.sent'));
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.sending = false;
      }
    },
  },
};
</script>
