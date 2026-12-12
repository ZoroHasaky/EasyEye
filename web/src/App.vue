<script setup lang="ts">
import {
  darkTheme,
  dateZhCN,
  lightTheme,
  NConfigProvider,
  NDialogProvider,
  NMessageProvider,
  zhCN,
} from 'naive-ui'
import { computed } from 'vue'
import { RouterView } from 'vue-router'
import InsecureBanner from '@/components/InsecureBanner.vue'
import { useTheme } from '@/theme/mode'
import { naiveOverrides } from '@/theme/naive'

// 浅色 / 深色跟着 theme/mode.ts 走；Naive UI 的颜色、圆角从同一套设计变量生成（theme/naive.ts）
const { resolved } = useTheme()
const theme = computed(() => (resolved.value === 'dark' ? darkTheme : lightTheme))
const themeOverrides = computed(() => naiveOverrides(resolved.value))
</script>

<template>
  <NConfigProvider
    class="app"
    :theme="theme"
    :theme-overrides="themeOverrides"
    :locale="zhCN"
    :date-locale="dateZhCN"
  >
    <NMessageProvider>
      <NDialogProvider>
        <InsecureBanner />
        <RouterView />
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>

<style scoped>
/* 整个应用占满窗口：顶部是可能出现的安全警告，下面是页面。页面各自处理滚动 */
.app {
  height: 100%;
  display: flex;
  flex-direction: column;
}
</style>
