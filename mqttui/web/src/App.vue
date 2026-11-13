<template>
  <div class="app">
    <aside class="aside">
      <div class="brand">
        <span class="brand-title">{{ $t('common.appName') }}</span>
        <span v-if="appVersion" class="brand-version">{{ appVersion }}</span>
        <el-dropdown trigger="click" size="mini" @command="changeLang">
          <el-button type="text" size="mini">{{ langLabel }}</el-button>
          <el-dropdown-menu slot="dropdown">
            <el-dropdown-item command="cn">中文</el-dropdown-item>
            <el-dropdown-item command="en">English</el-dropdown-item>
          </el-dropdown-menu>
        </el-dropdown>
        <el-button type="text" size="mini" @click="toggleTheme">{{ themeLabel }}</el-button>
      </div>
      <connection-list
        :connections="connections"
        :selected-id="selectedId"
        :read-only="readOnly"
        :store-enabled="storeEnabled"
        @select="select"
        @create="openCreate"
        @edit="openEdit"
      />
    </aside>

    <main class="main">
      <connection-detail
        v-if="current"
        :key="current.id"
        :connection="current"
        :certs="certs"
        :read-only="readOnly"
        @refresh="load"
        @edit="openEdit"
        @deleted="onDeleted"
      />
      <div v-else class="detail-empty">{{ $t('connection.empty') }}</div>
    </main>

    <connection-form
      :visible.sync="formVisible"
      :connection="editing"
      :certs="certs"
      :store-enabled="storeEnabled"
      @saved="onSaved"
      @certs-changed="loadCerts"
    />
  </div>
</template>

<script>
import * as api from './mqtt/api';
import ConnectionList from './components/ConnectionList.vue';
import ConnectionDetail from './components/ConnectionDetail.vue';
import ConnectionForm from './components/ConnectionForm.vue';
import i18n, { setLocale } from './i18n/i18n';

export default {
  name: 'App',
  components: { ConnectionList, ConnectionDetail, ConnectionForm },
  data() {
    return {
      connections: [],
      selectedId: '',
      formVisible: false,
      editing: null,
      certs: [],
      readOnly: api.isReadOnly(),
      storeEnabled: api.storeEnabled(),
      appVersion: api.version(),
      theme: localStorage.theme || 'light',
      timer: null,
    };
  },
  computed: {
    current() {
      return this.connections.find((c) => c.id === this.selectedId) || null;
    },
    langLabel() {
      return i18n.locale === 'en' ? 'EN' : '中文';
    },
    themeLabel() {
      return this.theme === 'dark' ? this.$t('common.light') : this.$t('common.dark');
    },
  },
  created() {
    this.load();
    this.loadCerts();
    // Poll the connection list so the status dots stay accurate even for
    // connections nobody has open. Sessions themselves stream their own state.
    this.timer = window.setInterval(() => this.load(true), 4000);
  },
  beforeDestroy() {
    if (this.timer) {
      window.clearInterval(this.timer);
    }
  },
  methods: {
    async load(quiet) {
      try {
        const list = await api.listConnections();
        this.connections = list;
        if (!this.selectedId && list.length) {
          this.select(list[0].id);
        } else if (this.selectedId && !list.some((c) => c.id === this.selectedId)) {
          this.selectedId = list.length ? list[0].id : '';
        }
      } catch (err) {
        if (!quiet) {
          this.$message.error(api.errorText(err));
        }
      }
    },
    async loadCerts() {
      try {
        const data = await api.listCerts();
        this.certs = data.certs || [];
      } catch (err) {
        this.certs = [];
      }
    },
    select(id) {
      this.selectedId = id;
    },
    openCreate() {
      this.editing = null;
      this.formVisible = true;
    },
    openEdit(conn) {
      this.editing = conn;
      this.formVisible = true;
    },
    onSaved(conn) {
      this.formVisible = false;
      this.editing = null;
      this.selectedId = conn.id;
      this.load();
    },
    onDeleted() {
      this.selectedId = '';
      this.load();
    },
    changeLang(locale) {
      setLocale(locale);
    },
    toggleTheme() {
      this.theme = this.theme === 'dark' ? 'light' : 'dark';
      if (typeof window.globalChangeTheme === 'function') {
        window.globalChangeTheme(this.theme);
      }
    },
  },
};
</script>
