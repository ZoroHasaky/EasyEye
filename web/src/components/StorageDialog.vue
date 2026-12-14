<script setup lang="ts">
import { NButton, NInputNumber, NModal, NRadio, NRadioGroup, useMessage } from 'naive-ui'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import { formatBytes } from '@/utils/format'

type StorageSettings = components['schemas']['StorageSettings']

// 录像存储设置（docs/03 §6.2、§6.4）：录像合计最多使用的空间，以及提前删除旧录像的磁盘水位阈值。
const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ 'update:show': [boolean]; saved: [] }>()
const { t, te } = useI18n()
const message = useMessage()

const GB = 1024 ** 3
const settings = ref<StorageSettings>()
const limitMode = ref<'none' | 'custom'>('none')
const limitGb = ref(100)
const mode = ref<'auto' | 'custom'>('auto')
const gb = ref(5)
const busy = ref(false)
const error = ref('')

const minGb = computed(() => Math.ceil((settings.value?.minThresholdBytes ?? GB) / GB))
const maxGb = computed(() => Math.floor((settings.value?.maxThresholdBytes ?? 0) / GB))
const minLimitGb = computed(() => Math.ceil((settings.value?.minLimitBytes ?? GB) / GB))
const maxLimitGb = computed(() => Math.floor((settings.value?.maxLimitBytes ?? 0) / GB))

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
    limitMode.value = data.limitBytes ? 'custom' : 'none'
    limitGb.value = Math.floor((data.limitBytes ?? data.maxLimitBytes * 0.9) / GB)
    mode.value = data.thresholdBytes ? 'custom' : 'auto'
    gb.value = Math.round((data.thresholdBytes ?? data.autoThresholdBytes) / GB)
  },
)

async function save() {
  busy.value = true
  error.value = ''
  try {
    const thresholdBytes = mode.value === 'auto' ? null : Math.round(gb.value) * GB
    const limitBytes = limitMode.value === 'none' ? null : Math.round(limitGb.value) * GB
    const { data, error: e } = await api.PUT('/system/storage', {
      body: { thresholdBytes, limitBytes },
    })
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
    :title="t('system.storageSettings')"
    class="storage-dialog"
    data-test="storage-dialog"
    @update:show="emit('update:show', $event)"
  >
    <div class="sections">
      <section class="section">
        <div class="s-title">{{ t('system.limit.title') }}</div>
        <p class="help">{{ t('system.limit.help') }}</p>
        <NRadioGroup v-model:value="limitMode" class="modes">
          <NRadio value="none" data-test="limit-none">{{ t('system.limit.none') }}</NRadio>
          <NRadio value="custom" data-test="limit-custom">{{ t('system.limit.custom') }}</NRadio>
        </NRadioGroup>
        <div v-if="limitMode === 'custom'" class="custom">
          <NInputNumber
            v-model:value="limitGb"
            :min="minLimitGb"
            :max="maxLimitGb"
            :precision="0"
            class="gb"
            data-test="limit-gb"
          >
            <template #suffix>GB</template>
          </NInputNumber>
          <span class="range">{{ t('system.range', { min: minLimitGb, max: maxLimitGb }) }}</span>
        </div>
      </section>

      <section class="section">
        <div class="s-title">{{ t('system.threshold.title') }}</div>
        <p class="help">{{ t('system.threshold.help') }}</p>
        <NRadioGroup v-model:value="mode" class="modes">
          <NRadio value="auto" data-test="threshold-auto">
            {{
              t('system.threshold.auto', {
                size: settings ? formatBytes(settings.autoThresholdBytes) : '-',
              })
            }}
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
          <span class="range">{{ t('system.range', { min: minGb, max: maxGb }) }}</span>
        </div>
        <p v-if="mode === 'custom' && gb < 10" class="warn">{{ t('system.threshold.lowWarn') }}</p>
      </section>
    </div>

    <p v-if="error" class="error" data-test="storage-error">{{ error }}</p>
    <template #footer>
      <div class="footer">
        <NButton @click="emit('update:show', false)">{{ t('common.cancel') }}</NButton>
        <NButton type="primary" :loading="busy" data-test="storage-save" @click="save">
          {{ t('common.save') }}
        </NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.sections {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.section {
  padding: 14px 16px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.s-title {
  margin-bottom: 4px;
  font-size: 14px;
  font-weight: 600;
}
.help {
  margin: 0 0 12px;
  color: var(--ee-muted);
  font-size: 12px;
  line-height: 1.65;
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
  font-size: 12px;
  color: var(--ee-muted);
}
.warn {
  margin: 10px 0 0 24px;
  font-size: 12px;
  color: var(--ee-warning);
}
.error {
  margin-top: 12px;
  color: var(--ee-danger);
}
.footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>

<style>
.storage-dialog {
  width: min(540px, calc(100vw - 32px));
}
</style>
