<script setup lang="ts">
import { NEmpty } from 'naive-ui'

// 实时预览。M1-W2 加入摄像头宫格；目前还没有摄像头接口，只显示空状态。
</script>

<template>
  <section class="empty">
    <NEmpty :description="$t('live.empty')" size="large" data-test="empty">
      <template #extra>
        <span class="help">{{ $t('live.emptyHelp') }}</span>
      </template>
    </NEmpty>
  </section>
</template>

<style scoped>
.empty {
  min-height: 60vh;
  display: grid;
  place-items: center;
}
.help {
  color: var(--ee-text-2);
}
</style>
