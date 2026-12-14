<script setup lang="ts">
import { NAlert, NButton, NForm, NFormItem, NInput, NTag, useMessage } from 'naive-ui'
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

// “我的”（重构布局）：
// 桌面端为居中双栏个人中心（左栏：身份卡、外观主题、服务器配对二维码；右栏：登录设备列表、修改密码）；
// 手机端单列纵向排布，并在顶部保留管理员快捷管理入口。
const { t, te } = useI18n()
const router = useRouter()
const message = useMessage()
const session = useSessionStore()
const cams = useCamerasStore()

const displayName = computed(() => session.user?.displayName || session.user?.username || '')
const initial = computed(() => [...displayName.value][0]?.toUpperCase() ?? '')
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

const fingerprint = computed(() => {
  const fp = session.info?.fingerprint ?? ''
  return fp.slice(0, 16).match(/.{4}/g)?.join('-') ?? ''
})
const loginLink = computed(() => `${location.origin}/?fp=${session.info?.fingerprint ?? ''}`)
</script>

<template>
  <PageHeader :title="t('nav.me')" mobile-only />
  <div class="ee-body">
    <section class="hub" data-test="account-page">
      <!-- 左栏：身份卡 + 主题 + 服务器配对二维码 -->
      <div class="col-left">
        <div class="ee-card profile">
          <div class="profile-hero">
            <span class="avatar">
              <span v-if="initial">{{ initial }}</span>
              <AppIcon v-else name="person" :size="24" />
            </span>
            <div class="who">
              <div class="display-name">{{ displayName }}</div>
              <div class="user-sub">
                <span class="ee-mono">{{ session.user?.username }}</span>
                <NTag size="small" :type="isAdmin ? 'info' : 'default'" :bordered="false">
                  {{ t(isAdmin ? 'user.admin' : 'user.member') }}
                </NTag>
              </div>
            </div>
          </div>
          <div class="via">
            <AppIcon name="sensors" :size="17" class="via-icon" />
            <span class="ee-mono via-text">{{ via }}</span>
          </div>
          <div class="profile-foot">
            <button type="button" class="logout-btn" data-test="logout" @click="logout">
              <AppIcon name="logout" :size="17" />
              <span>{{ t('user.logout') }}</span>
            </button>
          </div>
        </div>

        <!-- 手机端管理员快捷管理入口 -->
        <nav v-if="isAdmin" class="ee-card manage" :aria-label="t('nav.manage')">
          <RouterLink v-for="m in manage" :key="m.name" :to="{ name: m.name }" class="menu-row">
            <span class="menu-badge"><AppIcon :name="m.icon" :size="18" /></span>
            <span class="ee-grow">{{ m.label }}</span>
            <span v-if="m.alert" class="ee-dot waiting" />
            <AppIcon name="chevron_right" :size="18" class="ee-muted" />
          </RouterLink>
        </nav>

        <!-- 外观主题 -->
        <div class="ee-card section-card">
          <div class="sc-head">
            <h3>{{ t('theme.title') }}</h3>
          </div>
          <div class="sc-body">
            <SegmentedControl
              :options="themeOptions"
              :model-value="mode"
              :label="t('theme.title')"
              block
              @update:model-value="setMode"
            />
            <p class="ee-muted help">{{ t('theme.help') }}</p>
          </div>
        </div>

        <!-- 关于与 App 扫码登录 -->
        <div class="ee-card section-card" data-test="about">
          <div class="sc-head">
            <h3>{{ t('about.title') }}</h3>
          </div>
          <div class="sc-body about-body">
            <div class="qr-mat">
              <QrCode :value="loginLink" :size="148" />
            </div>
            <dl class="about-dl">
              <div>
                <dt>{{ t('about.server') }}</dt>
                <dd>{{ session.info?.name }}</dd>
              </div>
              <div>
                <dt>{{ t('about.version') }}</dt>
                <dd class="ee-mono">{{ session.info?.version }}</dd>
              </div>
              <div>
                <dt>{{ t('about.fingerprint') }}</dt>
                <dd class="ee-mono" data-test="fingerprint">{{ fingerprint }}</dd>
              </div>
              <div>
                <dt>{{ t('about.address') }}</dt>
                <dd class="ee-mono">{{ loginLink.split('/?')[0] }}</dd>
              </div>
            </dl>
            <p class="ee-muted help">{{ t('about.help') }}</p>
          </div>
        </div>
      </div>

      <!-- 右栏：登录设备 + 修改密码 -->
      <div class="col-right">
        <div class="ee-card section-card">
          <div class="sc-head">
            <h3>{{ t('devices.title') }}</h3>
            <span class="count-pill ee-tabular">{{ t('devices.count', { n: devices.length }) }}</span>
          </div>
          <div class="device-list">
            <div v-for="d in devices" :key="d.id" class="device" :data-test="`device-${d.id}`">
              <span class="badge"><AppIcon :name="deviceIcon(d)" :size="18" /></span>
              <div class="ee-grow dev-info">
                <div class="name">
                  <span>{{ d.deviceName || t(`devices.client.${d.client}`) }}</span>
                  <NTag size="small" :bordered="false">{{ t(`devices.client.${d.client}`) }}</NTag>
                  <NTag v-if="d.current" size="small" type="success" :bordered="false">{{
                    t('devices.current')
                  }}</NTag>
                </div>
                <div class="ee-muted sub ee-mono">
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
          </div>
        </div>

        <div class="ee-card section-card">
          <div class="sc-head">
            <h3>{{ t('account.password') }}</h3>
          </div>
          <div class="sc-body">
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
              <div class="pw-row">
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
              </div>
              <NAlert v-if="pwError" type="error" :show-icon="false" data-test="pw-error">{{
                pwError
              }}</NAlert>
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
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.hub {
  display: grid;
  grid-template-columns: 356px minmax(0, 1fr);
  gap: var(--ee-s5);
  align-items: start;
  max-width: 1120px;
  margin: 0 auto;
}
.col-left,
.col-right {
  display: flex;
  flex-direction: column;
  gap: var(--ee-s4);
  min-width: 0;
}

