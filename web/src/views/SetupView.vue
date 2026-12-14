<script setup lang="ts">
import {
  NAlert,
  NButton,
  NForm,
  NFormItem,
  NInput,
  NSelect,
  NSpin,
  NStep,
  NSteps,
  useMessage,
} from 'naive-ui'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api, toApiError, type ApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import BrandHeader from '@/components/BrandHeader.vue'
import CenteredCard from '@/components/CenteredCard.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useSessionStore } from '@/stores/session'
import { formatBytes } from '@/utils/format'

// 初始化向导（docs/04 §3）：初始化码 → 管理员账号 → 家庭时区与录像目录。完成后自动登录。
const { t, te } = useI18n()
const router = useRouter()
const message = useMessage()
const session = useSessionStore()

const LOW_SPACE_BYTES = 50 * 1024 ** 3
const USERNAME = /^[a-z0-9][a-z0-9._-]{2,31}$/

const status = ref<components['schemas']['SetupStatus']>()
const loadError = ref('')
const step = ref(1)
const busy = ref(false)
const errors = ref<Record<number, string>>({})
const locked = ref(false)

const code = ref('')
const username = ref('')
const displayName = ref('')
const password = ref('')
const confirm = ref('')
const serverName = ref('')
const timezone = ref('')

const normalizedCode = computed(() => code.value.toUpperCase().replace(/[^0-9A-Z]/g, ''))
const normalizedUsername = computed(() => username.value.trim().toLowerCase())

const timezones = computed(() => {
  const list = Intl.supportedValuesOf('timeZone')
  if (timezone.value && !list.includes(timezone.value)) list.unshift(timezone.value)
  return list.map((z) => ({ label: z, value: z }))
})

const storage = computed(() => status.value?.storage)
const lowSpace = computed(() => !!storage.value && storage.value.freeBytes < LOW_SPACE_BYTES)

async function loadStatus() {
  loadError.value = ''
  try {
    const { data, error } = await api.GET('/setup/status')
    if (error || !data) throw toApiError(error)
    if (!data.setupRequired) {
      await session.loadInfo()
      await router.replace({ name: 'login' })
      return
    }
    status.value = data
    locked.value = !!data.codeLocked
    if (locked.value) errors.value[1] = t('errors.setup_code_locked')
    timezone.value ||= data.defaultTimezone ?? ''
  } catch (e) {
    loadError.value = errorMessage(toApiError(e), t, te)
  }
}

onMounted(loadStatus)

function validate(n: number): string {
  if (n === 1 && normalizedCode.value.length !== 8) return t('setup.code.required')
  if (n === 2) {
    if (!USERNAME.test(normalizedUsername.value)) return t('errors.invalid_username')
    if ([...password.value].length < 8) return t('errors.weak_password.too_short')
    if (password.value.toLowerCase() === normalizedUsername.value)
      return t('errors.weak_password.same_as_username')
    if (password.value !== confirm.value) return t('setup.admin.mismatch')
  }
  if (n === 3 && !timezone.value) return t('errors.timezone')
  return ''
}

function next() {
  const err = validate(step.value)
  errors.value[step.value] = err
  if (!err) step.value++
}

// 服务端返回的错误放回对应的步骤显示
function stepOf(e: ApiError): number {
  switch (e.code) {
    case 'setup_code_invalid':
    case 'setup_code_locked':
      return 1
    case 'invalid_username':
    case 'weak_password':
      return 2
    default:
      return 3
  }
}

async function submit() {
  const err = validate(3)
  errors.value[3] = err
  if (err) return
  busy.value = true
  try {
    await session.setup({
      setupCode: normalizedCode.value,
      username: normalizedUsername.value,
      displayName: displayName.value.trim() || undefined,
      password: password.value,
      serverName: serverName.value.trim() || undefined,
      timezone: timezone.value,
    })
  } catch (e) {
    const apiErr = toApiError(e)
    if (apiErr.code === 'already_setup') {
      await router.replace({ name: 'login' })
      return
    }
    if (apiErr.code === 'setup_code_locked') locked.value = true
    const n = stepOf(apiErr)
    errors.value[n] = errorMessage(apiErr, t, te)
    step.value = n
    return
  } finally {
    busy.value = false
  }
  message.success(t('setup.done'))
  try {
    await session.login(normalizedUsername.value, password.value, false)
    await router.replace({ name: 'live' })
  } catch {
    await router.replace({ name: 'login' })
  }
}
</script>

