<script setup lang="ts">
// 登录、初始化向导、邀请页：画布中间的一张卡片。窗口比卡片矮时整页滚动（用 margin: auto 居中，内容超出时顶部不会被截掉）。
// 手机上不画卡片，内容直接放在画布上，和 App 的登录页一样。
withDefaults(defineProps<{ width?: number }>(), { width: 400 })
</script>

<template>
  <main class="centered">
    <section class="ee-card centered-card" :style="{ '--w': `${width}px` }">
      <slot />
    </section>
  </main>
</template>

<style scoped>
.centered {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  padding: 24px 16px;
}
.centered-card {
  width: 100%;
  max-width: var(--w);
  margin: auto;
  padding: 28px 28px 24px;
  border-radius: var(--ee-r-xl);
}
@media (max-width: 599px) {
  .centered {
    padding: 0;
  }
  .centered-card {
    max-width: none;
    margin: 0;
    padding: 32px 16px 24px;
    background: none;
    border: 0;
    border-radius: 0;
  }
}
</style>
