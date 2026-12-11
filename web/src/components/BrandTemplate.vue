<script setup lang="ts">
import { NSelect } from 'naive-ui'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { components } from '@/api/schema'

type Brand = components['schemas']['Brand']

// 品牌 RTSP 地址模板（docs/03 §3.4）：选了品牌后按模板填好地址，{host} 换成输入的 IP。
const props = defineProps<{ host: string }>()
const emit = defineEmits<{ apply: [{ mainUrl: string; subUrl: string; username?: string; brand: Brand }] }>()
const { t } = useI18n()

const brands = ref<Brand[]>([])
const selected = ref<string | null>(null)
onMounted(async () => {
  const { data } = await api.GET('/brands')
  brands.value = data ?? []
})
const options = computed(() => brands.value.map((b) => ({ label: b.name, value: b.id })))
const current = computed(() => brands.value.find((b) => b.id === selected.value))

function apply(id: string) {
  selected.value = id
  const b = brands.value.find((x) => x.id === id)
  if (!b) return
  const host = props.host.trim() || 'IP'
  const fill = (tpl?: string) => (tpl ?? '').replaceAll('{host}', host)
  emit('apply', { mainUrl: fill(b.main), subUrl: fill(b.sub), username: b.username, brand: b })
}
</script>

<template>
  <div class="brand">
    <NSelect
      :value="selected"
      :options="options"
      :placeholder="t('cameras.brand.placeholder')"
      clearable
      data-test="brand"
      @update:value="(v: string | null) => (v ? apply(v) : (selected = null))"
    />
    <div v-if="current && (current.note || current.passwordHint)" class="note" data-test="brand-note">
      <div v-if="current.passwordHint">{{ current.passwordHint }}</div>
      <div v-if="current.note">{{ current.note }}</div>
    </div>
  </div>
</template>

<style scoped>
.brand {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 100%;
}
.note {
  font-size: 12px;
  color: var(--ee-text-2);
  line-height: 1.6;
}
</style>
