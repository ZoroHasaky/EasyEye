<script setup lang="ts">
import {
  NAlert,
  NButton,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpin,
  NStep,
  NSteps,
  NSwitch,
} from 'naive-ui'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import BrandTemplate from '@/components/BrandTemplate.vue'
import OnvifPicker, { type Picked } from '@/components/OnvifPicker.vue'
import ProbeResultView from '@/components/ProbeResult.vue'
import type { Camera, Room } from '@/stores/cameras'
import { formatBytes } from '@/utils/format'

type ProbeResult = components['schemas']['ProbeResult']
type CameraInput = components['schemas']['CameraInput']

// 添加或修改摄像头（docs/05 §2.5）：分步卡片流 + 分组设置区块。
const props = defineProps<{
  show: boolean
  /** 修改的摄像头；不传时为添加 */
  camera?: Camera
  rooms: Room[]
  /** 录像盘剩余空间，用于估算保留天数需要的空间 */
  freeBytes?: number
  /** 这台摄像头的平均码率（修改时才有） */
  bitrateKbps?: number
}>()
const emit = defineEmits<{ 'update:show': [boolean]; saved: [Camera, boolean] }>()
const { t, te } = useI18n()

const editing = computed(() => !!props.camera)
const step = ref(0)
const method = ref<'discover' | 'onvif' | 'manual'>('discover')
const onvif = ref<{ port: number; brand: string; model: string }>()
const manualHost = ref('')
const busy = ref(false)
const probing = ref(false)
const error = ref('')
const probe = ref<ProbeResult>()
const probedKey = ref('')

const mainUrl = ref('')
const subUrl = ref('')
const username = ref('')
const password = ref('')
const name = ref('')
const roomId = ref<number | string>(0)
const enabled = ref(true)
const recordEnabled = ref(true)
const retentionDays = ref(7)
const GB = 1024 ** 3
const limitGb = ref(0)
const recordAudio = ref(true)
const motionEnabled = ref(true)
const motionSensitivity = ref(5)

const SENSITIVITY = { low: 3, medium: 5, high: 8 } as const
const sensitivityLevel = computed({
  get: () => (motionSensitivity.value <= 3 ? 'low' : motionSensitivity.value >= 8 ? 'high' : 'medium'),
  set: (v: keyof typeof SENSITIVITY) => (motionSensitivity.value = SENSITIVITY[v]),
})

function reset() {
  const c = props.camera
  step.value = c ? 1 : 0
  method.value = 'discover'
  onvif.value = undefined
  manualHost.value = ''
  error.value = ''
  probe.value = undefined
  probedKey.value = ''
  mainUrl.value = c?.mainUrl ?? ''
  subUrl.value = c?.subUrl ?? ''
  username.value = c?.username ?? ''
  password.value = ''
  name.value = c?.name ?? ''
  roomId.value = c?.roomId ?? 0
  enabled.value = c?.enabled ?? true
  recordEnabled.value = c?.recordEnabled ?? true
  retentionDays.value = c?.retentionDays ?? 7
  limitGb.value = Math.round((c?.recordingsLimitBytes ?? 0) / GB)
  recordAudio.value = c?.recordAudio ?? true
  motionEnabled.value = c?.motionEnabled ?? true
  motionSensitivity.value = c?.motionSensitivity ?? 5
}
watch(
  () => props.show,
  (s) => s && reset(),
  { immediate: true },
)

const connKey = computed(() =>
  JSON.stringify([mainUrl.value.trim(), subUrl.value.trim(), username.value, password.value]),
)
const urlChanged = computed(
  () =>
    editing.value &&
    (mainUrl.value.trim() !== (props.camera?.mainUrl ?? '') ||
      subUrl.value.trim() !== (props.camera?.subUrl ?? '') ||
      username.value !== (props.camera?.username ?? '') ||
      password.value !== ''),
)
const probeStale = computed(() => !!probe.value && probedKey.value !== connKey.value)

const roomOptions = computed(() => [
  { label: t('live.noRoom'), value: 0 },
  ...props.rooms.map((r) => ({ label: r.name, value: r.id })),
])

