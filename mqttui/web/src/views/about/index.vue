<template>
  <div class="about-view">
    <h1 class="titlebar">{{ $t('about.about') }}</h1>
    <div class="about-card">
      <div class="about-logo">MQTT UI</div>
      <div class="about-desc">{{ $t('about.desc') }}</div>
      <div class="about-row">
        <span class="label">{{ $t('about.version') }}</span>
        <span class="value">{{ version }}</span>
      </div>
      <div class="about-row">
        <span class="label">{{ $t('about.source') }}</span>
        <span class="value">embedMqttClient · mqttui</span>
      </div>
      <div class="about-row">
        <span class="label">{{ $t('about.license') }}</span>
        <span class="value">MIT (base: redisui/ARDM, MIT)</span>
      </div>
      <p class="about-note">{{ $t('about.note') }}</p>
    </div>
  </div>
</template>

<script>
import { version as runtimeVersion } from '../../mqtt/api';

export default {
  name: 'About',
  computed: {
    version() {
      return runtimeVersion() || 'dev';
    },
  },
};
</script>
