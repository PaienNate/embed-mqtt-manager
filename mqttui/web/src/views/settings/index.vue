<template>
  <div class="settings-view">
    <h1 class="titlebar">{{ $t('settings.settings') }}</h1>
    <div class="settings-body">
      <div v-if="readOnly" class="readonly-hint">{{ $t('settings.readonlyHint') }}</div>

      <div class="settings-section">{{ $t('settings.general') }}</div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.language') }}</label>
        </div>
        <div class="settings-control">
          <el-select v-model="lang" size="small">
            <el-option value="cn" label="中文" />
            <el-option value="en" label="English" />
          </el-select>
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.autoResub') }}</label>
          <p>{{ $t('settings.autoResubDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-switch v-model="autoResub" @change="set('autoResub', autoResub)" />
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.autoScroll') }}</label>
          <p>{{ $t('settings.autoScrollDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-switch v-model="autoScroll" @change="set('autoScroll', autoScroll)" />
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.autoScrollInterval') }}</label>
        </div>
        <div class="settings-control">
          <el-input-number
            v-model="autoScrollInterval"
            :min="0"
            :max="5000"
            :step="50"
            :disabled="!settings.autoScroll"
            size="small"
            @change="set('autoScrollInterval', autoScrollInterval)"
          />
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.multiTopics') }}</label>
          <p>{{ $t('settings.multiTopicsDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-switch v-model="multiTopics" @change="set('multiTopics', multiTopics)" />
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.maxReconnectTimes') }}</label>
          <p>{{ $t('settings.maxReconnectTimesDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-input-number
            v-model="maxReconnectTimes"
            :min="0"
            :max="1000"
            size="small"
            @change="set('maxReconnectTimes', maxReconnectTimes)"
          />
        </div>
      </div>

      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.topicWhitespaceDetection') }}</label>
          <p>{{ $t('settings.topicWhitespaceDetectionDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-switch v-model="topicWhitespaceDetection" @change="set('topicWhitespaceDetection', topicWhitespaceDetection)" />
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.maxPayloadDisplay') }}</label>
          <p>{{ $t('settings.maxPayloadDisplayDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-input-number
            v-model="maxPayloadDisplayKB"
            :min="0"
            :max="4096"
            :step="16"
            size="small"
            @change="set('maxPayloadDisplayKB', maxPayloadDisplayKB)"
          />
        </div>
      </div>

      <div class="settings-section">{{ $t('settings.appearance') }}</div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.theme') }}</label>
        </div>
        <div class="settings-control">
          <el-radio-group v-model="theme" size="small">
            <el-radio-button label="light">{{ $t('settings.light') }}</el-radio-button>
            <el-radio-button label="dark">{{ $t('settings.dark') }}</el-radio-button>
          </el-radio-group>
        </div>
      </div>

      <div class="settings-section">{{ $t('settings.advanced') }}</div>
      <div class="settings-row">
        <div class="settings-text">
          <label>{{ $t('settings.clearHistory') }}</label>
          <p>{{ $t('settings.clearHistoryDesc') }}</p>
        </div>
        <div class="settings-control">
          <el-button size="small" :loading="clearing" :disabled="readOnly" @click="clearHistory">
            {{ $t('settings.clearHistory') }}
          </el-button>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import * as api from '../../mqtt/api';
import { state, setSetting, refreshConnections } from '../../mqtt/store';
import * as pool from '../../mqtt/messages';
import { setLocale } from '../../i18n/i18n';

export default {
  name: 'Settings',
  data() {
    return {
      settings: state.settings,
      autoResub: state.settings.autoResub,
      autoScroll: state.settings.autoScroll,
      autoScrollInterval: state.settings.autoScrollInterval,
      multiTopics: state.settings.multiTopics,
      maxReconnectTimes: state.settings.maxReconnectTimes,
      topicWhitespaceDetection: state.settings.topicWhitespaceDetection,
      maxPayloadDisplayKB: state.settings.maxPayloadDisplayKB,
      clearing: false,
      readOnly: api.isReadOnly(),
    };
  },
  computed: {
    theme: {
      get() {
        return state.settings.theme;
      },
      set(value) {
        this.changeTheme(value);
      },
    },
    lang: {
      get() {
        return state.settings.lang;
      },
      set(value) {
        this.changeLang(value);
      },
    },
  },
  methods: {
    set(key, value) {
      setSetting(key, value);
    },
    changeLang(value) {
      setSetting('lang', value);
      setLocale(value);
    },
    changeTheme(value) {
      setSetting('theme', value);
      if (typeof window.globalChangeTheme === 'function') {
        window.globalChangeTheme(value);
      }
    },
    async clearHistory() {
      try {
        await this.$confirm(this.$t('settings.clearHistoryConfirm'), 'MQTT', { type: 'warning' });
      } catch (err) {
        return;
      }
      this.clearing = true;
      try {
        await refreshConnections();
        const list = state.connections;
        for (let i = 0; i < list.length; i++) {
          try {
            await api.clearMessages(list[i].id);
          } catch (err) {
            // keep clearing the rest
          }
          pool.clearPool(list[i].id);
        }
        this.$message.success(this.$t('settings.cleared'));
      } finally {
        this.clearing = false;
      }
    },
  },
};
</script>
