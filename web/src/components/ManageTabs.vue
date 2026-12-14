<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import AppIcon from '@/components/ui/AppIcon.vue'
import type { IconName } from '@/icons/material'
import { useCamerasStore } from '@/stores/cameras'

// “管理”下的三个页面：摄像头、家庭成员、系统。
// 支持桌面端左侧垂直导航栏模式（vertical）和窄屏/移动端水平标签模式。
withDefaults(defineProps<{ vertical?: boolean }>(), { vertical: false })

const { t } = useI18n()
const cams = useCamerasStore()

interface Tab {
  name: string
  icon: IconName
  label: string
  count?: number
  alert: boolean
}

const tabs = computed<Tab[]>(() => [
  {
    name: 'cameras',
    icon: 'videocam',
    label: t('nav.cameras'),
    count: cams.loaded ? cams.cameras.length : undefined,
    alert: false,
  },
  { name: 'members', icon: 'group', label: t('nav.members'), alert: false },
  { name: 'system', icon: 'storage', label: t('nav.system'), alert: !!cams.alert },
])
</script>

<template>
  <nav :class="vertical ? 'manage-rail' : 'ee-fpills'" :aria-label="t('nav.manage')">
    <RouterLink
      v-for="tab in tabs"
      :key="tab.name"
      :to="{ name: tab.name }"
      :class="[vertical ? 'rail-link' : 'ee-fpill', { alert: tab.alert }]"
      active-class="on"
      :data-test="`manage-${tab.name}`"
    >
      <AppIcon v-if="vertical" :name="tab.icon" :size="19" class="rail-icon" />
      <span class="rail-label">{{ tab.label }}</span>
      <span v-if="vertical && tab.count !== undefined" class="rail-count ee-tabular">{{ tab.count }}</span>
      <span v-if="vertical && tab.alert" class="ee-dot waiting rail-alert" />
    </RouterLink>
  </nav>
</template>

<style scoped>
.manage-rail {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.rail-link {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  height: 42px;
  padding: 0 12px;
  font-size: 14px;
  font-weight: 500;
  color: var(--ee-muted);
  text-decoration: none;
  border-radius: var(--ee-r-md);
  transition:
    background-color 0.15s ease,
    color 0.15s ease;
}
.rail-link:hover {
  color: var(--ee-text);
  background: var(--ee-hover);
}
.rail-link.on {
  font-weight: 600;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
}
.rail-link.on::before {
  content: '';
  position: absolute;
  left: 0;
  top: 10px;
  bottom: 10px;
  width: 3px;
  background: var(--ee-primary);
  border-radius: 0 3px 3px 0;
}
.rail-label {
  flex: 1;
  min-width: 0;
}
.rail-count {
  padding: 1px 7px;
  font-size: 12px;
  line-height: 18px;
  font-weight: 500;
  color: var(--ee-muted);
  background: var(--ee-field);
  border-radius: var(--ee-r-pill);
}
.rail-link.on .rail-count {
  color: var(--ee-primary-text);
  background: var(--ee-surface);
}
.rail-alert {
  width: 8px;
  height: 8px;
}
</style>
