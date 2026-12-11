<script setup lang="ts">
import { NAvatar, NButton, NDropdown, useMessage } from 'naive-ui'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRouter } from 'vue-router'
import { useSessionStore } from '@/stores/session'
import { LOGO_URL } from '@/utils/assets'

// 登录后的页面外壳：顶部导航、服务器名称、用户菜单（渲染图 design/mockups/png/web-01-live.png）
const { t } = useI18n()
const router = useRouter()
const message = useMessage()
const session = useSessionStore()

// 导航项随页面逐步补齐（docs/05 §2.2）
const nav = computed(() => [{ name: 'live', label: t('nav.live') }])

const displayName = computed(() => session.user?.displayName || session.user?.username || '')
const initial = computed(() => [...displayName.value][0]?.toUpperCase() ?? '')
const menu = computed(() => [{ key: 'logout', label: t('user.logout') }])

async function onMenu(key: string) {
  if (key !== 'logout') return
  await session.logout()
  message.success(t('user.loggedOut'))
  await router.replace({ name: 'login' })
}
</script>

<template>
  <div class="shell">
    <header class="top">
      <RouterLink to="/" class="brand">
        <img :src="LOGO_URL" alt="" width="32" height="32" />
        <span class="name">{{ t('app.name') }}</span>
        <span class="en">{{ t('app.nameEn') }}</span>
      </RouterLink>
      <nav class="nav">
        <RouterLink
          v-for="item in nav"
          :key="item.name"
          :to="{ name: item.name }"
          class="nav-item"
          active-class="active"
        >
          {{ item.label }}
        </RouterLink>
      </nav>
      <div class="right">
        <span class="server" data-test="server-name">{{ session.info?.name }}</span>
        <NDropdown :options="menu" trigger="click" @select="onMenu">
          <NButton quaternary class="user" data-test="user-menu">
            <NAvatar round size="small" class="avatar">{{ initial }}</NAvatar>
            <span class="user-name">{{ displayName }}</span>
          </NButton>
        </NDropdown>
      </div>
    </header>
    <main class="content">
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}
.top {
  display: flex;
  align-items: center;
  gap: 32px;
  height: 56px;
  padding: 0 20px;
  background: #14171d;
  border-bottom: 1px solid #242a35;
}
.brand {
  display: flex;
  align-items: center;
  gap: 8px;
  color: inherit;
  text-decoration: none;
}
.name {
  font-size: 18px;
  font-weight: 600;
}
.en {
  font-size: 13px;
  color: var(--ee-text-2);
}
.nav {
  display: flex;
  gap: 4px;
  height: 100%;
}
.nav-item {
  display: flex;
  align-items: center;
  padding: 0 14px;
  color: var(--ee-text-2);
  text-decoration: none;
  border-bottom: 2px solid transparent;
}
.nav-item:hover {
  color: var(--ee-text);
}
.nav-item.active {
  color: #7ca8ff;
  border-bottom-color: #4f8cff;
}
.right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 12px;
}
.server {
  padding: 4px 12px;
  border: 1px solid #242a35;
  border-radius: 999px;
  color: var(--ee-text-2);
  font-size: 13px;
}
.avatar {
  background: #4f8cff;
  margin-right: 8px;
}
.content {
  flex: 1;
  padding: 20px;
}
@media (max-width: 640px) {
  .top {
    gap: 12px;
    padding: 0 12px;
  }
  .en,
  .server,
  .user-name {
    display: none;
  }
}
</style>
