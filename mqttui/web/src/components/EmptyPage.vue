<template>
  <div class="empty-page">
    <h2 class="empty-page__title">{{ $t('connection.emptyTitle') }}</h2>
    <p class="empty-page__desc">{{ $t('connection.emptyDesc') }}</p>
    <div class="empty-page__cards">
      <div class="empty-page__card" @click="$emit('create')">
        <i class="el-icon-plus card-icon"></i>
        <span class="empty-page__card-title">{{ $t('connection.newConnection') }}</span>
        <span class="empty-page__card-desc">{{ $t('connection.emptyNewDesc') }}</span>
      </div>
    </div>
  </div>
</template>

<script>
export default {
  name: 'EmptyPage',
};
</script>
