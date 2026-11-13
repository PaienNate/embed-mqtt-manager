<template>
  <div class="connection-list">
    <div class="toolbar">
      <span>{{ $t('connection.list') }}</span>
      <el-button
        v-if="storeEnabled && !readOnly"
        type="primary"
        size="mini"
        icon="el-icon-plus"
        @click="$emit('create')"
      >{{ $t('common.create') }}</el-button>
    </div>

    <div v-if="!connections.length" class="empty">{{ $t('connection.empty') }}</div>

    <div
      v-for="conn in connections"
      :key="conn.id"
      class="item"
      :class="{ active: conn.id === selectedId }"
      @click="$emit('select', conn.id)"
    >
      <div class="line1">
        <span class="dot" :class="conn.state"></span>
        <span class="name">{{ conn.name || conn.id }}</span>
        <el-tag v-if="conn.source === 'preset'" size="mini" type="info">{{ $t('connection.preset') }}</el-tag>
        <span class="ops">
          <el-button
            v-if="conn.source === 'store' && !readOnly"
            type="text"
            size="mini"
            icon="el-icon-edit"
            @click.stop="$emit('edit', conn)"
          ></el-button>
        </span>
      </div>
      <div class="broker">{{ conn.broker || '-' }}</div>
    </div>
  </div>
</template>

<script>
export default {
  name: 'ConnectionList',
  props: {
    connections: { type: Array, default: () => [] },
    selectedId: { type: String, default: '' },
    readOnly: { type: Boolean, default: false },
    storeEnabled: { type: Boolean, default: false },
  },
};
</script>