<template>
  <CenteredCard :width="500">
    <BrandHeader :title="t('setup.title')" :subtitle="t('setup.subtitle')" />
    <template v-if="loadError">
      <NAlert type="error" class="alert" data-test="load-error">{{ loadError }}</NAlert>
      <div class="actions">
        <NButton @click="loadStatus">{{ t('common.retry') }}</NButton>
      </div>
    </template>
    <div v-else-if="!status" class="loading"><NSpin /></div>
    <template v-else>
      <NSteps :current="step" size="small" class="steps">
        <NStep :title="t('setup.steps.code')" />
        <NStep :title="t('setup.steps.admin')" />
        <NStep :title="t('setup.steps.home')" />
      </NSteps>
      <NAlert v-if="errors[step]" type="error" class="alert" data-test="error">{{ errors[step] }}</NAlert>

      <NForm v-show="step === 1" @submit.prevent="next">
        <NFormItem :label="t('setup.code.label')" :show-feedback="false" class="item">
          <NInput
            v-model:value="code"
            size="large"
            :placeholder="t('setup.code.placeholder')"
            :maxlength="9"
            :disabled="locked"
            :input-props="{
              autocomplete: 'one-time-code',
              autocapitalize: 'characters',
              spellcheck: false,
            }"
            class="code"
            data-test="code"
          />
        </NFormItem>
        <div class="help">
          <p>{{ t('setup.code.help') }}</p>
          <code>docker exec easyeye easyeye setup-code</code>
        </div>
        <div class="actions">
          <NButton type="primary" size="large" attr-type="submit" :disabled="locked" data-test="next">{{
            t('common.next')
          }}</NButton>
        </div>
      </NForm>

      <NForm v-show="step === 2" @submit.prevent="next">
        <div class="grid-2">
          <NFormItem
            :label="t('setup.admin.username')"
            :feedback="t('setup.admin.usernameHelp')"
            class="item"
          >
            <NInput
              v-model:value="username"
              :input-props="{ autocomplete: 'username', autocapitalize: 'off', spellcheck: false }"
              data-test="username"
            />
          </NFormItem>
          <NFormItem :label="t('setup.admin.displayName')" :show-feedback="false" class="item">
            <NInput
              v-model:value="displayName"
              :placeholder="t('setup.admin.displayNamePlaceholder')"
              :maxlength="32"
              data-test="display-name"
            />
          </NFormItem>
        </div>
        <NFormItem :label="t('setup.admin.password')" :feedback="t('setup.admin.passwordHelp')" class="item">
          <NInput
            v-model:value="password"
            type="password"
            show-password-on="click"
            :input-props="{ autocomplete: 'new-password' }"
            data-test="password"
          />
        </NFormItem>
        <NFormItem :label="t('setup.admin.confirm')" :show-feedback="false" class="item">
          <NInput
            v-model:value="confirm"
            type="password"
            show-password-on="click"
            :input-props="{ autocomplete: 'new-password' }"
            data-test="confirm"
          />
        </NFormItem>
        <div class="actions">
          <NButton @click="step = 1">{{ t('common.back') }}</NButton>
          <NButton type="primary" attr-type="submit" data-test="next">{{ t('common.next') }}</NButton>
        </div>
      </NForm>

      <NForm v-show="step === 3" @submit.prevent="submit">
        <NFormItem
          :label="t('setup.home.serverName')"
          :feedback="t('setup.home.serverNameHelp')"
          class="item"
        >
          <NInput
            v-model:value="serverName"
            :placeholder="t('setup.home.serverNamePlaceholder')"
            :maxlength="32"
            data-test="server-name"
          />
        </NFormItem>
        <NFormItem :label="t('setup.home.timezone')" :feedback="t('setup.home.timezoneHelp')" class="item">
          <NSelect v-model:value="timezone" :options="timezones" filterable data-test="timezone" />
        </NFormItem>
        <NFormItem :label="t('setup.home.recordings')" :show-feedback="false" class="item">
          <div class="recordings">
            <div class="rec-head">
              <AppIcon name="storage" :size="18" class="rec-icon" />
              <code class="dir-code" data-test="recordings-dir">{{ status.recordingsDir }}</code>
            </div>
            <div v-if="storage" class="capacity" data-test="capacity">
              {{
                t('setup.home.capacity', {
                  total: formatBytes(storage.totalBytes),
                  free: formatBytes(storage.freeBytes),
                })
              }}
            </div>
            <div v-else class="capacity ee-muted">{{ t('setup.home.capacityUnknown') }}</div>
            <p class="rec-help">{{ t('setup.home.recordingsHelp') }}</p>
          </div>
        </NFormItem>
        <NAlert v-if="lowSpace" type="warning" class="alert" data-test="low-space">{{
          t('setup.home.lowSpace')
        }}</NAlert>
        <div class="actions">
          <NButton @click="step = 2">{{ t('common.back') }}</NButton>
          <NButton type="primary" attr-type="submit" :loading="busy" data-test="submit">{{
            t('setup.submit')
          }}</NButton>
        </div>
      </NForm>
    </template>
  </CenteredCard>
</template>

<style scoped>
.loading {
  display: flex;
  justify-content: center;
  padding: 28px;
}
.steps {
  margin-bottom: 22px;
}
.alert {
  margin-bottom: 16px;
}
.item {
  margin-bottom: 10px;
}
.grid-2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.code :deep(input) {
  font-family: var(--ee-mono);
  font-size: 16px;
  font-weight: 600;
  letter-spacing: 0.16em;
  text-transform: uppercase;
}
.help {
  margin: 8px 0 20px;
  padding: 12px 14px;
  color: var(--ee-muted);
  font-size: 12px;
  line-height: 1.65;
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.help p {
  margin: 0 0 6px;
}
.help code {
  display: block;
  padding: 6px 8px;
  font-family: var(--ee-mono);
  font-size: 12px;
  word-break: break-all;
  color: var(--ee-text);
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-sm);
}
.recordings {
  width: 100%;
  padding: 12px 14px;
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.rec-head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rec-icon {
  color: var(--ee-primary-text);
}
.dir-code {
  font-family: var(--ee-mono);
  font-size: 13px;
  font-weight: 600;
  word-break: break-all;
  color: var(--ee-text);
}
.capacity {
  margin-top: 6px;
  font-size: 13px;
  font-weight: 500;
}
.rec-help {
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ee-muted);
}
.actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 12px;
}
@media (max-width: 599px) {
  .grid-2 {
    grid-template-columns: 1fr;
    gap: 0;
  }
}
</style>
