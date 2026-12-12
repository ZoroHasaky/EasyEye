<script setup lang="ts">
import { NAlert, NButton, NCard, NForm, NFormItem, NInput, NTag, useMessage } from 'naive-ui'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import PageHeader from '@/components/PageHeader.vue'
import QrCode from '@/components/QrCode.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import type { IconName } from '@/icons/material'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { THEME_MODES, useTheme } from '@/theme/mode'
import { formatDateTime } from '@/utils/format'

type Session = components['schemas']['Session']

// “我的”（docs/05 §2.2）：账号和退出登录、外观主题、我的设备（注销其他设备）、修改密码、
// 关于（服务器公钥指纹、登录二维码）。手机上没有“管理”标签，管理员从这里进管理页面。
const { t, te } = useI18n()
const router = useRouter()
const message = useMessage()
const session = useSessionStore()
const cams = useCamerasStore()

const displayName = computed(() => session.user?.displayName || session.user?.username || '')
const initial = computed(() => [...displayName.value][0]?.toUpperCase() ?? '')
const isAdmin = computed(() => session.user?.role === 'admin')

async function logout() {
  cams.disconnect()
  await session.logout()
  message.success(t('user.loggedOut'))
  await router.replace({ name: 'login' })
}

const { mode, setMode } = useTheme()
const themeOptions = computed(() =>
  THEME_MODES.map((m) => ({ value: m, label: t(`theme.${m}`), test: `theme-${m}` })),
)

const manage = computed<{ name: string; icon: IconName; label: string; alert: boolean }[]>(() => [
  { name: 'cameras', icon: 'videocam', label: t('nav.cameras'), alert: false },
  { name: 'members', icon: 'group', label: t('nav.members'), alert: false },
  { name: 'system', icon: 'storage', label: t('nav.system'), alert: !!cams.alert },
])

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
  <PageHeader :title="t('nav.me')" />
  <div class="ee-body">
    <section class="page" data-test="account-page">
      <div class="ee-card profile">
        <span class="avatar">{{ initial }}</span>
        <div class="who">
          <div class="display-name">{{ displayName }}</div>
          <div class="muted">
            {{ session.user?.username }} · {{ t(isAdmin ? 'user.admin' : 'user.member') }}
          </div>
        </div>
        <NButton data-test="logout" @click="logout">{{ t('user.logout') }}</NButton>
      </div>

      <nav v-if="isAdmin" class="ee-card manage" :aria-label="t('nav.manage')">
        <RouterLink v-for="m in manage" :key="m.name" :to="{ name: m.name }" class="manage-row">
          <span class="badge"><AppIcon :name="m.icon" :size="18" /></span>
          <span class="ee-grow">{{ m.label }}</span>
          <span v-if="m.alert" class="ee-dot waiting" />
          <AppIcon name="chevron_right" :size="18" class="ee-muted" />
        </RouterLink>
      </nav>

      <NCard :title="t('theme.title')" size="small" class="card">
        <SegmentedControl
          :options="themeOptions"
          :model-value="mode"
          :label="t('theme.title')"
          @update:model-value="setMode"
        />
        <p class="muted help">{{ t('theme.help') }}</p>
      </NCard>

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
  </div>
</template>

<style scoped>
.page {
  max-width: 760px;
}
.card,
.profile,
.manage {
  margin-bottom: 16px;
}
.profile {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  padding: var(--ee-s4);
}
.avatar {
  flex: none;
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  font-size: var(--ee-fs-section);
  font-weight: 600;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 50%;
}
.display-name {
  font-size: var(--ee-fs-card);
  line-height: var(--ee-lh-card);
  font-weight: 600;
}
/* 管理页面的入口：手机上没有“管理”标签，所以只在手机上显示 */
.manage {
  display: none;
  padding: var(--ee-s1) var(--ee-s4);
}
.manage-row {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  min-height: 52px;
  font-weight: 500;
  text-decoration: none;
}
.manage-row + .manage-row {
  border-top: 1px solid var(--ee-line);
}
.badge {
  flex: none;
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 9px;
}
.help {
  margin: 10px 0 0;
}
@media (max-width: 599px) {
  .manage {
    display: block;
  }
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--ee-line);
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
  color: var(--ee-muted);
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
  color: var(--ee-muted);
}
dd {
  margin: 0;
}
.mono {
  font-family: var(--ee-mono);
}
</style>
