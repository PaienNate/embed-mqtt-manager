<template>
  <div class="connection-form-view">
    <div class="form-header">
      <h2>{{ mode === 'edit' ? $t('common.edit') : $t('connection.newConnection') }}</h2>
    </div>

    <el-form ref="form" :model="model" label-width="150px" size="small" class="form-body">
      <el-divider content-position="left">{{ $t('connection.basic') }}</el-divider>
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item :label="$t('common.name')" required>
            <el-input v-model="model.name" :placeholder="$t('common.name')" />
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item :label="$t('connection.protocol')">
            <el-select v-model="model.protocol" @change="onProtocolChange">
              <el-option value="tcp" label="tcp" />
              <el-option value="tls" label="tls" />
              <el-option value="ws" label="ws" />
              <el-option value="wss" label="wss" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item :label="$t('connection.color')">
            <el-color-picker v-model="model.color" size="mini" :predefine="predefinedColors" />
          </el-form-item>
        </el-col>
      </el-row>
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item :label="$t('connection.host')" required>
            <el-input v-model="model.host" placeholder="127.0.0.1" @blur="normalizeHost" />
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item :label="$t('connection.port')" required>
            <el-input-number v-model="model.port" :min="1" :max="65535" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col v-if="isWebSocket" :span="6">
          <el-form-item label="Path">
            <el-input v-model="model.path" placeholder="/mqtt" />
          </el-form-item>
        </el-col>
      </el-row>
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item label="Client ID">
            <el-input v-model="model.clientId" placeholder="auto">
              <i
                slot="suffix"
                class="el-icon-refresh client-id-refresh"
                :title="$t('connection.refreshClientId')"
                @click="refreshClientID"
              ></i>
            </el-input>
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('connection.clientIdWithTime')">
            <el-switch v-model="model.clientIdWithTime" />
          </el-form-item>
        </el-col>
      </el-row>
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item :label="$t('connection.username')">
            <el-input v-model="model.username" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('connection.password')">
            <el-input
              v-model="model.password"
              type="password"
              show-password
              :placeholder="mode === 'edit' ? $t('connection.passwordKeep') : ''"
            />
          </el-form-item>
        </el-col>
      </el-row>

      <el-divider content-position="left">{{ $t('connection.advanced') }}</el-divider>
      <el-row :gutter="12">
        <el-col :span="8">
          <el-form-item :label="$t('connection.connectTimeout')">
            <el-input-number v-model="model.connectTimeoutSeconds" :min="0" :max="300" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item :label="$t('connection.keepAlive')">
            <el-input-number v-model="model.keepAliveSeconds" :min="0" :max="3600" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item :label="$t('connection.reconnectPeriod')">
            <el-input-number
              v-model="model.reconnectPeriodSeconds"
              :min="0"
              :max="3600"
              :disabled="!model.autoReconnect"
              controls-position="right"
            />
          </el-form-item>
        </el-col>
      </el-row>
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item :label="$t('connection.cleanSession')">
            <el-switch v-model="model.cleanSession" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('connection.autoReconnect')">
            <el-switch v-model="model.autoReconnect" />
          </el-form-item>
        </el-col>
      </el-row>

      <el-divider content-position="left">{{ $t('connection.tls') }}</el-divider>
      <el-form-item :label="$t('connection.tls')">
        <el-switch v-model="model.tlsEnabled" />
      </el-form-item>
      <template v-if="model.tlsEnabled">
        <el-form-item v-for="kind in certKinds" :key="kind.key" :label="$t(kind.label)">
          <div class="upload-row">
            <el-select v-model="model[kind.key]" clearable class="grow" :placeholder="$t('info.noCerts')">
              <el-option v-for="cert in certsOf(kind.value)" :key="cert.id" :label="certLabel(cert)" :value="cert.id" />
            </el-select>
            <input :ref="'file-' + kind.key" type="file" @change="onUpload(kind.value, $event)" />
            <el-button size="mini" class="tool" @click="pick(kind.key)">{{ $t('connection.upload') }}</el-button>
          </div>
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item :label="$t('connection.tlsInsecure')">
              <el-switch v-model="model.insecureSkipVerify" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item :label="$t('connection.tlsServerName')">
              <el-input v-model="model.serverName" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item :label="$t('connection.tlsAlpn')">
          <el-input v-model="model.alpn" placeholder="h2,http/1.1" />
        </el-form-item>
      </template>

      <el-divider content-position="left">{{ $t('connection.will') }}</el-divider>
      <el-form-item :label="$t('connection.will')">
        <el-switch v-model="model.willEnabled" />
      </el-form-item>
      <template v-if="model.willEnabled">
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item :label="$t('connection.willTopic')">
              <el-input v-model="model.willTopic" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item :label="$t('connection.willQos')">
              <el-select v-model="model.willQos">
                <el-option :value="0" label="QoS 0" />
                <el-option :value="1" label="QoS 1" />
                <el-option :value="2" label="QoS 2" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item :label="$t('connection.willRetain')">
              <el-switch v-model="model.willRetain" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item :label="$t('connection.willPayload')">
          <el-input v-model="model.willPayload" type="textarea" :rows="2" />
        </el-form-item>
      </template>
    </el-form>

    <div class="form-footer">
      <el-button @click="$emit('cancel')">{{ $t('common.cancel') }}</el-button>
      <el-button :loading="testing" @click="testConnection">{{ $t('common.test') }}</el-button>
      <el-button :loading="saving" @click="submit(false)">{{ $t('connection.saveOnly') }}</el-button>
      <el-button type="primary" :loading="saving" @click="submit(true)">{{ $t('connection.connectAndSave') }}</el-button>
    </div>
  </div>