async function runProbe(): Promise<boolean> {
  error.value = ''
  if (!mainUrl.value.trim()) {
    error.value = t('cameras.form.required', { field: t('cameras.form.mainUrl') })
    return false
  }
  probing.value = true
  try {
    const { data, error: e } = await api.POST('/cameras/probe', {
      body: {
        mainUrl: mainUrl.value.trim(),
        subUrl: subUrl.value.trim() || undefined,
        username: username.value || undefined,
        password: password.value || undefined,
        cameraId: props.camera?.id,
      },
    })
    if (e || !data) throw toApiError(e)
    probe.value = data
    probedKey.value = connKey.value
    return data.main.ok
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
    return false
  } finally {
    probing.value = false
  }
}

async function next() {
  if (await runProbe()) step.value = 2
}

function choose(m: 'discover' | 'onvif' | 'manual') {
  method.value = m
  onvif.value = undefined
  error.value = ''
  if (m === 'manual') step.value = 1
}

async function picked(p: Picked) {
  mainUrl.value = p.mainUrl
  subUrl.value = p.subUrl
  username.value = p.username
  password.value = p.password
  onvif.value = { port: p.onvifPort, brand: p.brand, model: p.model }
  step.value = 1
  await next()
}

function applyBrand(b: { mainUrl: string; subUrl: string; username?: string; brand: { id: string } }) {
  mainUrl.value = b.mainUrl
  subUrl.value = b.subUrl
  if (b.username && !username.value) username.value = b.username
  onvif.value = { port: 0, brand: b.brand.id, model: '' }
}

async function resolveRoom(): Promise<number> {
  if (typeof roomId.value === 'number') return roomId.value
  const existing = props.rooms.find((r) => r.name === roomId.value)
  if (existing) return existing.id
  const { data, error: e } = await api.POST('/rooms', { body: { name: String(roomId.value).trim() } })
  if (e || !data) throw toApiError(e)
  return data.id
}

async function submit() {
  error.value = ''
  if (!name.value.trim()) {
    error.value = t('cameras.form.required', { field: t('cameras.form.name') })
    return
  }
  if (!editing.value && !probe.value?.main.ok) {
    error.value = t('cameras.probe.required')
    return
  }
  busy.value = true
  try {
    const room = await resolveRoom()
    const body: CameraInput = {
      name: name.value.trim(),
      roomId: room,
      enabled: enabled.value,
      recordEnabled: recordEnabled.value,
      retentionDays: retentionDays.value,
      recordingsLimitBytes: Math.round(limitGb.value || 0) * GB,
      recordAudio: recordAudio.value,
      motionEnabled: motionEnabled.value,
      motionSensitivity: motionSensitivity.value,
    }
    if (!editing.value && onvif.value) {
      body.onvifPort = onvif.value.port
      body.brand = onvif.value.brand
      body.model = onvif.value.model
    }
    if (!editing.value || urlChanged.value) {
      body.mainUrl = mainUrl.value.trim()
      body.subUrl = subUrl.value.trim()
      body.username = username.value
      if (!editing.value || password.value) body.password = password.value
    }
    const res = props.camera
      ? await api.PATCH('/cameras/{id}', { params: { path: { id: props.camera.id } }, body })
      : await api.POST('/cameras', { body })
    if (res.error || !res.data) throw toApiError(res.error)
    emit('saved', res.data, !editing.value)
    emit('update:show', false)
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    busy.value = false
  }
}

const estimate = computed(() => {
  if (!props.bitrateKbps || !recordEnabled.value) return undefined
  const perDay = ((props.bitrateKbps * 1000) / 8) * 86400
  const total = perDay * retentionDays.value
  const limit = limitGb.value * GB
  if (limit > 0 && total > limit) {
    return {
      text: t('cameras.storage.limited', {
        perDay: formatBytes(perDay),
        limit: formatBytes(limit),
        days: Math.max(0, Math.floor(limit / perDay)),
      }),
      tight: true,
      limited: true,
    }
  }
  return {
    text: t('cameras.storage.estimate', {
      perDay: formatBytes(perDay),
      days: retentionDays.value,
      total: formatBytes(total),
      free: props.freeBytes === undefined ? '-' : formatBytes(props.freeBytes),
    }),
    tight: props.freeBytes !== undefined && total > props.freeBytes,
    limited: false,
  }
})

const title = computed(() => (editing.value ? t('cameras.editTitle') : t('cameras.addTitle')))
</script>

