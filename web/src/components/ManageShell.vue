<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import ManageTabs from '@/components/ManageTabs.vue'
import PageHeader from '@/components/PageHeader.vue'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { useMediaQuery } from '@/utils/media'

// 管理工作区统一框架（摄像头、家庭成员、系统）：
// 桌面宽屏（>= 900px）为左侧粘性导航栏 + 右侧内容工作台，彻底消除双重标题栏；
// 窄屏及手机回退为顶部水平标签栏。
defineProps<{
  title: string
  subtitle?: string
}>()

const { t } = useI18n()
const session = useSessionStore()
const cams = useCamerasStore()
const narrow = useMediaQuery('(max-width: 899px)')

const via = computed(() => {
  const c = session.info?.connection
  return c ? t(c.external ? 'server.external' : 'server.lan') : ''
})
</script>

<template>
  <div class="manage-shell">
    <PageHeader :title="t('nav.manage')" mobile-only>
      <ManageTabs />
    </PageHeader>
    <div class="ee-body manage-scroll">
      <div class="manage-frame">
        <!-- 桌面左侧管理导航栏 -->
        <aside v-if="!narrow" class="manage-aside">
          <div class="ee-card nav-card">
            <div class="ee-section-label nav-heading">{{ t('manage.console') }}</div>
            <ManageTabs vertical />
          </div>
          <div v-if="session.info" class="ee-card meta-card">
            <div class="ee-section-label">{{ t('manage.serverSummary') }}</div>
            <div class="meta-name">
              <span class="ee-dot" :class="cams.connected ? 'online' : 'waiting'" />
              <span>{{ session.info.name }}</span>
            </div>
            <div class="meta-rows">
              <div class="meta-row">
                <span>{{ t('about.version') }}</span>
                <span class="ee-mono">{{ session.info.version }}</span>
              </div>
              <div v-if="via" class="meta-row">
                <span>{{ t('live.via') }}</span>
                <span>{{ via }}</span>
              </div>
              <div v-if="cams.loaded" class="meta-row">
                <span>{{ t('manage.onlineRatio') }}</span>
                <span class="ee-mono">{{ cams.onlineCount }} / {{ cams.cameras.length }}</span>
              </div>
            </div>
          </div>
        </aside>

        <!-- 右侧内容工作台 -->
        <section class="manage-main">
          <div v-if="narrow" class="tablet-tabs">
            <ManageTabs />
          </div>
          <header class="ws-head">
            <div class="ws-titles">
              <h2>{{ title }}</h2>
              <p v-if="subtitle" class="ws-sub">{{ subtitle }}</p>
            </div>
            <div v-if="$slots.actions" class="ws-actions">
              <slot name="actions" />
            </div>
          </header>
          <slot />
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.manage-shell {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.manage-scroll {
  padding-top: var(--ee-s5);
}
.manage-frame {
  display: grid;
  grid-template-columns: 236px minmax(0, 1fr);
  gap: var(--ee-s6);
  align-items: start;
  max-width: 1360px;
  margin: 0 auto;
}
.manage-aside {
  position: sticky;
  top: 0;
  display: flex;
  flex-direction: column;
  gap: var(--ee-s4);
}
.nav-card {
  padding: 14px 10px 10px;
}
.nav-heading {
  padding: 0 10px 10px;
}
.meta-card {
  padding: 14px 16px;
}
.meta-name {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 8px 0 12px;
  font-size: 14px;
  font-weight: 600;
}
.meta-rows {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 10px;
  border-top: 1px solid var(--ee-line);
}
.meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  color: var(--ee-muted);
}
.meta-row > :last-child {
  color: var(--ee-text);
  font-weight: 500;
}
.manage-main {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--ee-s4);
}
.tablet-tabs {
  display: none;
}
.ws-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--ee-s3);
}
.ws-titles {
  min-width: 0;
}
.ws-titles h2 {
  margin: 0;
  font-size: 22px;
  line-height: 30px;
  font-weight: 600;
  letter-spacing: -0.3px;
}
.ws-sub {
  margin: 2px 0 0;
  font-size: 13px;
  color: var(--ee-muted);
}
.ws-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--ee-s2);
}

@media (max-width: 899px) {
  .manage-frame {
    grid-template-columns: minmax(0, 1fr);
  }
  .tablet-tabs {
    display: flex;
  }
}
@media (max-width: 599px) {
  /* 手机端 PageHeader 已有 ManageTabs，隐藏这里避免重复 */
  .tablet-tabs {
    display: none;
  }
  .ws-titles h2 {
    font-size: 18px;
    line-height: 26px;
  }
}
</style>
