<template>
  <el-dialog
    :visible="visible"
    :title="isEdit ? $t('common.edit') : $t('common.create')"
    width="720px"
    :close-on-click-modal="false"
    @update:visible="$emit('update:visible', $event)"
    @open="reset"
  >
    <el-form ref="form" :model="model" label-width="150px" size="small">
      <el-form-item :label="$t('common.name')">
        <el-input v-model="model.name" :disabled="isEdit && isPreset" />
      </el-form-item>
      <el-form-item :label="$t('connection.broker')">
        <el-input v-model="model.broker" :placeholder="$t('connection.brokerHint')" :disabled="isPreset" />
      </el-form-item>
      <el-form-item :label="$t('connection.clientId')">
        <el-input v-model="model.clientId" :disabled="isPreset" />
      </el-form-item>
      <el-form-item :label="$t('connection.username')">
        <el-input v-model="model.username" :disabled="isPreset" />
      </el-form-item>
      <el-form-item :label="$t('connection.password')">
        <el-input
          v-model="model.password"
          type="password"
          show-password
          :placeholder="isEdit ? $t('connection.passwordKeep') : ''"
          :disabled="isPreset"
        />
      </el-form-item>

      <el-divider content-position="left">{{ $t('connection.keepAlive') }}</el-divider>
      <el-row>
        <el-col :span="12">
          <el-form-item :label="$t('connection.keepAlive')" label-width="150px">
            <el-input-number v-model="model.keepAliveSeconds" :min="0" :max="3600" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('connection.connectTimeout')" label-width="150px">
            <el-input-number v-model="model.connectTimeoutSeconds" :min="0" :max="300" />
          </el-form-item>
        </el-col>
      </el-row>
      <el-row>
        <el-col :span="12">
          <el-form-item :label="$t('connection.cleanSession')" label-width="150px">
            <el-switch v-model="model.cleanSession" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('connection.autoReconnect')" label-width="150px">
            <el-switch v-model="model.autoReconnect" />
          </el-form-item>
        </el-col>
      </el-row>
      <el-form-item v-if="model.autoReconnect" :label="$t('connection.reconnectPeriod')">
        <el-input-number v-model="model.reconnectPeriodSeconds" :min="0" :max="3600" />
      </el-form-item>

      <el-divider content-position="left">{{ $t('connection.tls') }}</el-divider>
      <el-form-item :label="$t('connection.tls')">
        <el-switch v-model="model.tlsEnabled" />
      </el-form-item>
      <template v-if="model.tlsEnabled">
        <el-form-item v-for="kind in certKinds" :key="kind.key" :label="$t(kind.label)">
          <div class="upload-row">
            <el-select v-model="model[kind.key]" clearable class="grow" :placeholder="$t('info.noCerts')">
              <el-option
                v-for="cert in certsOf(kind.value)"
                :key="cert.id"
                :label="certLabel(cert)"
                :value="cert.id"
              />
            </el-select>
            <input :ref="'file-' + kind.key" type="file" @change="onUpload(kind.value, $event)" />
            <el-button size="mini" class="tool" @click="pick(kind.key)">{{ $t('connection.upload') }}</el-button>
          </div>
        </el-form-item>
        <el-form-item :label="$t('connection.tlsInsecure')">
          <el-switch v-model="model.insecureSkipVerify" />
        </el-form-item>
        <el-form-item :label="$t('connection.tlsServerName')">
          <el-input v-model="model.serverName" />
        </el-form-item>
        <el-form-item :label="$t('connection.tlsAlpn')">
          <el-input v-model="model.alpn" placeholder="h2,http/1.1" />
        </el-form-item>
      </template>

      <el-divider content-position="left">{{ $t('connection.will') }}</el-divider>
      <el-form-item :label="$t('connection.will')">
        <el-switch v-model="model.willEnabled" />
      </el-form-item>
      <template v-if="model.willEnabled">
        <el-form-item :label="$t('connection.willTopic')">
          <el-input v-model="model.willTopic" />
        </el-form-item>
        <el-form-item :label="$t('connection.willPayload')">
          <el-input v-model="model.willPayload" type="textarea" :rows="2" />
        </el-form-item>
        <el-row>
          <el-col :span="12">
            <el-form-item :label="$t('connection.willQos')" label-width="150px">
              <el-select v-model="model.willQos">
                <el-option :value="0" label="0" />
                <el-option :value="1" label="1" />
                <el-option :value="2" label="2" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item :label="$t('connection.willRetain')" label-width="150px">
              <el-switch v-model="model.willRetain" />
            </el-form-item>
          </el-col>
        </el-row>
      </template>
    </el-form>

    <span slot="footer">
      <el-button :loading="testing" @click="test">{{ $t('common.test') }}</el-button>
      <el-button @click="$emit('update:visible', false)">{{ $t('common.cancel') }}</el-button>
      <el-button type="primary" :loading="saving" :disabled="isPreset" @click="submit">{{ $t('common.save') }}</el-button>
    </span>
  </el-dialog>
</template>

<script>
import * as api from '../mqtt/api';

function blankModel() {
  return {
    name: '',
    broker: 'tcp://127.0.0.1:1883',
    clientId: '',
    username: '',
    password: '',
    keepAliveSeconds: 60,
    connectTimeoutSeconds: 10,
    cleanSession: true,
    autoReconnect: true,
    reconnectPeriodSeconds: 5,
    tlsEnabled: false,
    caId: '',
    certId: '',
    keyId: '',
    insecureSkipVerify: false,
    serverName: '',
    alpn: '',
    willEnabled: false,
    willTopic: '',
    willPayload: '',
    willQos: 0,
    willRetain: false,
  };
}