<template>
  <NModal
    :show="show"
    preset="card"
    :title="title"
    class="camera-dialog"
    :mask-closable="false"
    data-test="camera-dialog"
    @update:show="emit('update:show', $event)"
  >
    <div v-if="!editing" class="steps-box">
      <NSteps :current="step + 1" size="small">
        <NStep :title="t('cameras.steps.method')" />
        <NStep :title="t('cameras.steps.connect')" />
        <NStep :title="t('cameras.steps.settings')" />
      </NSteps>
    </div>

    <!-- 第 1 步：选择添加方式 -->
    <template v-if="!editing && step === 0">
      <NRadioGroup :value="method" class="methods" @update:value="choose">
        <NRadioButton value="discover" data-test="method-discover">{{
          t('cameras.method.discover')
        }}</NRadioButton>
        <NRadioButton value="onvif" data-test="method-onvif">{{ t('cameras.method.onvif') }}</NRadioButton>
        <NRadioButton value="manual" data-test="method-manual">{{ t('cameras.method.manual') }}</NRadioButton>
      </NRadioGroup>
      <OnvifPicker
        v-if="method !== 'manual'"
        :key="method"
        :discover="method === 'discover'"
        @picked="picked"
        @manual="choose('onvif')"
      />
    </template>

    <NForm label-placement="left" label-width="96" :show-feedback="false" class="form" @submit.prevent>
      <!-- 连接区块 -->
      <div v-if="editing || step === 1" class="block">
        <NFormItem v-if="!editing && method === 'manual'" :label="t('cameras.brand.label')">
          <div class="field">
            <NInput
              v-model:value="manualHost"
              :placeholder="t('cameras.brand.hostPlaceholder')"
              data-test="brand-host"
            />
            <BrandTemplate :host="manualHost" @apply="applyBrand" />
          </div>
        </NFormItem>
        <NFormItem :label="t('cameras.form.mainUrl')" required>
          <div class="field">
            <NInput
              v-model:value="mainUrl"
              :placeholder="t('cameras.form.mainUrlPlaceholder')"
              data-test="main-url"
            />
            <div class="help">{{ t('cameras.form.mainUrlHelp') }}</div>
          </div>
        </NFormItem>
        <NFormItem :label="t('cameras.form.subUrl')">
          <NInput
            v-model:value="subUrl"
            :placeholder="t('cameras.form.subUrlPlaceholder')"
            data-test="sub-url"
          />
        </NFormItem>
        <div class="cred-row">
          <NFormItem :label="t('cameras.form.username')">
            <NInput v-model:value="username" :input-props="{ autocomplete: 'off' }" data-test="username" />
          </NFormItem>
          <NFormItem :label="t('cameras.form.password')">
            <NInput
              v-model:value="password"
              type="password"
              show-password-on="click"
              :placeholder="camera?.hasPassword ? t('cameras.form.passwordKeep') : ''"
              :input-props="{ autocomplete: 'new-password' }"
              data-test="password"
            />
          </NFormItem>
        </div>
        <NFormItem v-if="editing" label=" ">
          <NButton :loading="probing" data-test="probe" @click="runProbe">{{
            t('cameras.probe.run')
          }}</NButton>
        </NFormItem>
      </div>

      <div v-if="probing" class="probing"><NSpin size="small" /> {{ t('cameras.probe.running') }}</div>
      <ProbeResultView
        v-else-if="probe && (editing || step === 2 || !probe.main.ok)"
        :result="probe"
        :busy="probing"
        class="probe"
        :class="{ stale: probeStale }"
        @rerun="runProbe"
      />

      <!-- 设置区块 -->
      <div v-if="editing || step === 2" class="block">
        <div class="cred-row">
          <NFormItem :label="t('cameras.form.name')" required>
            <NInput
              v-model:value="name"
              :maxlength="32"
              :placeholder="t('cameras.form.namePlaceholder')"
              data-test="name"
            />
          </NFormItem>
          <NFormItem :label="t('cameras.form.room')">
            <NSelect v-model:value="roomId" :options="roomOptions" filterable tag data-test="room" />
          </NFormItem>
        </div>
        <NFormItem v-if="editing" :label="t('cameras.form.enabled')">
          <NSwitch v-model:value="enabled" data-test="enabled" />
          <span class="help inline">{{ t('cameras.form.enabledHelp') }}</span>
        </NFormItem>
        <NFormItem :label="t('cameras.form.record')">
          <NSwitch v-model:value="recordEnabled" data-test="record" />
          <span class="inline">{{ t('cameras.form.retention') }}</span>
          <NInputNumber
            v-model:value="retentionDays"
            :min="1"
            :max="365"
            :precision="0"
            class="days"
            data-test="retention"
          >
            <template #suffix>{{ t('cameras.form.days', { n: '' }).trim() }}</template>
          </NInputNumber>
        </NFormItem>
        <NFormItem :label="t('cameras.form.limit')">
          <div class="field">
            <NInputNumber
              v-model:value="limitGb"
              :min="0"
              :max="1048576"
              :precision="0"
              :placeholder="t('cameras.form.noLimit')"
              class="days"
              data-test="recordings-limit"
            >
              <template #suffix>GB</template>
            </NInputNumber>
            <div class="help">{{ t('cameras.form.limitHelp') }}</div>
          </div>
        </NFormItem>
        <NFormItem :label="t('cameras.form.recordAudio')">
          <div class="field">
            <NSwitch v-model:value="recordAudio" data-test="record-audio" />
            <div class="help">{{ t('cameras.form.recordAudioHelp') }}</div>
          </div>
        </NFormItem>
        <NFormItem :label="t('cameras.form.motion')">
          <div class="field">
            <div class="row">
              <NSwitch v-model:value="motionEnabled" data-test="motion" />
              <span class="inline">{{ t('cameras.form.sensitivity') }}</span>
              <NRadioGroup v-model:value="sensitivityLevel" size="small" :disabled="!motionEnabled">
                <NRadioButton value="low">{{ t('cameras.form.low') }}</NRadioButton>
                <NRadioButton value="medium">{{ t('cameras.form.medium') }}</NRadioButton>
                <NRadioButton value="high">{{ t('cameras.form.high') }}</NRadioButton>
              </NRadioGroup>
            </div>
            <div class="help">{{ t('cameras.form.motionHelp') }}</div>
          </div>
        </NFormItem>
        <NAlert
          v-if="estimate"
          :type="estimate.tight ? 'warning' : 'info'"
          :show-icon="false"
          class="estimate"
        >
          {{ estimate.text }}
          <template v-if="estimate.tight && !estimate.limited">{{ t('cameras.storage.tight') }}</template>
        </NAlert>
      </div>
    </NForm>

    <NAlert v-if="error" type="error" :show-icon="false" class="error" data-test="error">{{ error }}</NAlert>

    <template #footer>
      <div class="footer">
        <NButton @click="emit('update:show', false)">{{ t('common.cancel') }}</NButton>
        <template v-if="!editing && step === 0" />
        <template v-else-if="!editing && step === 1">
          <NButton data-test="prev" @click="step = 0">{{ t('common.back') }}</NButton>
          <NButton type="primary" :loading="probing" data-test="next" @click="next">
            {{ t('cameras.probe.run') }}
          </NButton>
        </template>
        <template v-else-if="!editing">
          <NButton data-test="prev" @click="step = 1">{{ t('common.back') }}</NButton>
          <NButton type="primary" :loading="busy" data-test="submit" @click="submit">
            {{ t('cameras.done') }}
          </NButton>
        </template>
        <NButton v-else type="primary" :loading="busy" data-test="submit" @click="submit">
          {{ t('cameras.saveChanges') }}
        </NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.steps-box {
  margin-bottom: 18px;
  padding: 12px 14px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.methods {
  margin-bottom: 16px;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.block {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 14px 16px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.cred-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.field {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  width: 100%;
}
.field > :deep(.n-input) {
  align-self: stretch;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
.help {
  font-size: 12px;
  color: var(--ee-muted);
}
.inline {
  margin-left: 12px;
  margin-right: 8px;
}
.days {
  width: 124px;
}
.probing {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  color: var(--ee-muted);
  background: var(--ee-field);
  border-radius: var(--ee-r-md);
}
.probe.stale {
  opacity: 0.5;
}
.error {
  margin-top: 14px;
}
.footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
@media (max-width: 640px) {
  .cred-row {
    grid-template-columns: 1fr;
  }
}
</style>

<style>
.camera-dialog {
  width: min(760px, calc(100vw - 32px));
}
</style>
