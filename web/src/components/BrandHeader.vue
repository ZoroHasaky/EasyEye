<script setup lang="ts">
import { LOGO_URL } from '@/utils/assets'

// 登录、初始化向导、邀请页顶部：标志、大标题和一行说明，和 App 的登录页相同
defineProps<{ title: string; subtitle?: string }>()
</script>

<template>
  <header class="brand-header">
    <img :src="LOGO_URL" :alt="$t('app.name')" width="52" height="52" class="logo" />
    <h1>{{ title }}</h1>
    <div v-if="subtitle" class="sub" data-test="brand-subtitle">{{ subtitle }}</div>
  </header>
</template>

<style scoped>
.brand-header {
  margin-bottom: 24px;
}
.logo {
  display: block;
  margin-bottom: 18px;
}
h1 {
  margin: 0;
  font-size: var(--ee-fs-title);
  line-height: var(--ee-lh-title);
  font-weight: 600;
  letter-spacing: -0.3px;
}
.sub {
  margin-top: 4px;
  font-size: 13px;
  line-height: 18px;
  color: var(--ee-muted);
}
</style>