/* 身份主卡 */
.profile {
  overflow: hidden;
}
.profile-hero {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 18px 18px 14px;
}
.avatar {
  flex: none;
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  font-size: 20px;
  font-weight: 700;
  color: var(--ee-on-primary);
  background: var(--ee-primary);
  border-radius: 16px;
}
.who {
  min-width: 0;
}
.display-name {
  font-size: 18px;
  line-height: 24px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.user-sub {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 4px;
  font-size: 12px;
  color: var(--ee-muted);
}
.via {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 18px 14px;
  padding: 9px 12px;
  font-size: 12px;
  color: var(--ee-muted);
  background: var(--ee-field);
  border-radius: var(--ee-r-md);
}
.via-icon {
  color: var(--ee-success);
}
.via-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.profile-foot {
  padding: 10px 14px;
  border-top: 1px solid var(--ee-line);
  background: var(--ee-surface-subtle);
}
.logout-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  width: 100%;
  height: 38px;
  font: inherit;
  font-size: 14px;
  font-weight: 500;
  color: var(--ee-danger);
  background: none;
  border: 1px solid transparent;
  border-radius: var(--ee-r-md);
  cursor: pointer;
  transition: background-color 0.15s ease;
}
.logout-btn:hover {
  background: var(--ee-danger-soft);
}

/* 通用分区卡片 */
.section-card {
  overflow: hidden;
}
.sc-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 13px 18px;
  background: var(--ee-surface-subtle);
  border-bottom: 1px solid var(--ee-line);
}
.sc-head h3 {
  margin: 0;
  font-size: 15px;
  line-height: 21px;
  font-weight: 600;
}
.sc-body {
  padding: 16px 18px;
}
.count-pill {
  padding: 2px 9px;
  font-size: 12px;
  color: var(--ee-muted);
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-pill);
}
.help {
  margin: 10px 0 0;
  font-size: 12px;
  line-height: 1.65;
}

/* 手机管理员快捷入口 */
.manage {
  display: none;
  padding: 4px 12px;
}
.menu-row {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 54px;
  font-size: 15px;
  font-weight: 500;
  text-decoration: none;
}
.menu-row + .menu-row {
  border-top: 1px solid var(--ee-line);
}
.menu-badge {
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 10px;
}

/* 关于与扫码 */
.about-body {
  display: flex;
  flex-direction: column;
  align-items: center;
}
.qr-mat {
  padding: 10px;
  margin-bottom: 14px;
  background: #fff;
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.about-dl {
  width: 100%;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.about-dl > div {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
}
dt {
  flex: none;
  color: var(--ee-muted);
}
dd {
  margin: 0;
  text-align: right;
  word-break: break-all;
  font-weight: 500;
}

/* 设备会话列表 */
.device-list {
  max-height: 440px;
  overflow-y: auto;
  padding: 0 18px;
}
.device {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 13px 0;
}
.device + .device {
  border-top: 1px solid var(--ee-line);
}
.badge {
  flex: none;
  display: grid;
  place-items: center;
  width: 38px;
  height: 38px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 11px;
}
.dev-info {
  min-width: 0;
}
.name {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
  font-weight: 500;
}
.sub {
  margin-top: 3px;
  font-size: 12px;
}

/* 修改密码 */
.form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.pw-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.pw-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  font-size: 12px;
}

@media (max-width: 899px) {
  .hub {
    grid-template-columns: minmax(0, 1fr);
  }
  .device-list {
    max-height: none;
  }
}
@media (max-width: 599px) {
  .manage {
    display: block;
  }
  .pw-row {
    grid-template-columns: 1fr;
  }
}
</style>
