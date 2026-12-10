<script setup lang="ts">
import { NAlert } from 'naive-ui'
import { computed } from 'vue'
import { useSessionStore } from '@/stores/session'

// 从外网用明文 HTTP 访问时在所有页面顶部警告，包括登录页（docs/04 §6.2）
const session = useSessionStore()
const show = computed(() => {
  const c = session.info?.connection
  return !!c && c.external && !c.secure
})
</script>

<template>
  <NAlert v-if="show" type="warning" :title="$t('insecure.title')" class="banner" data-test="insecure-banner">
    {{ $t('insecure.body') }}
  </NAlert>
</template>

<style scoped>
.banner {
  border-radius: 0;
}
</style>
