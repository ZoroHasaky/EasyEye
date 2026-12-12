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

// “我的”（docs/05 §2.2，样子参照 App 的“我的”）：账号和连接方式、外观主题、我的设备（注销其他设备）、修改密码、
// 关于（服务器公钥指纹、登录二维码）、退出登录。手机上没有“管理”标签，管理员从这里进管理页面。
const { t, te } = useI18n()
const router = useRouter()
const message = useMessage()
const session = useSessionStore()
const cams = useCamerasStore()

const displayName = computed(() => session.user?.displayName || session.user?.username || '')
const isAdmin = computed(() => session.user?.role === 'admin')
const via = computed(
  () => `${t(session.info?.connection.external ? 'server.external' : 'server.lan')} · ${location.host}`,
)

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
const deviceIcon = (d: Session): IconName => (d.client === 'android' ? 'smartphone' : 'computer')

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
        <div class="who">
          <span class="avatar"><AppIcon name="person" :size="24" /></span>
          <div class="ee-grow">
            <div class="display-name">{{ displayName }}</div>
            <div class="ee-muted">
              {{ session.user?.username }} · {{ t(isAdmin ? 'user.admin' : 'user.member') }}
            </div>
          </div>
        </div>
        <div class="via"><AppIcon name="sensors" :size="18" class="via-icon" />{{ via }}</div>
      </div>

      <nav v-if="isAdmin" class="ee-card manage" :aria-label="t('nav.manage')">
        <RouterLink v-for="m in manage" :key="m.name" :to="{ name: m.name }" class="menu-row">
          <AppIcon :name="m.icon" class="menu-icon" />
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
        <p class="ee-muted help">{{ t('theme.help') }}</p>
      </NCard>

      <NCard :title="t('devices.title')" size="small" class="card">
        <template #header-extra>
          <span class="ee-muted count">{{ t('devices.count', { n: devices.length }) }}</span>
        </template>
        <div v-for="d in devices" :key="d.id" class="device" :data-test="`device-${d.id}`">
          <span class="badge"><AppIcon :name="deviceIcon(d)" :size="18" /></span>
          <div class="ee-grow">
            <div class="name">
              {{ d.deviceName || t(`devices.client.${d.client}`) }}
              <NTag size="small" :bordered="false">{{ t(`devices.client.${d.client}`) }}</NTag>
              <NTag v-if="d.current" size="small" type="success" :bordered="false">{{
                t('devices.current')
              }}</NTag>
            </div>
            <div class="ee-muted sub">
              {{ t('devices.lastSeen', { time: formatDateTime(d.lastSeenAt), ip: d.ip }) }}
            </div>
          </div>
          <NButton
            v-if="!d.current"
            size="small"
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
        <NForm :show-feedback="false" class="form" @submit.prevent="changePassword">
          <NFormItem :label="t('account.current')">
            <NInput
              v-model:value="current"
              type="password"
              show-password-on="click"
              :input-props="{ autocomplete: 'current-password' }"
              data-test="pw-current"
            />
          </NFormItem>
          <NFormItem :label="t('account.new')">
            <NInput
              v-model:value="next"
              type="password"
              show-password-on="click"
              :input-props="{ autocomplete: 'new-password' }"
              data-test="pw-new"
            />
          </NFormItem>
          <NFormItem :label="t('account.confirm')">
            <NInput
              v-model:value="confirm"
              type="password"
              show-password-on="click"
              :input-props="{ autocomplete: 'new-password' }"
              data-test="pw-confirm"
            />
          </NFormItem>
          <NAlert v-if="pwError" type="error" :show-icon="false" data-test="pw-error">{{ pwError }}</NAlert>
          <div class="pw-actions">
            <NButton
              type="primary"
              attr-type="submit"
              :loading="busy"
              :disabled="!current || next.length < 8"
              data-test="pw-save"
            >
              {{ t('account.change') }}
            </NButton>
            <span class="ee-muted">{{ t('account.changeHelp') }}</span>
          </div>
        </NForm>
      </NCard>

      <NCard :title="t('about.title')" size="small" class="card" data-test="about">
        <div class="about">
          <QrCode :value="loginLink" :size="160" />
          <div class="ee-grow">
            <dl>
              <dt>{{ t('about.server') }}</dt>
              <dd>{{ session.info?.name }}</dd>
              <dt>{{ t('about.version') }}</dt>
              <dd>{{ session.info?.version }}</dd>
              <dt>{{ t('about.fingerprint') }}</dt>
              <dd class="ee-mono" data-test="fingerprint">{{ fingerprint }}</dd>
              <dt>{{ t('about.address') }}</dt>
              <dd class="ee-mono">{{ loginLink.split('/?')[0] }}</dd>
            </dl>
            <p class="ee-muted help">{{ t('about.help') }}</p>
          </div>
        </div>
      </NCard>

      <button type="button" class="ee-card logout" data-test="logout" @click="logout">
        {{ t('user.logout') }}
      </button>
    </section>
  </div>
</template>

<style scoped>
.page {
  max-width: 760px;
  display: flex;
  flex-direction: column;
  gap: var(--ee-s4);
}
.profile {
  padding: var(--ee-s4);
}
.who {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
}
.avatar {
  flex: none;
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 50%;
}
.display-name {
  font-size: var(--ee-fs-section);
  line-height: var(--ee-lh-section);
  font-weight: 600;
}
.via {
  display: flex;
  align-items: center;
  gap: var(--ee-s2);
  margin-top: var(--ee-s3);
  padding-top: var(--ee-s3);
  font-size: 13px;
  color: var(--ee-muted);
  border-top: 1px solid var(--ee-line);
}
.via-icon {
  color: var(--ee-success);
}
/* 管理页面的入口：手机上没有“管理”标签，所以只在手机上显示 */
.manage {
  display: none;
  padding: 0 var(--ee-s4);
}
.menu-row {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  min-height: 56px;
  font-size: var(--ee-fs-card);
  font-weight: 500;
  text-decoration: none;
}
.menu-row + .menu-row {
  border-top: 1px solid var(--ee-line);
}
.menu-icon {
  color: var(--ee-primary-text);
}
.help {
  margin: 10px 0 0;
  font-size: 13px;
}
.count {
  font-size: 13px;
}
.device {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  padding: 10px 0;
}
.device + .device {
  border-top: 1px solid var(--ee-line);
}
.badge {
  flex: none;
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 10px;
}
.name {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-weight: 500;
}
.sub {
  margin-top: 2px;
  font-size: 12px;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-width: 360px;
}
.pw-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  font-size: 13px;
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
  word-break: break-all;
}
.logout {
  height: 52px;
  font: inherit;
  font-size: var(--ee-fs-card);
  font-weight: 500;
  color: var(--ee-danger);
  cursor: pointer;
}
.logout:hover {
  background: var(--ee-danger-soft);
}
@media (max-width: 599px) {
  .manage {
    display: block;
  }
}
</style>
