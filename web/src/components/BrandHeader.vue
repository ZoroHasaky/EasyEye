<script setup lang="ts">
import { LOGO_URL } from '@/utils/assets'

// 登录页、初始化向导顶部的标志和名称
defineProps<{ subtitle?: string }>()
</script>

<template>
  <header class="brand">
    <img :src="LOGO_URL" alt="" width="40" height="40" />
    <div>
      <div class="name">
        {{ $t('app.name') }} <span class="en">{{ $t('app.nameEn') }}</span>
      </div>
      <div v-if="subtitle" class="sub" data-test="brand-subtitle">{{ subtitle }}</div>
    </div>
  </header>
</template>

<style scoped>
.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 24px;
}
.name {
  font-size: 20px;
  font-weight: 600;
}
.en {
  margin-left: 4px;
  font-size: 13px;
  font-weight: 400;
  color: var(--ee-text-2);
}
.sub {
  font-size: 13px;
  color: var(--ee-text-2);
}
</style>
