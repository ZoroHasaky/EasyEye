<script setup lang="ts">
import {
  NAlert,
  NButton,
  NEmpty,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NSelect,
  NSpin,
  NTag,
} from 'naive-ui'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'

type Discovered = components['schemas']['DiscoveredCamera']
type OnvifResult = components['schemas']['OnvifProbeResult']
type OnvifStream = components['schemas']['OnvifStream']

export interface Picked {
  mainUrl: string
  subUrl: string
  username: string
  password: string
  onvifPort: number
  brand: string
  model: string
}

// 用 ONVIF 添加摄像头（docs/05 §2.5 添加向导）：局域网发现 → 输入账号密码 → 读取并选择码流。
const props = defineProps<{ discover: boolean }>()
const emit = defineEmits<{ picked: [Picked]; manual: [] }>()
const { t, te } = useI18n()

const scanning = ref(false)
const scanned = ref(false)
const found = ref<Discovered[]>([])
const host = ref('')
const port = ref<number | null>(null)
const username = ref('admin')
const password = ref('')
const reading = ref(false)
const error = ref('')
const result = ref<OnvifResult>()
const mainProfile = ref('')
const subProfile = ref('')

async function scan() {
  scanning.value = true
  error.value = ''
  try {
    const { data, error: e } = await api.POST('/onvif/discover')
    if (e || !data) throw toApiError(e)
    found.value = data
    scanned.value = true
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    scanning.value = false
  }
}
onMounted(() => props.discover && scan())

function choose(d: Discovered) {
  host.value = d.host
  port.value = d.port
  result.value = undefined
  error.value = ''
}

async function read() {
  error.value = ''
  result.value = undefined
  if (!host.value.trim()) {
    error.value = t('cameras.form.required', { field: t('cameras.onvif.host') })
    return
  }
  reading.value = true
  try {
    const { data, error: e } = await api.POST('/onvif/probe', {
      body: {
        host: host.value.trim(),
        port: port.value || undefined,
        username: username.value || undefined,
        password: password.value || undefined,
      },
    })
    if (e || !data) throw toApiError(e)
    result.value = data
    port.value = data.port
    mainProfile.value = data.main.profile
    subProfile.value = data.sub?.profile ?? ''
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    reading.value = false
  }
}

const describe = (s: OnvifStream) =>
  `${s.codec === 'H265' ? 'H.265' : 'H.264'} · ${s.width}×${s.height}${s.fps ? ` · ${s.fps} fps` : ''}`
const streamOptions = computed(() =>
  (result.value?.streams ?? []).map((s) => ({ label: describe(s), value: s.profile })),
)
const subOptions = computed(() => [
  { label: t('cameras.onvif.noSub'), value: '' },
  ...streamOptions.value.filter((o) => o.value !== mainProfile.value),
])

function use() {
  const r = result.value
  if (!r) return
  const byProfile = (p: string) => r.streams.find((s) => s.profile === p)
  const main = byProfile(mainProfile.value)
  if (!main) return
  emit('picked', {
    mainUrl: main.url,
    subUrl: (subProfile.value && byProfile(subProfile.value)?.url) || '',
    username: username.value,
    password: password.value,
    onvifPort: r.port,
    brand: r.brand ?? r.manufacturer,
    model: r.model,
  })
}
</script>

