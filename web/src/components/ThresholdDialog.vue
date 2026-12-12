<script setup lang="ts">
import { NButton, NInputNumber, NModal, NRadio, NRadioGroup, useMessage } from 'naive-ui'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import { formatBytes } from '@/utils/format'

type StorageSettings = components['schemas']['StorageSettings']

// 修改磁盘水位阈值（docs/03 §6.2）：可用空间低于阈值时提前删除最旧的录像。默认自动（卷容量 10% 和 20 GB 中较大的）。
const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ 'update:show': [boolean]; saved: [] }>()
const { t, te } = useI18n()
const message = useMessage()

const GB = 1024 ** 3
const settings = ref<StorageSettings>()
const mode = ref<'auto' | 'custom'>('auto')
const gb = ref(5)
const busy = ref(false)
const error = ref('')

const minGb = computed(() => Math.ceil((settings.value?.minThresholdBytes ?? GB) / GB))
const maxGb = computed(() => Math.floor((settings.value?.maxThresholdBytes ?? 0) / GB))

watch(
  () => props.show,
  async (open) => {
    if (!open) return
    error.value = ''
    const { data, error: e } = await api.GET('/system/storage')
    if (e || !data) {
      error.value = errorMessage(toApiError(e), t, te)
      return
    }
    settings.value = data
    mode.value = data.thresholdBytes ? 'custom' : 'auto'
    gb.value = Math.round((data.thresholdBytes ?? data.autoThresholdBytes) / GB)
  },
)

async function save() {
  busy.value = true
  error.value = ''
  try {
    const thresholdBytes = mode.value === 'auto' ? null : Math.round(gb.value) * GB
    const { data, error: e } = await api.PUT('/system/storage', { body: { thresholdBytes } })
    if (e || !data) throw toApiError(e)
    settings.value = data
    message.success(t('common.saved'))
    emit('saved')
    emit('update:show', false)
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <NModal
    :show="show"
    preset="card"
    :title="t('system.threshold.title')"
    class="threshold-dialog"
    data-test="threshold-dialog"
    @update:show="emit('update:show', $event)"
  >
    <p class="help">{{ t('system.threshold.help') }}</p>
    <NRadioGroup v-model:value="mode" class="modes">
      <NRadio value="auto" data-test="threshold-auto">
        {{ t('system.threshold.auto', { size: settings ? formatBytes(settings.autoThresholdBytes) : '-' }) }}
      </NRadio>
      <NRadio value="custom" data-test="threshold-custom">{{ t('system.threshold.custom') }}</NRadio>
    </NRadioGroup>
    <div v-if="mode === 'custom'" class="custom">
      <NInputNumber
        v-model:value="gb"
        :min="minGb"
        :max="maxGb"
        :precision="0"
        class="gb"
        data-test="threshold-gb"
      >
        <template #suffix>GB</template>
      </NInputNumber>
      <span class="range">{{ t('system.threshold.range', { min: minGb, max: maxGb }) }}</span>
    </div>
    <p v-if="mode === 'custom' && gb < 10" class="warn">{{ t('system.threshold.lowWarn') }}</p>
    <p v-if="error" class="error" data-test="threshold-error">{{ error }}</p>
    <template #footer>
      <div class="footer">
        <NButton @click="emit('update:show', false)">{{ t('common.cancel') }}</NButton>
        <NButton type="primary" :loading="busy" data-test="threshold-save" @click="save">
          {{ t('common.save') }}
        </NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.help {
  margin: 0 0 12px;
  color: var(--ee-muted);
  font-size: 13px;
  line-height: 1.6;
}
.modes {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.custom {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 10px 0 0 24px;
}
.gb {
  width: 140px;
}
.range {
  font-size: 13px;
  color: var(--ee-muted);
}
.warn {
  margin: 10px 0 0 24px;
  font-size: 13px;
  color: var(--ee-warning);
}
.error {
  color: var(--ee-danger);
}
.footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>

<style>
.threshold-dialog {
  width: min(480px, calc(100vw - 32px));
}
</style>
