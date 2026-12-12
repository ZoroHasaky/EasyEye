<script setup lang="ts">
import ServerPill from './ServerPill.vue'

// 页面标题栏：标题、紧跟标题的筛选或标签（默认插槽）、右侧的操作（actions 插槽）、服务器名称。
// 手机上默认插槽的内容换到第二行。
defineProps<{
  title: string
  /** 手机上不显示服务器名称：右侧放了别的东西，放不下 */
  compact?: boolean
}>()
</script>

<template>
  <header class="page-head" :class="{ compact }">
    <h1>{{ title }}</h1>
    <div v-if="$slots.default" class="lead"><slot /></div>
    <span class="ee-grow" />
    <slot name="actions" />
    <span v-if="$slots.actions" class="ee-sep" />
    <ServerPill class="server" />
  </header>
</template>

<style scoped>
/* 根元素的类名不要和页面里的类名重复：页面的 scoped 样式也会作用到子组件的根元素上 */
.page-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  min-height: 72px;
  padding: 0 var(--ee-s6);
}
h1 {
  margin: 0 var(--ee-s2) 0 0;
  font-size: var(--ee-fs-title);
  line-height: var(--ee-lh-title);
  font-weight: 600;
  letter-spacing: -0.3px;
  white-space: nowrap;
}
.lead {
  display: flex;
  align-items: center;
  gap: var(--ee-s2);
  min-width: 0;
}
@media (max-width: 599px) {
  .page-head {
    flex-wrap: wrap;
    row-gap: 0;
    min-height: 64px;
    padding: 0 var(--ee-s4);
  }
  h1 {
    line-height: 64px;
  }
  .lead {
    order: 1;
    flex-basis: 100%;
    padding-bottom: var(--ee-s3);
  }
  .ee-sep,
  .compact .server {
    display: none;
  }
}
</style>