export default {
  name: 'ConnectionForm',
  props: {
    visible: { type: Boolean, default: false },
    connection: { type: Object, default: null },
    certs: { type: Array, default: () => [] },
    storeEnabled: { type: Boolean, default: false },
  },
  data() {
    return {
      model: blankModel(),
      saving: false,
      testing: false,
      certKinds: [
        { key: 'caId', value: 'ca', label: 'connection.tlsCa' },
        { key: 'certId', value: 'cert', label: 'connection.tlsCert' },
        { key: 'keyId', value: 'key', label: 'connection.tlsKey' },
      ],
    };
  },
  computed: {
    isEdit() {
      return !!(this.connection && this.connection.id);
    },
    isPreset() {
      return !!this.connection && this.connection.source === 'preset';
    },
  },
  methods: {
    reset() {
      const base = blankModel();
      const conn = this.connection;
      if (!conn) {
        this.model = base;
        return;
      }
      const tls = conn.tls || {};
      const will = conn.will || {};
      this.model = Object.assign(base, {
        name: conn.name || '',
        broker: conn.broker || '',
        clientId: conn.clientId || '',
        username: conn.username || '',
        password: '',
        keepAliveSeconds: conn.keepAliveSeconds || 60,
        connectTimeoutSeconds: conn.connectTimeoutSeconds || 10,
        cleanSession: conn.cleanSession !== false,
        autoReconnect: conn.autoReconnect !== false,
        reconnectPeriodSeconds: conn.reconnectPeriodSeconds || 5,
        tlsEnabled: !!conn.tls,
        caId: tls.caId || '',
        certId: tls.certId || '',
        keyId: tls.keyId || '',
        insecureSkipVerify: !!tls.insecureSkipVerify,
        serverName: tls.serverName || '',
        alpn: (tls.alpn || []).join(','),
        willEnabled: !!conn.will,
        willTopic: will.topic || '',
        willPayload: will.payload || '',
        willQos: will.qos || 0,
        willRetain: !!will.retain,
      });
    },
    certsOf(kind) {
      return (this.certs || []).filter((c) => c.kind === kind);
    },
    certLabel(cert) {
      const when = cert.notAfter ? ' · ' + String(cert.notAfter).slice(0, 10) : '';
      return (cert.subject || cert.filename || cert.id) + when;
    },
    pick(key) {
      const input = this.$refs['file-' + key];
      const el = Array.isArray(input) ? input[0] : input;
      if (el) {
        el.click();
      }
    },
    onUpload(kind, event) {
      const file = event.target.files && event.target.files[0];
      if (!file) {
        return;
      }
      const reader = new FileReader();
      reader.onload = async () => {
        const result = String(reader.result || '');
        const comma = result.indexOf(',');
        const content = comma >= 0 ? result.slice(comma + 1) : result;
        try {
          const meta = await api.uploadCert({ kind: kind, filename: file.name, content: content });
          this.$message.success(this.$t('connection.uploaded'));
          this.$emit('certs-changed');
          const map = { ca: 'caId', cert: 'certId', key: 'keyId' };
          this.model[map[kind]] = meta.id;
        } catch (err) {
          this.$message.error(api.errorText(err));
        }
      };
      reader.readAsDataURL(file);
      event.target.value = '';
    },
    buildRequest() {
      const body = {
        name: this.model.name,
        broker: this.model.broker,
        clientId: this.model.clientId,
        username: this.model.username,
        keepAliveSeconds: this.model.keepAliveSeconds,
        connectTimeoutSeconds: this.model.connectTimeoutSeconds,
        cleanSession: this.model.cleanSession,
        autoReconnect: this.model.autoReconnect,
        reconnectPeriodSeconds: this.model.reconnectPeriodSeconds,
      };
      // An empty password on edit means "keep the stored one".
      if (!this.isEdit || this.model.password !== '') {
        body.password = this.model.password;
      }
      if (this.model.tlsEnabled) {
        body.tls = {
          caId: this.model.caId,
          certId: this.model.certId,
          keyId: this.model.keyId,
          insecureSkipVerify: this.model.insecureSkipVerify,
          serverName: this.model.serverName,
          alpn: this.model.alpn
            ? this.model.alpn.split(',').map((s) => s.trim()).filter((s) => s)
            : [],
        };
      }
      if (this.model.willEnabled && this.model.willTopic) {
        body.will = {
          topic: this.model.willTopic,
          payload: this.model.willPayload,
          qos: this.model.willQos,
          retain: this.model.willRetain,
        };
      }
      return body;
    },
    async test() {
      this.testing = true;
      try {
        const body = this.buildRequest();
        if (this.editing && this.editing.id) {
          body.id = this.editing.id;
        }
        const res = await api.testConnection(body);
        if (res.ok) {
          this.$message.success(this.$t('connection.testOk'));
        } else {
          this.$message.error(res.error || this.$t('connection.testFailed'));
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.testing = false;
      }
    },
    async submit() {
      if (!this.model.name || !this.model.broker) {
        this.$message.error(this.$t('connection.broker'));
        return;
      }
      this.saving = true;
      try {
        const body = this.buildRequest();
        const saved = this.isEdit
          ? await api.updateConnection(this.connection.id, body)
          : await api.createConnection(body);
        this.$message.success(this.$t('common.saved'));
        this.$emit('saved', saved);
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.saving = false;
      }
    },
  },
};
</script>
