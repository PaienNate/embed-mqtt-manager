<template>
  <div class="connection-info">
    <el-form label-position="top" size="mini" class="info-form">
      <el-row :gutter="16">
        <el-col :span="8">
          <el-form-item :label="$t('common.name')">
            <el-input v-model="form.name" :disabled="connected || !nameEditable" />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item label="Client ID">
            <el-input v-model="form.clientId" :disabled="connected">
              <i
                slot="suffix"
                class="el-icon-refresh client-id-refresh"
                :class="{ disabled: connected }"
                :title="$t('connection.refreshClientId')"
                @click="refreshClientID"
              ></i>
            </el-input>
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item :label="$t('connection.username')">
            <el-input v-model="form.username" :disabled="connected" />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item :label="$t('connection.password')">
            <el-input
              v-model="form.password"
              type="password"
              show-password
              :placeholder="$t('connection.passwordKeep')"
              :disabled="connected"
            />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item :label="$t('connection.keepAlive')">
            <el-input-number
              v-model="form.keepAliveSeconds"
              :min="0"
              :max="3600"
              controls-position="right"
              :disabled="connected"
            />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item :label="$t('connection.cleanSession')">
            <el-checkbox v-model="form.cleanSession" :disabled="connected" border>
              {{ form.cleanSession ? 'true' : 'false' }}
            </el-checkbox>
          </el-form-item>
        </el-col>
      </el-row>
      <div class="info-actions">
        <el-button
          v-if="!connected"
          type="primary"
          size="mini"
          icon="el-icon-caret-right"
          :loading="loading"
          @click="submit"
        >{{ $t('common.connect') }}</el-button>
        <el-button
          v-else
          type="danger"
          size="mini"
          icon="el-icon-close"
          :loading="loading"
          @click="$emit('disconnect')"
        >{{ $t('common.disconnect') }}</el-button>
        <el-button size="mini" @click="$emit('cancel')">{{ $t('common.cancel') }}</el-button>
      </div>
    </el-form>
  </div>
</template>

<script>
// Inline, collapsible "connection info" panel of the detail page — the same
// place MQTTX puts it: under the top bar, open by default, collapsed after a
// successful connect.
export default {
  name: 'ConnectionInfo',
  props: {
    record: { type: Object, required: true },
    connected: { type: Boolean, default: false },
    loading: { type: Boolean, default: false },
    nameEditable: { type: Boolean, default: true },
  },
  data() {
    return {
      form: { name: '', clientId: '', username: '', password: '', keepAliveSeconds: 60, cleanSession: true },
    };
  },
  watch: {
    record: {
      immediate: true,
      handler(next, prev) {
        // Ignore periodic list-refresh object replacements for the same record
        // so user edits (e.g. password, clientId, username) are preserved.
        if (prev !== undefined) {
          const nextId = next && next.id ? next.id : '';
          const prevId = prev && prev.id ? prev.id : '';
          if (nextId === prevId) {
            return;
          }
        }
        this.reset();
      },
    },
  },
  methods: {
    reset() {
      const rec = this.record || {};
      this.form = {
        name: rec.name || '',
        clientId: rec.clientId || '',
        username: rec.username || '',
        password: '',
        keepAliveSeconds: rec.keepAliveSeconds || 60,
        cleanSession: rec.cleanSession !== false,
      };
    },
    refreshClientID() {
      if (this.connected) {
        return;
      }
      let id = '';
      const chars = 'abcdefghijklmnopqrstuvwxyz0123456789';
      for (let i = 0; i < 12; i++) {
        id += chars.charAt(Math.floor(Math.random() * chars.length));
      }
      this.form.clientId = id;
    },
    submit() {
      this.$emit('connect', Object.assign({}, this.form));
    },
  },
};
</script>
