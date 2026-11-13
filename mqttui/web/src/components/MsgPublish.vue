<template>
  <div class="msg-publish">
    <div class="publish-header">
      <el-select v-model="payloadType" size="mini" class="payload-select">
        <el-option value="Plaintext" :label="$t('message.plaintext')" />
        <el-option value="Base64" label="Base64" />
        <el-option value="JSON" label="JSON" />
        <el-option value="Hex" label="Hex" />
      </el-select>
      <el-select v-model="qos" size="mini" class="qos-select">
        <el-option :value="0" label="QoS 0" />
        <el-option :value="1" label="QoS 1" />
        <el-option :value="2" label="QoS 2" />
      </el-select>
      <el-checkbox v-model="retain" size="mini" border>Retain</el-checkbox>
      <el-tooltip placement="top" :content="$t('publish.mqtt5Later')" :open-delay="300">
        <el-button size="mini" disabled>Meta</el-button>
      </el-tooltip>
      <div class="history-group">
        <el-button size="mini" icon="el-icon-arrow-left" :disabled="historyIndex <= 0" @click="prevHistory"></el-button>
        <el-button size="mini" class="history-count" @click="backToLatest">
          {{ history.length === 0 || historyIndex < 0 ? '0/0' : historyIndex + 1 + '/' + history.length }}
        </el-button>
        <el-button
          size="mini"
          icon="el-icon-arrow-right"
          :disabled="historyIndex < 0 || historyIndex >= history.length - 1"
          @click="nextHistory"
        ></el-button>
        <el-button size="mini" icon="el-icon-delete" :disabled="historyIndex < 0" @click="deleteHistory"></el-button>
      </div>
      <span class="grow"></span>
      <el-button size="mini" :disabled="payloadType !== 'JSON'" @click="formatJSON">{{ $t('publish.json') }}</el-button>
    </div>

    <div class="publish-row">
      <el-input
        v-model="topic"
        size="mini"
        class="publish-topic"
        :placeholder="multiTopics ? $t('publish.multiTopicHint') : 'Topic'"
        :disabled="disabled"
      />
      <el-button type="primary" size="mini" :loading="sending" :disabled="disabled || !topic" @click="send">
        {{ $t('publish.send') }}
      </el-button>
    </div>

    <el-input
      v-model="payload"
      type="textarea"
      :rows="6"
      class="publish-payload"
      :disabled="disabled"
      spellcheck="false"
    />
  </div>
</template>

<script>
import * as api from '../mqtt/api';
import { base64Encode } from '../mqtt/format';

const HISTORY_KEY = 'mqttui.publish.history';
const MAX_HISTORY = 50;

function loadHistory() {
  try {
    const raw = localStorage.getItem(HISTORY_KEY);
    const list = raw ? JSON.parse(raw) : [];
    return Array.isArray(list) ? list : [];
  } catch (err) {
    return [];
  }
}

function saveHistory(list) {
  try {
    localStorage.setItem(HISTORY_KEY, JSON.stringify(list.slice(-MAX_HISTORY)));
  } catch (err) {
    // ignore storage failures
  }
}

function hexToBase64(hex) {
  const clean = String(hex).replace(/\s+/g, '');
  if (clean.length % 2 !== 0 || /[^0-9a-fA-F]/.test(clean)) {
    throw new Error('invalid hex payload');
  }
  let binary = '';
  for (let i = 0; i < clean.length; i += 2) {
    binary += String.fromCharCode(parseInt(clean.slice(i, i + 2), 16));
  }
  return window.btoa(binary);
}

