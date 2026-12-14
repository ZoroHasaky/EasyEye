<script setup lang="ts">
import { LOGO_URL } from '@/utils/assets'

// 认证与引导表单顶部：桌面双栏模式下标志在左侧展示板，这里保持简洁标题；窄屏与手机显示完整标志与标题。
defineProps<{ title: string; subtitle?: string }>()
</script>

<template>
  <header class="brand-header">
    <img :src="LOGO_URL" :alt="$t('app.name')" width="48" height="48" class="logo" />
    <h1>{{ title }}</h1>
    <div v-if="subtitle" class="sub" data-test="brand-subtitle">{{ subtitle }}</div>
  </header>
</template>

<style scoped>
.brand-header {
  margin-bottom: 24px;
}
.logo {
  display: none;
  margin-bottom: 16px;
  border-radius: 12px;
}
h1 {
  margin: 0;
  font-size: var(--ee-fs-title);
  line-height: var(--ee-lh-title);
  font-weight: 600;
  letter-spacing: -0.3px;
}
.sub {
  margin-top: 6px;
  font-size: 13px;
  line-height: 19px;
  color: var(--ee-muted);
}
@media (max-width: 859px) {
  .logo {
    display: block;
  }
}
</style>
