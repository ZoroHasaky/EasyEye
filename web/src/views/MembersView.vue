<script setup lang="ts">
import { NAlert, NButton, NCheckbox, NInput, NModal, NPopconfirm, NSelect, NTag, useMessage } from 'naive-ui'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import ManageTabs from '@/components/ManageTabs.vue'
import PageHeader from '@/components/PageHeader.vue'
import QrCode from '@/components/QrCode.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import RoundIconButton from '@/components/ui/RoundIconButton.vue'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { formatDateTime } from '@/utils/format'

type Member = components['schemas']['Member']
type Invite = components['schemas']['Invite']
type Perm = components['schemas']['CameraPermission']
type Session = components['schemas']['Session']

// 家庭成员与邀请（docs/05 §2.5，M2-W4）：成员列表、按摄像头授权（预览、回放）、停用、重置密码、删除、查看设备；
// 创建邀请时预设权限，显示二维码和链接（docs/05 §4）。
const { t, te } = useI18n()
const message = useMessage()
const cams = useCamerasStore()
const session = useSessionStore()

const members = ref<Member[]>([])
const invites = ref<Invite[]>([])
const loadError = ref('')

async function load() {
  loadError.value = ''
  try {
    const [u, i] = await Promise.all([api.GET('/users'), api.GET('/invites'), cams.load()])
    if (u.error || !u.data) throw toApiError(u.error)
    if (i.error || !i.data) throw toApiError(i.error)
    members.value = u.data
    invites.value = i.data
  } catch (e) {
    loadError.value = errorMessage(toApiError(e), t, te)
  }
}
onMounted(load)

const cameraName = (id: number) => cams.byId(id)?.name ?? `#${id}`
function permSummary(m: Member): string {
  if (m.role === 'admin') return t('members.allCameras')
  if (!m.permissions.length) return t('members.noCameras')
  return m.permissions
    .map(
      (p) =>
        `${cameraName(p.cameraId)}（${[p.live && t('members.live'), p.playback && t('members.playback')].filter(Boolean).join('、')}）`,
    )
    .join('，')
}

// 调用接口，失败时提示错误。返回是否成功；data 为响应体（204 时为 undefined）
async function call<T>(
  fn: () => Promise<{ data?: T; error?: unknown }>,
  ok?: string,
): Promise<{ ok: boolean; data?: T }> {
  try {
    const { data, error } = await fn()
    if (error) throw toApiError(error)
    if (ok) message.success(ok)
    return { ok: true, data }
  } catch (e) {
    message.error(errorMessage(toApiError(e), t, te))
    return { ok: false }
  }
}

// 权限编辑：表格的行是摄像头，每格两个勾选框（docs/05 §2.5 成员权限）
const permDialog = ref(false)
const permTarget = ref<Member>()
const permDraft = ref<Record<number, { live: boolean; playback: boolean }>>({})
function draftFrom(perms: Perm[]) {
  const d: Record<number, { live: boolean; playback: boolean }> = {}
  for (const c of cams.cameras) d[c.id] = { live: false, playback: false }
  for (const p of perms) d[p.cameraId] = { live: p.live, playback: p.playback }
  return d
}
const toPerms = (d: Record<number, { live: boolean; playback: boolean }>): Perm[] =>
  Object.entries(d)
    .filter(([, v]) => v.live || v.playback)
    .map(([id, v]) => ({ cameraId: Number(id), ...v }))
function editPerms(m: Member) {
  permTarget.value = m
  permDraft.value = draftFrom(m.permissions)
  permDialog.value = true
}
async function savePerms() {
  const m = permTarget.value
  if (!m) return
  const ok = await call(
    () =>
      api.PUT('/users/{id}/permissions', {
        params: { path: { id: m.id } },
        body: { permissions: toPerms(permDraft.value) },
      }),
    t('common.saved'),
  )
  if (ok) {
    permDialog.value = false
    await load()
  }
}

async function setDisabled(m: Member, disabled: boolean) {
  if (
    (
      await call(
        () => api.PATCH('/users/{id}', { params: { path: { id: m.id } }, body: { disabled } }),
        t('common.saved'),
      )
    ).ok
  )
    await load()
}
async function setRole(m: Member, role: 'admin' | 'member') {
  if (
    (
      await call(
        () => api.PATCH('/users/{id}', { params: { path: { id: m.id } }, body: { role } }),
        t('common.saved'),
      )
    ).ok
  )
    await load()
}
async function remove(m: Member) {
  if (
    (await call(() => api.DELETE('/users/{id}', { params: { path: { id: m.id } } }), t('common.deleted'))).ok
  )
    await load()
}

