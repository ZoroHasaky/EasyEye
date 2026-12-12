<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { useCamerasStore } from '@/stores/cameras'

// “管理”下的三个页面：摄像头、家庭成员、系统，放在标题旁边切换。只有管理员进得来。
// “系统”上的圆点表示有存储提示要处理（详情在系统页）。
const { t } = useI18n()
const cams = useCamerasStore()

const tabs = computed(() => [
  { name: 'cameras', label: t('nav.cameras'), alert: false },
  { name: 'members', label: t('nav.members'), alert: false },
  { name: 'system', label: t('nav.system'), alert: !!cams.alert },
])
</script>

<template>
  <nav class="ee-fpills" :aria-label="t('nav.manage')">
    <RouterLink
      v-for="tab in tabs"
      :key="tab.name"
      :to="{ name: tab.name }"
      class="ee-fpill"
      :class="{ alert: tab.alert }"
      active-class="on"
      :data-test="`manage-${tab.name}`"
    >
      {{ tab.label }}
    </RouterLink>
  </nav>
</template>
