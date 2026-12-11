<script setup lang="ts">
import {
  darkTheme,
  dateZhCN,
  NConfigProvider,
  NMessageProvider,
  zhCN,
  type GlobalThemeOverrides,
} from 'naive-ui'
import { RouterView } from 'vue-router'
import InsecureBanner from '@/components/InsecureBanner.vue'

// 与渲染图（design/mockups）一致的主色
const themeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#4F8CFF',
    primaryColorHover: '#7CA8FF',
    primaryColorPressed: '#3B73E0',
    primaryColorSuppl: '#4F8CFF',
    bodyColor: '#0D0F13',
    cardColor: '#14171D',
  },
}
</script>

<template>
  <NConfigProvider
    :theme="darkTheme"
    :theme-overrides="themeOverrides"
    :locale="zhCN"
    :date-locale="dateZhCN"
  >
    <NMessageProvider>
      <InsecureBanner />
      <RouterView />
    </NMessageProvider>
  </NConfigProvider>
</template>