</template>

<script>
import * as api from '../../mqtt/api';
import { state, colorOf, refreshCerts } from '../../mqtt/store';
import { predefinedColors } from '../../mqtt/subs';

const PROTOCOLS = { tcp: 1883, tls: 8883, ws: 8083, wss: 8084 };

function parseBroker(broker) {
  const m = /^([a-z]+):\/\/([^/:]+)(?::(\d+))?(\/.*)?$/i.exec(String(broker || ''));
  if (!m) {
    return { protocol: 'tcp', host: broker || '127.0.0.1', port: 1883, path: '' };
  }
  const protocol = m[1].toLowerCase() === 'ssl' ? 'tls' : m[1].toLowerCase();
  return {
    protocol: PROTOCOLS[protocol] ? protocol : 'tcp',
    host: m[2],
    port: m[3] ? Number(m[3]) : PROTOCOLS[protocol] || 1883,
    path: m[4] || '',
  };
}

function blankModel() {
  return {
    name: '',
    protocol: 'tcp',
    host: '127.0.0.1',
    port: 1883,
    path: '',
    clientId: '',
    clientIdWithTime: false,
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
    color: '#34c388',
  };
}

export default {
  name: 'ConnectionForm',
  props: {
    mode: { type: String, default: 'new' },
    record: { type: Object, default: null },
    certs: { type: Array, default: () => [] },
  },
  data() {
    return {
      model: blankModel(),
      saving: false,
      testing: false,
      predefinedColors,
      certKinds: [
        { key: 'caId', value: 'ca', label: 'connection.tlsCa' },
        { key: 'certId', value: 'cert', label: 'connection.tlsCert' },
        { key: 'keyId', value: 'key', label: 'connection.tlsKey' },
      ],
    };
  },
  computed: {
    isWebSocket() {
      return this.model.protocol === 'ws' || this.model.protocol === 'wss';
    },
  },
  watch: {
    record: {
      immediate: true,
      handler(next, prev) {
        // App.vue refreshes the connection list every 4s, producing new object
        // references for the same connection ID. Only re-initialize the form on
        // first load or when switching to a different record so unsaved edits
        // are never wiped mid-typing.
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
    mode() {
      this.reset();
    },
  },
  methods: {
    reset() {
      const base = blankModel();
      const rec = this.record;
      if (!rec) {
        this.model = base;
        return;
      }
      const parsed = parseBroker(rec.broker);
      const tls = rec.tls || {};
      const will = rec.will || {};
      this.model = Object.assign(base, {
        name: rec.name || '',
        protocol: parsed.protocol,
        host: parsed.host,
        port: parsed.port,
        path: parsed.path,
        clientId: rec.clientId || '',
        clientIdWithTime: !!rec.clientIdWithTime,
        username: rec.username || '',
        password: '',
        keepAliveSeconds: rec.keepAliveSeconds || 60,
        connectTimeoutSeconds: rec.connectTimeoutSeconds || 10,
        cleanSession: rec.cleanSession !== false,
        autoReconnect: rec.autoReconnect !== false,
        reconnectPeriodSeconds: rec.reconnectPeriodSeconds || 5,
        tlsEnabled: !!rec.tls,
        caId: tls.caId || '',
        certId: tls.certId || '',
        keyId: tls.keyId || '',
        insecureSkipVerify: !!tls.insecureSkipVerify,
        serverName: tls.serverName || '',
        alpn: (tls.alpn || []).join(','),
        willEnabled: !!rec.will,
        willTopic: will.topic || '',
        willPayload: will.payload || '',
        willQos: will.qos || 0,
        willRetain: !!will.retain,
        color: colorOf(rec.id),
      });
    },
    onProtocolChange(protocol) {
      if (PROTOCOLS[protocol]) {
        this.model.port = PROTOCOLS[protocol];
      }
    },
    refreshClientID() {
      let id = '';
      const chars = 'abcdefghijklmnopqrstuvwxyz0123456789';
      for (let i = 0; i < 12; i++) {
        id += chars.charAt(Math.floor(Math.random() * chars.length));
      }
      this.model.clientId = id;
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
          await refreshCerts();
          const map = { ca: 'caId', cert: 'certId', key: 'keyId' };
          this.model[map[kind]] = meta.id;
          this.$message.success(this.$t('connection.uploaded'));
        } catch (err) {
          this.$message.error(api.errorText(err));
        }
      };
      reader.readAsDataURL(file);
      event.target.value = '';
    },
    normalizeHost() {
      const raw = String(this.model.host || '').trim();
      if (!raw) {
        return;
      }
      if (/^[a-z]+:\/\//i.test(raw)) {
        const parsed = parseBroker(raw);
        this.model.protocol = parsed.protocol;
        this.model.host = parsed.host;
        this.model.port = parsed.port;
        if (parsed.path) {
          this.model.path = parsed.path;
        }
        return;
      }
      const m = /^(\[[^\]]+\]|[^:\s]+):(\d{1,5})(\/.*)?$/.exec(raw);
      if (m) {
        const port = Number(m[2]);
        if (port >= 1 && port <= 65535) {
          this.model.host = m[1];
          this.model.port = port;
          if (m[3]) {
            this.model.path = m[3];
          }
        }
      }
    },
    buildBroker() {
      this.normalizeHost();
      const host = String(this.model.host || '').trim();
      const path = this.isWebSocket && this.model.path ? this.model.path : '';
      return this.model.protocol + '://' + host + ':' + this.model.port + path;
    },
    buildRequest() {
      const body = {
        name: this.model.name,
        broker: this.buildBroker(),
        clientId: this.model.clientId,
        clientIdWithTime: this.model.clientIdWithTime,
        username: this.model.username,
        keepAliveSeconds: this.model.keepAliveSeconds,
        connectTimeoutSeconds: this.model.connectTimeoutSeconds,
        cleanSession: this.model.cleanSession,
        autoReconnect: this.model.autoReconnect,
        reconnectPeriodSeconds: this.model.reconnectPeriodSeconds,
      };
      if (this.mode !== 'edit' || this.model.password !== '') {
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
            ? this.model.alpn
                .split(',')
                .map((s) => s.trim())
                .filter((s) => s)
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
    async testConnection() {
      this.normalizeHost();
      if (!String(this.model.host || '').trim()) {
        this.$message.error(this.$t('common.inputRequired'));
        return;
      }
      this.testing = true;
      try {
        const body = this.buildRequest();
        if (this.mode === 'edit' && this.record && this.record.id) {
          body.id = this.record.id;
        }
        const res = await api.testConnection(body);
        if (res && res.ok) {
          this.$message.success(this.$t('connection.testOk'));
        } else {
          this.$message.error((res && res.error) || this.$t('connection.testFailed'));
        }
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.testing = false;
      }
    },
    async submit(connectNow) {
      if (!this.model.name || !this.model.host) {
        this.$message.error(this.$t('common.inputRequired'));
        return;
      }
      this.saving = true;
      try {
        const body = this.buildRequest();
        const saved =
          this.mode === 'edit'
            ? await api.updateConnection(this.record.id, body)
            : await api.createConnection(body);
        this.$emit('saved', saved, { connect: connectNow, color: this.model.color });
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.saving = false;
      }
    },
  },
};
</script>
