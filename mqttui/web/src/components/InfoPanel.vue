<template>
  <div class="info-panel">
    <div class="section-title">{{ $t('info.title') }}</div>
    <div class="row">
      <span class="label">{{ $t('common.name') }}</span>
      <span class="value">{{ connection.name }}</span>
    </div>
    <div class="row">
      <span class="label">{{ $t('connection.broker') }}</span>
      <span class="value">{{ connection.broker }}</span>
    </div>
    <div class="row">
      <span class="label">{{ $t('connection.clientId') }}</span>
      <span class="value">{{ connection.clientId || '(auto)' }}</span>
    </div>
    <div class="row">
      <span class="label">{{ $t('connection.username') }}</span>
      <span class="value">{{ connection.username || '-' }}</span>
    </div>
    <div class="row">
      <span class="label">{{ $t('connection.password') }}</span>
      <span class="value">{{ connection.hasPassword ? '••••••' : '-' }}</span>
    </div>
    <div class="row">
      <span class="label">{{ $t('info.status') }}</span>
      <span class="value">{{ status.state || connection.state }}</span>
    </div>
    <div class="row">
      <span class="label">{{ $t('info.subscriptions') }}</span>
      <span class="value">{{ (status.subscriptions || []).length }}</span>
    </div>
    <div class="row" v-if="connection.tls">
      <span class="label">{{ $t('connection.tls') }}</span>
      <span class="value">ca={{ connection.tls.caId || '-' }} cert={{ connection.tls.certId || '-' }} key={{ connection.tls.keyId || '-' }}</span>
    </div>
    <div class="row" v-if="connection.will">
      <span class="label">{{ $t('connection.will') }}</span>
      <span class="value">{{ connection.will.topic }} (QoS {{ connection.will.qos }}, retain {{ connection.will.retain ? 'yes' : 'no' }})</span>
    </div>

    <template v-if="storage">
      <div class="section-title">{{ $t('message.storage') }}</div>
      <div class="row">
        <span class="label">{{ $t('message.files') }}</span>
        <span class="value">{{ storage.files }} / {{ storage.groups }} groups / {{ formatBytes(storage.bytes) }}</span>
      </div>
      <div class="row">
        <span class="label">{{ $t('message.rows') }}</span>
        <span class="value">{{ storage.rows }} ({{ $t('message.memRows') }}: {{ storage.memRows }})</span>
      </div>
      <div class="row">
        <span class="label">{{ $t('message.minSeq') }}</span>
        <span class="value">{{ storage.minSeq }}</span>
      </div>
      <div class="row">
        <span class="label">{{ $t('message.maxSeq') }}</span>
        <span class="value">{{ storage.maxSeq }}</span>
      </div>
      <div class="row" v-if="storage.topics && storage.topics.length">
        <span class="label">Top topics</span>
        <span class="value">
          <span v-for="t in storage.topics" :key="t.topic">{{ t.topic }} ({{ t.count }})&nbsp;&nbsp;</span>
        </span>
      </div>
    </template>

    <div class="section-title">{{ $t('info.certs') }}</div>
    <div v-if="!certs.length" class="row">
      <span class="value">{{ $t('info.noCerts') }}</span>
    </div>
    <div v-for="cert in certs" :key="cert.id" class="cert-item">
      <div>
        <el-tag size="mini" type="info">{{ cert.kind }}</el-tag>
        <b style="margin-left: 6px">{{ cert.subject || cert.filename || cert.id }}</b>
        <el-button type="text" size="mini" @click="removeCert(cert)">{{ $t('info.deleteCert') }}</el-button>
      </div>
      <div>{{ $t('info.notAfter') }}: {{ formatDate(cert.notAfter) }}</div>
      <div>{{ $t('info.sha') }}: {{ cert.sha256 }}</div>
    </div>
  </div>
</template>

<script>
import * as api from '../mqtt/api';
import { formatBytes } from '../mqtt/format';

export default {
  name: 'InfoPanel',
  props: {
    connection: { type: Object, required: true },
    status: { type: Object, default: () => ({}) },
    storage: { type: Object, default: null },
    certs: { type: Array, default: () => [] },
  },
  methods: {
    formatBytes,
    formatDate(value) {
      if (!value) {
        return '-';
      }
      return String(value).replace('T', ' ').slice(0, 19);
    },
    async removeCert(cert) {
      try {
        await api.deleteCert(cert.id);
        this.$message.success(this.$t('common.saved'));
        this.$emit('certs-changed');
      } catch (err) {
        if (err && err.response && err.response.status === 409) {
          this.$message.error(this.$t('info.certInUse'));
          return;
        }
        this.$message.error(api.errorText(err));
      }
    },
  },
};
</script>
