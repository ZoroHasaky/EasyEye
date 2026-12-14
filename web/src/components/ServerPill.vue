<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'

// 服务器状态胶囊：连接状态圆点、服务器名称和连接方式（局域网 / 外网）。
const { t } = useI18n()
const session = useSessionStore()
const cams = useCamerasStore()

const via = computed(() => {
  const c = session.info?.connection
  return c ? t(c.external ? 'server.external' : 'server.lan') : ''
})
</script>

<template>
  <span
    class="server-pill"
    :class="{ live: cams.connected }"
    :title="t(cams.connected ? 'server.connected' : 'server.reconnecting')"
  >
    <span class="ee-dot" :class="cams.connected ? 'online' : 'waiting'" />
    <span class="name" data-test="server-name">{{ session.info?.name }}</span>
    <span v-if="via" class="via">{{ via }}</span>
  </span>
</template>

<style scoped>
.server-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 10px;
  font-size: 12px;
  line-height: 16px;
  font-weight: 500;
  color: var(--ee-text);
  white-space: nowrap;
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-pill);
}
.name {
  max-width: 12em;
  overflow: hidden;
  text-overflow: ellipsis;
}
.via {
  padding-left: 6px;
  color: var(--ee-muted);
  border-left: 1px solid var(--ee-line-strong);
}
@media (max-width: 780px) {
  .via {
    display: none;
  }
}
</style>
