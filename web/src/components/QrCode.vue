<script setup lang="ts">
import { computed } from 'vue'
import { encode } from 'uqr'

// 二维码（邀请链接、登录地址）。用 uqr 生成矩阵，画成 SVG，不需要 canvas。
const props = withDefaults(defineProps<{ value: string; size?: number }>(), { size: 200 })

const qr = computed(() => encode(props.value, { ecc: 'M', border: 2 }))
const path = computed(() => {
  const d: string[] = []
  qr.value.data.forEach((row, y) =>
    row.forEach((on, x) => {
      if (on) d.push(`M${x} ${y}h1v1h-1z`)
    }),
  )
  return d.join('')
})
</script>

<template>
  <svg
    class="qr"
    :width="size"
    :height="size"
    :viewBox="`0 0 ${qr.size} ${qr.size}`"
    shape-rendering="crispEdges"
    role="img"
    data-test="qr"
  >
    <rect :width="qr.size" :height="qr.size" fill="#fff" />
    <path :d="path" fill="#000" />
  </svg>
</template>

<style scoped>
.qr {
  display: block;
  border-radius: 4px;
}
</style>
