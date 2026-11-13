<template>
  <div class="leftbar">
    <div class="leftbar-logo" :title="$t('common.appName')" @click="go('/recent_connections')">
      <svg viewBox="0 0 32 32" width="24" height="24" aria-hidden="true">
        <circle cx="16" cy="23" r="3.1" fill="currentColor" />
        <path d="M9.9 16.9a8.7 8.7 0 0 1 12.2 0" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" />
        <path d="M5.7 12.3a14.6 14.6 0 0 1 20.6 0" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" opacity="0.5" />
      </svg>
    </div>
    <el-tooltip placement="right" :content="$t('connection.list')" :open-delay="400">
      <button class="bar-item" :class="{ active: isConnections }" @click="go('/recent_connections')">
        <i class="el-icon-s-grid"></i>
      </button>
    </el-tooltip>
    <el-tooltip placement="right" :content="$t('connection.newConnection')" :open-delay="400">
      <button class="bar-item" :class="{ active: isNew }" @click="go('/recent_connections/new')">
        <i class="el-icon-plus"></i>
      </button>
    </el-tooltip>
    <div class="bar-gap"></div>
    <el-tooltip placement="right" :content="$t('settings.settings')" :open-delay="400">
      <button class="bar-item" :class="{ active: isSettings }" @click="go('/settings')">
        <i class="el-icon-setting"></i>
      </button>
    </el-tooltip>
    <el-tooltip placement="right" :content="$t('about.about')" :open-delay="400">
      <button class="bar-item" :class="{ active: isAbout }" @click="go('/about')">
        <i class="el-icon-info"></i>
      </button>
    </el-tooltip>
  </div>
</template>

<script>
export default {
  name: 'Leftbar',
  computed: {
    routeName() {
      return this.$route.name;
    },
    isConnections() {
      return ['Connections', 'ConnectionDetails', 'EditConnection'].indexOf(this.routeName) >= 0;
    },
    isNew() {
      return this.routeName === 'NewConnection';
    },
    isSettings() {
      return this.routeName === 'Settings';
    },
    isAbout() {
      return this.routeName === 'About';
    },
  },
  methods: {
    go(path) {
      if (this.$route.path !== path) {
        this.$router.push(path).catch(() => {});
      }
    },
  },
};
</script>
