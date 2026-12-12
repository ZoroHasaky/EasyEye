<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'

// 标题栏右侧的服务器名称和连接方式（局域网 / 外网）。
// 圆点是实时推送的连接状态：绿色表示连着，黄色表示断开后正在重连（这期间摄像头状态不会更新）。
const { t } = useI18n()
const session = useSessionStore()
const cams = useCamerasStore()

const via = computed(() => {
  const c = session.info?.connection
  return c ? t(c.external ? 'server.external' : 'server.lan') : ''
})
</script>

<template>
  <span class="ee-pill" :title="t(cams.connected ? 'server.connected' : 'server.reconnecting')">
    <span class="ee-dot" :class="cams.connected ? 'online' : 'waiting'" />
    <span class="name" data-test="server-name">{{ session.info?.name }}</span>
    <span v-if="via" class="via">· {{ via }}</span>
  </span>
</template>

<style scoped>
.name {
  max-width: 14em;
  overflow: hidden;
  text-overflow: ellipsis;
}
</style>