<template>
  <div class="onvif">
    <div v-if="discover" class="scan-card">
      <div class="scan-head">
        <span class="scan-title">{{ t('cameras.onvif.scanTitle') }}</span>
        <NButton size="small" :loading="scanning" data-test="scan" @click="scan">{{
          t('cameras.onvif.rescan')
        }}</NButton>
      </div>
      <div v-if="scanning" class="hint"><NSpin size="small" /> {{ t('cameras.onvif.scanning') }}</div>
      <template v-else-if="scanned">
        <NEmpty v-if="!found.length" :description="t('cameras.onvif.noneFound')" class="empty">
          <template #extra>
            <NButton size="small" text type="primary" @click="emit('manual')">{{
              t('cameras.onvif.useManual')
            }}</NButton>
          </template>
        </NEmpty>
        <ul v-else class="found" data-test="found">
          <li
            v-for="d in found"
            :key="d.host"
            :class="{ active: d.host === host }"
            :data-test="`found-${d.host}`"
            @click="choose(d)"
          >
            <span class="ip ee-mono">{{ d.host }}</span>
            <span class="name">{{ [d.name, d.model].filter((x) => x && x !== 'MODEL').join(' · ') }}</span>
            <NTag v-if="d.added" size="small" :bordered="false">{{ t('cameras.onvif.added') }}</NTag>
          </li>
        </ul>
      </template>
    </div>

    <NForm
      v-if="!discover || host"
      label-placement="left"
      label-width="96"
      :show-feedback="false"
      class="form"
      @submit.prevent
    >
      <NFormItem :label="t('cameras.onvif.host')" required>
        <div class="host">
          <NInput v-model:value="host" placeholder="192.168.1.64" data-test="onvif-host" />
          <NInputNumber
            v-model:value="port"
            :min="1"
            :max="65535"
            :show-button="false"
            :placeholder="t('cameras.onvif.portAuto')"
            class="port"
            data-test="onvif-port"
          />
        </div>
      </NFormItem>
      <NFormItem :label="t('cameras.form.username')">
        <NInput v-model:value="username" :input-props="{ autocomplete: 'off' }" data-test="onvif-username" />
      </NFormItem>
      <NFormItem :label="t('cameras.form.password')">
        <NInput
          v-model:value="password"
          type="password"
          show-password-on="click"
          :input-props="{ autocomplete: 'new-password' }"
          data-test="onvif-password"
        />
      </NFormItem>
      <NFormItem label=" ">
        <NButton :loading="reading" data-test="onvif-read" @click="read">{{
          t('cameras.onvif.read')
        }}</NButton>
      </NFormItem>

      <template v-if="result">
        <NAlert type="success" :show-icon="false" class="device" data-test="onvif-device">
          {{ [result.manufacturer, result.model].filter(Boolean).join(' ') }}
          <span class="muted">· {{ t('cameras.onvif.port', { port: result.port }) }}</span>
        </NAlert>
        <NFormItem :label="t('cameras.probe.main')">
          <NSelect v-model:value="mainProfile" :options="streamOptions" data-test="onvif-main" />
        </NFormItem>
        <NFormItem :label="t('cameras.probe.sub')">
          <NSelect v-model:value="subProfile" :options="subOptions" data-test="onvif-sub" />
        </NFormItem>
        <NFormItem label=" ">
          <NButton type="primary" data-test="onvif-use" @click="use">{{ t('cameras.onvif.use') }}</NButton>
        </NFormItem>
      </template>
    </NForm>

    <NAlert v-if="error" type="error" :show-icon="false" class="error" data-test="onvif-error">{{
      error
    }}</NAlert>
  </div>
</template>

<style scoped>
.onvif {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.scan-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.scan-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.scan-title {
  font-size: 13px;
  font-weight: 600;
}
.hint {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--ee-muted);
}
.empty {
  padding: 12px 0;
}
.found {
  list-style: none;
  margin: 0;
  padding: 0;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-sm);
  max-height: 220px;
  overflow: auto;
}
.found li {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 9px 12px;
  cursor: pointer;
}
.found li + li {
  border-top: 1px solid var(--ee-line);
}
.found li:hover,
.found li.active {
  background: var(--ee-primary-soft);
}
.ip {
  min-width: 124px;
  font-weight: 500;
}
.name {
  flex: 1;
  color: var(--ee-muted);
  font-size: 13px;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 14px 16px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.host {
  display: flex;
  gap: 8px;
  width: 100%;
}
.port {
  width: 120px;
}
.muted {
  color: var(--ee-muted);
}
</style>