// 重置密码
const pwDialog = ref(false)
const pwTarget = ref<Member>()
const pwValue = ref('')
function resetPassword(m: Member) {
  pwTarget.value = m
  pwValue.value = ''
  pwDialog.value = true
}
async function savePassword() {
  const m = pwTarget.value
  if (!m) return
  const { ok } = await call(
    () => api.PATCH('/users/{id}', { params: { path: { id: m.id } }, body: { password: pwValue.value } }),
    t('members.passwordReset'),
  )
  if (ok) pwDialog.value = false
}

// 成员的设备
const devDialog = ref(false)
const devTarget = ref<Member>()
const devices = ref<Session[]>([])
async function showDevices(m: Member) {
  devTarget.value = m
  devices.value =
    (await call(() => api.GET('/users/{id}/sessions', { params: { path: { id: m.id } } }))).data ?? []
  devDialog.value = true
}
async function revokeDevice(s: Session) {
  const m = devTarget.value
  if (!m) return
  const { error } = await api.DELETE('/users/{id}/sessions/{sid}', {
    params: { path: { id: m.id, sid: s.id } },
  })
  if (error) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  message.success(t('members.deviceRevoked'))
  devices.value = devices.value.filter((d) => d.id !== s.id)
}

// 邀请
const inviteDialog = ref(false)
const inviteDraft = ref<Record<number, { live: boolean; playback: boolean }>>({})
const created = ref<Invite>()
const linkHost = ref<'current' | string>('current')
function newInvite() {
  inviteDraft.value = draftFrom([])
  // 默认给所有摄像头预览和回放权限，管理员再取消不需要的
  for (const c of cams.cameras) inviteDraft.value[c.id] = { live: true, playback: true }
  created.value = undefined
  inviteDialog.value = true
}
async function createInvite() {
  const inv = (await call(() => api.POST('/invites', { body: { permissions: toPerms(inviteDraft.value) } })))
    .data
  if (inv) {
    created.value = inv
    await load()
  }
}
// 邀请链接（docs/05 §4）：主地址默认取管理员当前访问 Web 的地址
const hostOptions = computed(() => [
  { label: t('members.currentAddress', { host: location.host }), value: 'current' },
])
const inviteLink = computed(() => {
  const inv = created.value
  if (!inv?.code) return ''
  const base = linkHost.value === 'current' ? location.origin : linkHost.value
  const fp = session.info?.fingerprint ?? ''
  return `${base}/invite/${encodeURIComponent(inv.code)}?fp=${fp}`
})
async function copyLink() {
  try {
    await navigator.clipboard.writeText(inviteLink.value)
    message.success(t('members.copied'))
  } catch {
    message.warning(t('members.copyFailed'))
  }
}
async function revokeInvite(i: Invite) {
  if (
    (
      await call(
        () => api.DELETE('/invites/{id}', { params: { path: { id: i.id } } }),
        t('members.inviteRevoked'),
      )
    ).ok
  )
    await load()
}

const pending = computed(() => invites.value.filter((i) => i.status === 'pending'))
const done = computed(() => invites.value.filter((i) => i.status !== 'pending'))
const isSelf = (m: Member) => m.id === session.user?.id
const initial = (m: Member) => [...(m.displayName || m.username)][0]?.toUpperCase() ?? ''
</script>

