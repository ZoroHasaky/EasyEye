<script setup lang="ts">
import AppIcon from './AppIcon.vue'
import type { IconName } from '@/icons/material'

// 圆形图标按钮。label 是这个按钮的名称：鼠标悬停时显示，读屏软件也读它。
withDefaults(
  defineProps<{
    icon: IconName
    label: string
    /** outline：卡片底色加描边；plain：灰底；primary：填充主色；overlay：压在画面上的半透明深色 */
    variant?: 'outline' | 'plain' | 'primary' | 'overlay'
    /** 直径 */
    size?: number
    iconSize?: number
    /** 开关类按钮（例如声音）处于打开状态 */
    active?: boolean
  }>(),
  { variant: 'outline', size: 36, iconSize: 18, active: undefined },
)
</script>

<template>
  <button
    type="button"
    class="round-btn"
    :class="[variant, { active }]"
    :style="{ width: `${size}px`, height: `${size}px` }"
    :title="label"
    :aria-label="label"
    :aria-pressed="active"
  >
    <AppIcon :name="icon" :size="iconSize" />
  </button>
</template>

<style scoped>
.round-btn {
  flex: none;
  display: inline-grid;
  place-items: center;
  padding: 0;
  color: var(--ee-text);
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: 50%;
  cursor: pointer;
}
.round-btn:hover {
  border-color: var(--ee-line-strong);
}
.round-btn.active {
  color: var(--ee-primary-text);
  border-color: var(--ee-primary);
}
.round-btn.plain {
  background: var(--ee-field);
  border-color: transparent;
}
.round-btn.plain:hover {
  background: var(--ee-line);
}
.round-btn.primary {
  color: var(--ee-on-primary);
  background: var(--ee-primary);
  border-color: transparent;
}
.round-btn.primary:hover {
  background: var(--ee-primary-hover);
}
.round-btn.overlay {
  color: #fff;
  background: var(--ee-player-pill);
  border-color: var(--ee-player-border-subtle);
}
.round-btn.overlay:hover {
  background: rgb(0 0 0 / 80%);
}
.round-btn:disabled {
  color: var(--ee-muted);
  opacity: 0.45;
  cursor: default;
}
.round-btn.primary:disabled {
  color: var(--ee-on-primary);
  background: var(--ee-primary);
}
</style>
