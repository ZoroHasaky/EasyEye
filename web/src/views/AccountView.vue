<script setup lang="ts">
import { NAlert, NButton, NCard, NForm, NFormItem, NInput, NTag, useMessage } from 'naive-ui'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import QrCode from '@/components/QrCode.vue'
import { useSessionStore } from '@/stores/session'
import { formatDateTime } from '@/utils/format'

type Session = components['schemas']['Session']

// 我的账号（docs/05 §2.5，M2-W4）：我的设备（注销其他设备）、修改密码、关于（服务器公钥指纹、登录二维码）。
const { t, te } = useI18n()
const message = useMessage()
const session = useSessionStore()

const devices = ref<Session[]>([])
async function loadDevices() {
  const { data } = await api.GET('/me/sessions')
  devices.value = data ?? []
}
onMounted(loadDevices)

async function revoke(d: Session) {
  const { error } = await api.DELETE('/me/sessions/{id}', { params: { path: { id: d.id } } })
  if (error) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  message.success(t('devices.revoked'))
  await loadDevices()
}

const current = ref('')
const next = ref('')
const confirm = ref('')
const busy = ref(false)
const pwError = ref('')
async function changePassword() {
  pwError.value = ''
  if (next.value !== confirm.value) {
    pwError.value = t('account.mismatch')
    return
  }
  busy.value = true
  try {
    const { error } = await api.PUT('/me/password', {
      body: { currentPassword: current.value, newPassword: next.value },
    })
    if (error) throw toApiError(error)
    message.success(t('account.passwordChanged'))
    current.value = next.value = confirm.value = ''
    await loadDevices()
  } catch (e) {
    pwError.value = errorMessage(toApiError(e), t, te)
  } finally {
    busy.value = false
  }
}

// 指纹：前 16 位，每 4 位一组（docs/03 §9.4）
const fingerprint = computed(() => {
  const fp = session.info?.fingerprint ?? ''
  return fp.slice(0, 16).match(/.{4}/g)?.join('-') ?? ''
})
// 登录二维码：App 扫码添加服务器（docs/05 §3.3），内容是服务器地址和完整指纹
const loginLink = computed(() => `${location.origin}/?fp=${session.info?.fingerprint ?? ''}`)
</script>

<template>
  <section class="page" data-test="account-page">
    <h1>{{ t('account.title') }}</h1>

    <NCard :title="t('devices.title')" size="small" class="card">
      <div v-for="d in devices" :key="d.id" class="row" :data-test="`device-${d.id}`">
        <div class="who">
          <div class="name">
            {{ d.deviceName || t(`devices.client.${d.client}`) }}
            <NTag size="small" :bordered="false">{{ t(`devices.client.${d.client}`) }}</NTag>
            <NTag v-if="d.current" size="small" type="success" :bordered="false">{{
              t('devices.current')
            }}</NTag>
          </div>
          <div class="muted">
            {{ t('devices.lastSeen', { time: formatDateTime(d.lastSeenAt), ip: d.ip }) }}
          </div>
        </div>
        <NButton
          v-if="!d.current"
          size="tiny"
          quaternary
          type="error"
          :data-test="`revoke-${d.id}`"
          @click="revoke(d)"
        >
          {{ t('devices.revoke') }}
        </NButton>
      </div>
    </NCard>

    <NCard :title="t('account.password')" size="small" class="card">
      <NForm
        label-placement="left"
        label-width="96"
        :show-feedback="false"
        class="form"
        @submit.prevent="changePassword"
      >
        <NFormItem :label="t('account.current')">
          <NInput
            v-model:value="current"
            type="password"
            :input-props="{ autocomplete: 'current-password' }"
            data-test="pw-current"
          />
        </NFormItem>
        <NFormItem :label="t('account.new')">
          <NInput
            v-model:value="next"
            type="password"
            :input-props="{ autocomplete: 'new-password' }"
            data-test="pw-new"
          />
        </NFormItem>
        <NFormItem :label="t('account.confirm')">
          <NInput
            v-model:value="confirm"
            type="password"
            :input-props="{ autocomplete: 'new-password' }"
            data-test="pw-confirm"
          />
        </NFormItem>
        <NFormItem label=" ">
          <NButton
            type="primary"
            attr-type="submit"
            :loading="busy"
            :disabled="!current || next.length < 8"
            data-test="pw-save"
          >
            {{ t('account.change') }}
          </NButton>
          <span class="muted inline">{{ t('account.changeHelp') }}</span>
        </NFormItem>
      </NForm>
      <NAlert v-if="pwError" type="error" :show-icon="false" data-test="pw-error">{{ pwError }}</NAlert>
    </NCard>

    <NCard :title="t('about.title')" size="small" class="card" data-test="about">
      <div class="about">
        <QrCode :value="loginLink" :size="160" />
        <dl>
          <dt>{{ t('about.server') }}</dt>
          <dd>{{ session.info?.name }}</dd>
          <dt>{{ t('about.version') }}</dt>
          <dd>{{ session.info?.version }}</dd>
          <dt>{{ t('about.fingerprint') }}</dt>
          <dd class="mono" data-test="fingerprint">{{ fingerprint }}</dd>
          <dt>{{ t('about.address') }}</dt>
          <dd class="mono">{{ loginLink.split('/?')[0] }}</dd>
        </dl>
      </div>
      <p class="muted">{{ t('about.help') }}</p>
    </NCard>
  </section>
</template>

<style scoped>
.page {
  max-width: 760px;
  margin: 0 auto;
}
h1 {
  margin: 0 0 16px;
  font-size: 22px;
}
.card {
  margin-bottom: 16px;
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--ee-border, rgba(255, 255, 255, 0.07));
}
.row:last-child {
  border-bottom: none;
}
.who {
  flex: 1;
}
.name {
  display: flex;
  align-items: center;
  gap: 8px;
}
.muted {
  color: var(--ee-text-2);
  font-size: 13px;
}
.inline {
  margin-left: 12px;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 8px;
}
.about {
  display: flex;
  gap: 20px;
  align-items: flex-start;
  flex-wrap: wrap;
}
dl {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px 16px;
  margin: 0;
}
dt {
  color: var(--ee-text-2);
}
dd {
  margin: 0;
}
.mono {
  font-family: ui-monospace, Menlo, Consolas, monospace;
}
</style>
