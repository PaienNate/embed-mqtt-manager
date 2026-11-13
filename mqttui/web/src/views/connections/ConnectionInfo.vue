<template>
  <el-dialog
    :visible="visible"
    :title="$t('connection.connectTitle')"
    width="620px"
    :close-on-click-modal="false"
    @update:visible="$emit('update:visible', $event)"
    @open="reset"
  >
    <el-form label-width="120px" size="small">
      <el-form-item :label="$t('common.name')">
        <el-input :value="record.name" disabled />
      </el-form-item>
      <el-form-item label="Client ID">
        <el-input v-model="form.clientId" :disabled="connected" />
      </el-form-item>
      <el-form-item :label="$t('connection.username')">
        <el-input v-model="form.username" :disabled="connected" />
      </el-form-item>
      <el-form-item :label="$t('connection.password')">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          :placeholder="$t('connection.passwordKeep')"
          :disabled="connected"
        />
      </el-form-item>
      <el-form-item :label="$t('connection.keepAlive')">
        <el-input-number v-model="form.keepAliveSeconds" :min="0" :max="3600" :disabled="connected" controls-position="right" />
      </el-form-item>
      <el-form-item :label="$t('connection.cleanSession')">
        <el-switch v-model="form.cleanSession" :disabled="connected" />
      </el-form-item>
    </el-form>
    <span slot="footer">
      <el-button @click="$emit('update:visible', false)">{{ $t('common.cancel') }}</el-button>
      <el-button v-if="connected" type="danger" @click="$emit('disconnect')">{{ $t('common.disconnect') }}</el-button>
      <el-button v-else type="primary" :loading="loading" @click="submit">{{ $t('common.connect') }}</el-button>
    </span>
  </el-dialog>
</template>

<script>
export default {
  name: 'ConnectionInfo',
  props: {
    visible: { type: Boolean, default: false },
    record: { type: Object, required: true },
    state: { type: String, default: 'idle' },
    loading: { type: Boolean, default: false },
  },
  data() {
    return {
      form: { clientId: '', username: '', password: '', keepAliveSeconds: 60, cleanSession: true },
    };
  },
  computed: {
    connected() {
      return this.state === 'connected';
    },
  },
  methods: {
    reset() {
      const rec = this.record || {};
      this.form = {
        clientId: rec.clientId || '',
        username: rec.username || '',
        password: '',
        keepAliveSeconds: rec.keepAliveSeconds || 60,
        cleanSession: rec.cleanSession !== false,
      };
    },
    submit() {
      const overrides = {
        clientId: this.form.clientId,
        username: this.form.username,
        keepAliveSeconds: this.form.keepAliveSeconds,
        cleanSession: this.form.cleanSession,
      };
      if (this.form.password !== '') {
        overrides.password = this.form.password;
      }
      this.$emit('connect', overrides);
    },
  },
};
</script>