<template>
  <PageHeader :title="t('nav.manage')"><ManageTabs /></PageHeader>
  <section class="ee-body" data-test="members-page">
    <div class="head">
      <h2>{{ t('members.title') }}</h2>
      <span class="sub">{{ t('members.summary', { n: members.length }) }}</span>
      <NButton type="primary" class="add" data-test="new-invite" @click="newInvite">
        <template #icon><AppIcon name="person_add" :size="18" /></template>
        {{ t('members.invite') }}
      </NButton>
    </div>
    <NAlert v-if="loadError" type="error">{{ loadError }}</NAlert>

    <div class="ee-card list">
      <div
        v-for="m in members"
        :key="m.id"
        class="row"
        :class="{ disabled: m.disabled }"
        :data-test="`member-${m.username}`"
      >
        <span class="avatar" :class="{ admin: m.role === 'admin' }">{{ initial(m) }}</span>
        <div class="who">
          <div class="name">
            {{ m.displayName }}
            <span class="uname">{{ m.username }}</span>
            <NTag v-if="m.role === 'admin'" size="small" type="info" :bordered="false">{{
              t('members.admin')
            }}</NTag>
            <NTag v-if="m.disabled" size="small" :bordered="false">{{ t('members.disabled') }}</NTag>
            <NTag v-if="isSelf(m)" size="small" :bordered="false">{{ t('members.you') }}</NTag>
          </div>
          <div class="perms" :data-test="`perms-${m.username}`">{{ permSummary(m) }}</div>
        </div>
        <div class="actions">
          <NButton
            v-if="m.role !== 'admin'"
            size="small"
            :data-test="`edit-perms-${m.username}`"
            @click="editPerms(m)"
          >
            {{ t('members.editPerms') }}
          </NButton>
          <RoundIconButton
            icon="devices"
            :label="t('members.devices')"
            variant="plain"
            :size="32"
            :icon-size="16"
            @click="showDevices(m)"
          />
          <template v-if="!isSelf(m)">
            <RoundIconButton
              icon="key"
              :label="t('members.resetPassword')"
              variant="plain"
              :size="32"
              :icon-size="16"
              @click="resetPassword(m)"
            />
            <RoundIconButton
              icon="manage_accounts"
              :label="m.role === 'admin' ? t('members.makeMember') : t('members.makeAdmin')"
              variant="plain"
              :size="32"
              :icon-size="16"
              @click="setRole(m, m.role === 'admin' ? 'member' : 'admin')"
            />
            <RoundIconButton
              :icon="m.disabled ? 'how_to_reg' : 'block'"
              :label="m.disabled ? t('members.enable') : t('members.disable')"
              variant="plain"
              :size="32"
              :icon-size="16"
              :data-test="`toggle-${m.username}`"
              @click="setDisabled(m, !m.disabled)"
            />
            <NPopconfirm @positive-click="remove(m)">
              <template #trigger>
                <RoundIconButton
                  icon="delete"
                  :label="t('common.delete')"
                  variant="plain"
                  :size="32"
                  :icon-size="16"
                  class="danger"
                />
              </template>
              {{ t('members.deleteConfirm', { name: m.displayName }) }}
            </NPopconfirm>
          </template>
        </div>
      </div>
    </div>

    <h3>{{ t('members.invites') }}</h3>
    <p v-if="!invites.length" class="muted">{{ t('members.noInvites') }}</p>
    <div v-else class="ee-card list">
      <div v-for="i in [...pending, ...done]" :key="i.id" class="row invite" :data-test="`invite-${i.id}`">
        <div class="who">
          <div class="name">
            <NTag size="small" :type="i.status === 'pending' ? 'success' : 'default'" :bordered="false">
              {{ t(`members.status.${i.status}`) }}
            </NTag>
            <span v-if="i.status === 'used'">{{
              t('members.usedBy', { name: i.usedBy ?? t('members.deletedUser') })
            }}</span>
            <span v-else class="muted">{{
              t('members.expires', { time: formatDateTime(i.expiresAt) })
            }}</span>
          </div>
          <div class="perms">
            {{ i.permissions.map((p) => cameraName(p.cameraId)).join('、') || t('members.noCameras') }}
          </div>
        </div>
        <div class="actions">
          <NButton
            v-if="i.status === 'pending'"
            size="small"
            quaternary
            type="error"
            @click="revokeInvite(i)"
          >
            {{ t('members.revoke') }}
          </NButton>
        </div>
      </div>
    </div>

    <!-- 权限 -->
    <NModal
      v-model:show="permDialog"
      preset="card"
      :title="t('members.permsTitle', { name: permTarget?.displayName ?? '' })"
      class="members-dialog"
    >
      <table class="perm-table" data-test="perm-table">
        <thead>
          <tr>
            <th>{{ t('nav.cameras') }}</th>
            <th>{{ t('members.live') }}</th>
            <th>{{ t('members.playback') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in cams.cameras" :key="c.id">
            <td>{{ c.name }}</td>
            <td><NCheckbox v-model:checked="permDraft[c.id]!.live" :data-test="`perm-live-${c.id}`" /></td>
            <td>
              <NCheckbox v-model:checked="permDraft[c.id]!.playback" :data-test="`perm-playback-${c.id}`" />
            </td>
          </tr>
        </tbody>
      </table>
      <template #footer>
        <div class="footer">
          <NButton @click="permDialog = false">{{ t('common.cancel') }}</NButton>
          <NButton type="primary" data-test="save-perms" @click="savePerms">{{ t('common.save') }}</NButton>
        </div>
      </template>
    </NModal>

    <!-- 重置密码 -->
    <NModal
      v-model:show="pwDialog"
      preset="card"
      :title="t('members.resetTitle', { name: pwTarget?.displayName ?? '' })"
      class="members-dialog"
    >
      <p class="muted">{{ t('members.resetHelp') }}</p>
      <NInput
        v-model:value="pwValue"
        type="password"
        show-password-on="click"
        :input-props="{ autocomplete: 'new-password' }"
      />
      <template #footer>
        <div class="footer">
          <NButton @click="pwDialog = false">{{ t('common.cancel') }}</NButton>
          <NButton type="primary" :disabled="pwValue.length < 8" @click="savePassword">{{
            t('common.save')
          }}</NButton>
        </div>
      </template>
    </NModal>

    <!-- 设备 -->
    <NModal
      v-model:show="devDialog"
      preset="card"
      :title="t('members.devicesTitle', { name: devTarget?.displayName ?? '' })"
      class="members-dialog"
    >
      <p v-if="!devices.length" class="muted">{{ t('devices.none') }}</p>
      <div v-for="d in devices" :key="d.id" class="row">
        <div class="who">
          <div class="name">{{ d.deviceName || t(`devices.client.${d.client}`) }}</div>
          <div class="perms">
            {{ t('devices.lastSeen', { time: formatDateTime(d.lastSeenAt), ip: d.ip }) }}
          </div>
        </div>
        <NButton size="tiny" quaternary type="error" @click="revokeDevice(d)">{{
          t('devices.revoke')
        }}</NButton>
      </div>
    </NModal>

    <!-- 邀请 -->
    <NModal
      v-model:show="inviteDialog"
      preset="card"
      :title="t('members.inviteTitle')"
      class="members-dialog"
      data-test="invite-dialog"
    >
      <template v-if="!created">
        <p class="muted">{{ t('members.inviteHelp') }}</p>
        <table class="perm-table">
          <thead>
            <tr>
              <th>{{ t('nav.cameras') }}</th>
              <th>{{ t('members.live') }}</th>
              <th>{{ t('members.playback') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in cams.cameras" :key="c.id">
              <td>{{ c.name }}</td>
              <td><NCheckbox v-model:checked="inviteDraft[c.id]!.live" /></td>
              <td><NCheckbox v-model:checked="inviteDraft[c.id]!.playback" /></td>
            </tr>
          </tbody>
        </table>
      </template>
      <div v-else class="created" data-test="invite-created">
        <QrCode :value="inviteLink" :size="220" />
        <div class="link-box">
          <NSelect v-model:value="linkHost" :options="hostOptions" size="small" />
          <NInput :value="inviteLink" readonly size="small" data-test="invite-link" />
          <NButton size="small" @click="copyLink">{{ t('members.copy') }}</NButton>
          <p class="muted">{{ t('members.inviteCreated', { time: formatDateTime(created.expiresAt) }) }}</p>
        </div>
      </div>
      <template #footer>
        <div class="footer">
          <NButton @click="inviteDialog = false">{{
            created ? t('common.close') : t('common.cancel')
          }}</NButton>
          <NButton v-if="!created" type="primary" data-test="create-invite" @click="createInvite">{{
            t('members.createInvite')
          }}</NButton>
        </div>
      </template>
    </NModal>
  </section>
</template>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 48px;
  margin-bottom: 8px;
}
h2 {
  margin: 0;
  font-size: var(--ee-fs-section);
  line-height: var(--ee-lh-section);
  font-weight: 600;
}
h3 {
  margin: 28px 0 10px;
  font-size: var(--ee-fs-card);
  line-height: var(--ee-lh-card);
  font-weight: 600;
}
.sub,
.muted,
.uname {
  color: var(--ee-muted);
  font-size: 13px;
}
.add {
  margin-left: auto;
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 64px;
  padding: 10px var(--ee-s4);
}
.row + .row {
  border-top: 1px solid var(--ee-line);
}
.avatar {
  flex: none;
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  font-weight: 600;
  color: var(--ee-muted);
  background: var(--ee-field);
  border-radius: 50%;
}
.avatar.admin {
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
}
.danger {
  color: var(--ee-danger);
}
.row.disabled .who,
.row.disabled .avatar {
  opacity: 0.55;
}
.who {
  flex: 1;
  min-width: 0;
}
.name {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.perms {
  margin-top: 2px;
  font-size: 13px;
  color: var(--ee-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}
.perm-table {
  width: 100%;
  border-collapse: collapse;
}
.perm-table th,
.perm-table td {
  padding: 6px 8px;
  text-align: left;
}
.perm-table th:not(:first-child),
.perm-table td:not(:first-child) {
  width: 90px;
  text-align: center;
}
.created {
  display: flex;
  gap: 20px;
  align-items: flex-start;
  flex-wrap: wrap;
}
.link-box {
  flex: 1;
  min-width: 240px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
}
.footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
@media (max-width: 760px) {
  .row {
    flex-direction: column;
    align-items: stretch;
  }
  .actions {
    justify-content: flex-start;
  }
}
</style>

<style>
.members-dialog {
  width: min(640px, calc(100vw - 32px));
}
</style>
