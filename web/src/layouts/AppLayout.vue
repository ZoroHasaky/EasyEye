<script setup lang="ts">
import { NAlert } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import ServerPill from '@/components/ServerPill.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import type { IconName } from '@/icons/material'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { THEME_MODES, useTheme } from '@/theme/mode'
import { LOGO_URL } from '@/utils/assets'

// 登录后的全新页面外壳：
// 桌面端为全宽顶部指挥栏（左侧品牌 + 服务器状态、居中主导航、右侧快捷主题切换 + 账号入口），释放监控墙横向视野；
// 手机端（< 600px）自动回退为底部标签栏（实况、回放、我的），保持单手操作与 App 一致。
const { t } = useI18n()
const route = useRoute()
const session = useSessionStore()
const cams = useCamerasStore()
const { mode, setMode } = useTheme()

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

const themeIcon = computed<IconName>(() =>
  mode.value === 'dark' ? 'dark_mode' : mode.value === 'light' ? 'light_mode' : 'brightness_auto',
)
const themeTooltip = computed(() => t('theme.quickSwitch', { mode: t(`theme.${mode.value}`) }))
function cycleTheme() {
  const idx = THEME_MODES.indexOf(mode.value)
  setMode(THEME_MODES[(idx + 1) % THEME_MODES.length]!)
}

// 实时推送：摄像头状态、存储提示、会话注销
onMounted(() => cams.connect())
onBeforeUnmount(() => cams.disconnect())
</script>

<template>
  <div class="shell">
    <header class="topbar">
      <div class="top-left">
        <RouterLink to="/" class="brand" :aria-label="t('app.name')">
          <img :src="LOGO_URL" alt="" width="30" height="30" />
          <span class="brand-name">{{ t('app.name') }}</span>
        </RouterLink>
        <span class="brand-sep" />
        <ServerPill class="top-server" />
      </div>

      <nav class="nav" :aria-label="t('app.name')">
        <RouterLink
          v-for="item in nav"
          :key="item.to"
          :to="{ name: item.to }"
          class="nav-item"
          :class="[
            { on: isActive(item), 'desktop-only': item.desktopOnly, 'nav-account': item.to === 'account' },
            item.alert && `alert-${item.alert}`,
          ]"
          :aria-current="isActive(item) ? 'page' : undefined"
          :data-test="`nav-${item.to}`"
        >
          <span class="ind"><AppIcon :name="item.icon" :size="19" /></span>
          <span class="nav-label">{{ item.label }}</span>
        </RouterLink>
      </nav>

      <div class="top-right">
        <button
          type="button"
          class="theme-btn"
          :title="themeTooltip"
          :aria-label="themeTooltip"
          @click="cycleTheme"
        >
          <AppIcon :name="themeIcon" :size="18" />
        </button>
      </div>
    </header>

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
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: 56px minmax(0, 1fr);
}
.topbar {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 56px;
  padding: 0 var(--ee-s5);
  background: var(--ee-surface);
  border-bottom: 1px solid var(--ee-line);
  z-index: 10;
}
.top-left {
  flex: none;
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  text-decoration: none;
}
.brand img {
  display: block;
  border-radius: 8px;
}
.brand-name {
  font-size: 16px;
  line-height: 22px;
  font-weight: 700;
  letter-spacing: -0.2px;
  color: var(--ee-text);
  white-space: nowrap;
}
.brand-sep {
  flex: none;
  width: 1px;
  height: 18px;
  background: var(--ee-line);
}
.nav {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 4px;
}
.nav-item {
  position: relative;
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 36px;
  padding: 0 14px;
  font-size: 14px;
  line-height: 20px;
  font-weight: 500;
  color: var(--ee-muted);
  text-decoration: none;
  border-radius: 10px;
  border: 1px solid transparent;
  transition:
    color 0.15s ease,
    background-color 0.15s ease,
    border-color 0.15s ease;
}
/* 主导航居中，账号入口贴右侧 */
.nav-item:first-child {
  margin-left: auto;
}
.nav-item.nav-account {
  margin-left: auto;
  padding: 0 13px 0 10px;
  background: var(--ee-field);
  border-color: var(--ee-line);
  border-radius: var(--ee-r-pill);
  color: var(--ee-text);
}
.nav-item:hover {
  color: var(--ee-text);
  background: var(--ee-hover);
}
.nav-item.nav-account:hover {
  border-color: var(--ee-line-strong);
  background: var(--ee-surface-subtle);
}
.nav-item.on {
  font-weight: 600;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
}
.nav-item.nav-account.on {
  border-color: var(--ee-primary);
}
.ind {
  position: relative;
  display: inline-grid;
  place-items: center;
}
.nav-item.alert-desktop .ind::after,
.nav-item.alert-phone .ind::after {
  content: '';
  position: absolute;
  top: -3px;
  right: -4px;
  width: 8px;
  height: 8px;
  background: var(--ee-st-waiting);
  border-radius: 50%;
  box-shadow: 0 0 0 2px var(--ee-surface);
}
.nav-item.alert-phone .ind::after {
  display: none;
}
.top-right {
  flex: none;
  display: flex;
  align-items: center;
  gap: 8px;
}
.theme-btn {
  display: inline-grid;
  place-items: center;
  width: 36px;
  height: 36px;
  padding: 0;
  color: var(--ee-muted);
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: 50%;
  cursor: pointer;
  transition:
    color 0.15s ease,
    border-color 0.15s ease,
    background-color 0.15s ease;
}
.theme-btn:hover {
  color: var(--ee-text);
  border-color: var(--ee-line-strong);
  background: var(--ee-surface-subtle);
}
.main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.critical {
  flex: none;
  margin: var(--ee-s3) var(--ee-s5) 0;
}

/* 中等宽度桌面：精简左侧文字避免拥挤 */
@media (max-width: 960px) {
  .brand-name,
  .brand-sep {
    display: none;
  }
}
@media (max-width: 720px) {
  .top-server {
    display: none;
  }
}

/* 手机：顶栏移到底部，变成三个标签 */
@media (max-width: 599px) {
  .shell {
    grid-template-rows: minmax(0, 1fr) auto;
  }
  .topbar {
    order: 1;
    height: auto;
    padding: 6px 8px calc(6px + env(safe-area-inset-bottom));
    border-bottom: 0;
    border-top: 1px solid var(--ee-line);
  }
  .top-left,
  .top-right,
  .nav-item.desktop-only {
    display: none;
  }
  .nav {
    gap: 0;
    justify-content: space-around;
  }
  .nav-item,
  .nav-item:first-child,
  .nav-item.nav-account {
    flex: 1;
    flex-direction: column;
    gap: 2px;
    height: auto;
    margin-left: 0;
    padding: 4px 0;
    font-size: var(--ee-fs-caption);
    line-height: var(--ee-lh-caption);
    background: none;
    border: 0;
    border-radius: 0;
    color: var(--ee-muted);
  }
  .nav-item:hover,
  .nav-item.nav-account:hover {
    background: none;
  }
  .nav-item.on,
  .nav-item.nav-account.on {
    color: var(--ee-primary-text);
    background: none;
  }
  .ind {
    width: 56px;
    height: 30px;
    border-radius: var(--ee-r-pill);
  }
  .nav-item.on .ind {
    background: var(--ee-primary-soft);
  }
  .nav-item.alert-phone .ind::after {
    display: block;
    top: 3px;
    right: 14px;
  }
  .critical {
    margin: var(--ee-s2) var(--ee-s4) 0;
  }
}
</style>
