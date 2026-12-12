<script setup lang="ts" generic="T extends string | number">
// 分段控件：几个互斥的选项。选中的一格是卡片底色加描边，文字用主色。
// 选项的内容默认是 label，也可以用默认插槽自己画（例如宫格布局的小图）。
defineProps<{
  options: readonly { value: T; label?: string; title?: string; test?: string }[]
  modelValue: T
  /** 整组的名称，给读屏软件 */
  label?: string
  /** 撑满宽度，各格等宽 */
  block?: boolean
}>()
defineEmits<{ 'update:modelValue': [T] }>()
</script>

<template>
  <div class="segmented" :class="{ block }" role="group" :aria-label="label">
    <button
      v-for="o in options"
      :key="o.value"
      type="button"
      :class="{ on: o.value === modelValue }"
      :aria-pressed="o.value === modelValue"
      :title="o.title"
      :aria-label="o.label ? undefined : o.title"
      :data-test="o.test"
      @click="$emit('update:modelValue', o.value)"
    >
      <slot :option="o">{{ o.label }}</slot>
    </button>
  </div>
</template>

<style scoped>
.segmented {
  flex: none;
  display: inline-flex;
  gap: 3px;
  padding: 3px;
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.segmented.block {
  display: flex;
}
.segmented.block button {
  flex: 1;
}
button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-width: 34px;
  height: 30px;
  padding: 0 11px;
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--ee-muted);
  white-space: nowrap;
  background: none;
  border: 1px solid transparent;
  border-radius: 9px;
  cursor: pointer;
}
button:hover {
  color: var(--ee-text);
}
button.on {
  font-weight: 600;
  color: var(--ee-primary-text);
  background: var(--ee-surface);
  border-color: var(--ee-line-strong);
}
</style>
