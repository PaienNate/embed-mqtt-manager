<template>
  <div class="leftbar">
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
