<script setup lang="ts">
import { NAlert, NCard, NSpin } from 'naive-ui'
import { onMounted, ref } from 'vue'
import { api } from '@/api/client'
import type { components } from '@/api/schema'

// 骨架页面：确认前端能通过生成的客户端访问服务端。M1-W2 替换为实时预览。
const info = ref<components['schemas']['SystemInfo']>()
const failed = ref(false)

onMounted(async () => {
  try {
    const { data, error } = await api.GET('/system/info')
    if (error || !data) throw new Error(error?.error.code ?? 'empty response')
    info.value = data
  } catch {
    // 网络错误时 fetch 会直接抛出异常
    failed.value = true
  }
})
</script>

<template>
  <main class="page">
    <NCard title="易家看" class="card">
      <NAlert v-if="failed" type="error" title="无法连接服务器">请确认 easyeye 服务正在运行。</NAlert>
      <dl v-else-if="info" class="kv">
        <dt>服务器</dt>
        <dd data-test="name">{{ info.name }}</dd>
        <dt>版本</dt>
        <dd>{{ info.version }}</dd>
        <dt>状态</dt>
        <dd>{{ info.setupRequired ? '尚未初始化' : '运行中' }}</dd>
      </dl>
      <NSpin v-else size="small" />
    </NCard>
  </main>
</template>

<style scoped>
.page {
  min-height: 100vh;
  display: grid;
  place-items: center;
}
.card {
  width: 360px;
}
.kv {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 8px 16px;
}
.kv dt {
  color: var(--ee-text-2);
}
</style>