export default {
  name: 'MsgPublish',
  props: {
    client: { type: Object, default: null },
    disabled: { type: Boolean, default: false },
    multiTopics: { type: Boolean, default: false },
  },
  data() {
    return {
      topic: '',
      payload: '',
      payloadType: 'JSON',
      qos: 0,
      retain: false,
      sending: false,
      history: [],
      historyIndex: -1,
    };
  },
  created() {
    this.history = loadHistory();
    if (this.history.length) {
      this.historyIndex = this.history.length - 1;
    }
  },
  methods: {
    formatJSON() {
      try {
        this.payload = JSON.stringify(JSON.parse(this.payload), null, 2);
      } catch (err) {
        this.$message.warning(err.message);
      }
    },
    applyHistory(index) {
      const item = this.history[index];
      if (!item) {
        return;
      }
      this.historyIndex = index;
      this.topic = item.topic || '';
      this.payload = item.payload || '';
      this.payloadType = item.payloadType || 'Plaintext';
      this.qos = item.qos || 0;
      this.retain = !!item.retain;
    },
    prevHistory() {
      if (this.historyIndex > 0) {
        this.applyHistory(this.historyIndex - 1);
      }
    },
    nextHistory() {
      if (this.historyIndex >= 0 && this.historyIndex < this.history.length - 1) {
        this.applyHistory(this.historyIndex + 1);
      }
    },
    backToLatest() {
      if (this.history.length) {
        this.applyHistory(this.history.length - 1);
      }
    },
    deleteHistory() {
      if (this.historyIndex < 0) {
        return;
      }
      this.history.splice(this.historyIndex, 1);
      saveHistory(this.history);
      this.historyIndex = Math.min(this.historyIndex, this.history.length - 1);
      if (this.historyIndex >= 0) {
        this.applyHistory(this.historyIndex);
      } else {
        this.payload = '';
      }
    },
    pushHistory() {
      const entry = {
        topic: this.topic,
        payload: this.payload,
        payloadType: this.payloadType,
        qos: this.qos,
        retain: this.retain,
      };
      const last = this.history[this.history.length - 1];
      if (!last || JSON.stringify(last) !== JSON.stringify(entry)) {
        this.history.push(entry);
        if (this.history.length > MAX_HISTORY) {
          this.history = this.history.slice(-MAX_HISTORY);
        }
        saveHistory(this.history);
      }
      this.historyIndex = this.history.length - 1;
    },
    encodePayload() {
      const type = this.payloadType;
      if (type === 'Base64') {
        try {
          window.atob(this.payload);
        } catch (err) {
          throw new Error('invalid base64 payload');
        }
        return { payload: this.payload, encoding: 'base64' };
      }
      if (type === 'Hex') {
        return { payload: hexToBase64(this.payload), encoding: 'base64' };
      }
      if (type === 'JSON') {
        if (this.payload.trim()) {
          try {
            JSON.parse(this.payload);
          } catch (err) {
            throw new Error('invalid JSON payload: ' + err.message);
          }
        }
        return { payload: this.payload, encoding: 'utf8' };
      }
      return { payload: this.payload, encoding: 'utf8' };
    },
    async send() {
      const topics = this.multiTopics
        ? String(this.topic)
            .split(',')
            .map((t) => t.trim())
            .filter((t) => t)
        : [String(this.topic).trim()];
      if (!topics.length) {
        this.$message.error(this.$t('publish.noTopic'));
        return;
      }
      let encoded;
      try {
        encoded = this.encodePayload();
      } catch (err) {
        this.$message.error(err.message);
        return;
      }
      this.sending = true;
      try {
        for (let i = 0; i < topics.length; i++) {
          await this.client.publishText(topics[i], encoded.payload, this.qos, this.retain, encoded.encoding);
          this.$emit('published', {
            topic: topics[i],
            payload: encoded.payload,
            encoding: encoded.encoding,
            text: encoded.encoding === 'utf8' ? encoded.payload : '',
            qos: this.qos,
            retain: this.retain,
          });
        }
        this.pushHistory();
        this.$message.success(this.$t('publish.sent'));
      } catch (err) {
        this.$message.error(api.errorText(err));
      } finally {
        this.sending = false;
      }
    },
    encodePayloadPreview() {
      return base64Encode(this.payload || '');
    },
  },
};
</script>
