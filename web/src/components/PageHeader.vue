<script setup lang="ts">
import ServerPill from './ServerPill.vue'

// 移动端与独立页头：在桌面端外壳已有顶部指挥栏，这里按需呈现轻量上下文工具条；
// 手机端作为页面顶部标题栏，并显示服务器胶囊（compact 时隐藏以便给右侧操作腾出空间）。
defineProps<{
  title: string
  /** 手机上不显示服务器名称：右侧放了别的东西，放不下 */
  compact?: boolean
  /** 桌面端隐藏此标题栏（仅在手机端显示） */
  mobileOnly?: boolean
}>()
</script>

<template>
  <header class="page-head" :class="{ compact, 'mobile-only': mobileOnly }">
    <h1>{{ title }}</h1>
    <div v-if="$slots.default" class="lead"><slot /></div>
    <span class="ee-grow" />
    <slot name="actions" />
    <ServerPill class="server" />
  </header>
</template>

<style scoped>
.page-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  min-height: 56px;
  padding: 0 var(--ee-s6);
}
.page-head.mobile-only {
  display: none;
}
h1 {
  margin: 0 var(--ee-s2) 0 0;
  font-size: 20px;
  line-height: 28px;
  font-weight: 600;
  letter-spacing: -0.25px;
  white-space: nowrap;
}
.lead {
  display: flex;
  align-items: center;
  gap: var(--ee-s2);
  min-width: 0;
}
/* 桌面端外壳顶部栏已有服务器状态胶囊，不重复展示 */
.server {
  display: none;
}
@media (max-width: 599px) {
  .page-head,
  .page-head.mobile-only {
    display: flex;
    flex-wrap: wrap;
    row-gap: 0;
    min-height: 56px;
    padding: 0 var(--ee-s4);
    background: var(--ee-surface);
    border-bottom: 1px solid var(--ee-line);
  }
  h1 {
    font-size: 20px;
    line-height: 56px;
  }
  .lead {
    order: 1;
    flex-basis: 100%;
    padding-bottom: 10px;
  }
  .server {
    display: inline-flex;
  }
  .compact .server {
    display: none;
  }
}
</style>
