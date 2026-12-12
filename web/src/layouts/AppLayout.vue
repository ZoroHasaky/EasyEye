<script setup lang="ts">
import { NAlert } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import AppIcon from '@/components/ui/AppIcon.vue'
import type { IconName } from '@/icons/material'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { LOGO_URL } from '@/utils/assets'

// 登录后的页面外壳（docs/05 §2.2，渲染图 design/mockups/png/web2-01-live-light.png）。
// 桌面是左侧的窄导航栏：实况、回放、管理（只有管理员有），最下面是“我的”；
// 手机是底部标签栏：实况、回放、我的，和 App 相同，管理的入口在“我的”里。
// 各页面自己画标题栏（components/PageHeader.vue）和主体。
const { t } = useI18n()
const route = useRoute()
const session = useSessionStore()
const cams = useCamerasStore()

const isAdmin = computed(() => session.user?.role === 'admin')
// 存储提示（录像盘空间不足、已满）只有管理员处理得了，所以只给管理员看
const alert = computed(() => (isAdmin.value ? cams.alert : undefined))

interface NavItem {
  /** 点击后去的页面 */
  to: string
  /** 哪些页面算在这一项下面 */
  routes: string[]
  icon: IconName
  label: string
  /** 手机上不显示 */
  desktopOnly?: boolean
  /** 右上角的提示圆点：桌面在“管理”上，手机没有“管理”，在“我的”上 */
  alert?: 'desktop' | 'phone'
}
const nav = computed(() => {
  const items: NavItem[] = [
    { to: 'live', routes: ['live'], icon: 'videocam', label: t('nav.live') },
    { to: 'playback', routes: ['playback'], icon: 'history', label: t('nav.playback') },
  ]
  if (isAdmin.value) {
    items.push({
      to: 'cameras',
      routes: ['cameras', 'members', 'system'],
      icon: 'settings',
      label: t('nav.manage'),
      desktopOnly: true,
      alert: alert.value ? 'desktop' : undefined,
    })
  }
  items.push({
    to: 'account',
    routes: ['account'],
    icon: 'person',
    label: t('nav.me'),
    alert: alert.value ? 'phone' : undefined,
  })
  return items
})
const isActive = (item: NavItem) => item.routes.includes(String(route.name))

// 实时推送：摄像头状态、存储提示、会话注销
onMounted(() => cams.connect())
onBeforeUnmount(() => cams.disconnect())
</script>

<template>
  <div class="shell">
    <nav class="nav">
      <RouterLink to="/" class="logo" :aria-label="t('app.name')">
        <img :src="LOGO_URL" alt="" width="40" height="40" />
      </RouterLink>
      <RouterLink
        v-for="item in nav"
        :key="item.to"
        :to="{ name: item.to }"
        class="nav-item"
        :class="[
          { on: isActive(item), 'desktop-only': item.desktopOnly, last: item.to === 'account' },
          item.alert && `alert-${item.alert}`,
        ]"
        :aria-current="isActive(item) ? 'page' : undefined"
        :data-test="`nav-${item.to}`"
      >
        <span class="ind"><AppIcon :name="item.icon" :size="22" /></span>
        {{ item.label }}
      </RouterLink>
    </nav>
    <main class="main">
      <!-- 录像已经停了的情况在每个页面顶部都提示；空间不足但还在录的情况只在“管理”上显示圆点 -->
      <NAlert v-if="alert?.level === 'critical'" type="error" class="critical" data-test="storage-alert">
        {{ t('alert.critical') }}
        <RouterLink :to="{ name: 'system' }" class="ee-link">{{ t('alert.view') }}</RouterLink>
      </NAlert>
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.shell {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 76px minmax(0, 1fr);
}
.nav {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 16px 0 14px;
  background: var(--ee-surface);
  border-right: 1px solid var(--ee-line);
  overflow-y: auto;
  scrollbar-width: none;
}
.logo {
  flex: none;
  display: block;
  width: 40px;
  height: 40px;
  margin-bottom: 14px;
}
.logo img {
  display: block;
}
.nav-item {
  flex: none;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  width: 64px;
  padding: 4px 0;
  font-size: var(--ee-fs-caption);
  line-height: var(--ee-lh-caption);
  font-weight: 500;
  color: var(--ee-muted);
  text-decoration: none;
}
/* “我的”在导航栏的最下面 */
.nav-item.last {
  margin-top: auto;
}
.ind {
  position: relative;
  display: grid;
  place-items: center;
  width: 52px;
  height: 32px;
  border-radius: var(--ee-r-pill);
}
.nav-item:hover .ind {
  background: var(--ee-hover);
}
.nav-item.on {
  font-weight: 600;
  color: var(--ee-primary-text);
}
.nav-item.on .ind {
  background: var(--ee-primary-soft);
}
.nav-item.alert-desktop .ind::after,
.nav-item.alert-phone .ind::after {
  content: '';
  position: absolute;
  top: 4px;
  right: 12px;
  width: 8px;
  height: 8px;
  background: var(--ee-st-waiting);
  border-radius: 50%;
  box-shadow: 0 0 0 2px var(--ee-surface);
}
.nav-item.alert-phone .ind::after {
  display: none;
}
.main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.critical {
  flex: none;
  margin: var(--ee-s3) var(--ee-s6) 0;
}

/* 手机：导航栏移到底部，变成三个标签 */
@media (max-width: 599px) {
  .shell {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr) auto;
  }
  .nav {
    order: 1;
    flex-direction: row;
    gap: 0;
    padding: 8px 0 calc(8px + env(safe-area-inset-bottom));
    border-right: 0;
    border-top: 1px solid var(--ee-line);
    overflow: visible;
  }
  .logo,
  .nav-item.desktop-only {
    display: none;
  }
  .nav-item {
    flex: 1;
    width: auto;
  }
  .nav-item.last {
    margin-top: 0;
  }
  .ind {
    width: 60px;
  }
  .nav-item.alert-phone .ind::after {
    display: block;
    right: 16px;
  }
  .critical {
    margin: var(--ee-s2) var(--ee-s4) 0;
  }
}
</style>
