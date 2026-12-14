<script setup lang="ts">
import { NAlert, NButton, NForm, NFormItem, NInput, NSpin } from 'naive-ui'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BrandHeader from '@/components/BrandHeader.vue'
import CenteredCard from '@/components/CenteredCard.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useSessionStore } from '@/stores/session'
import { formatDateTime } from '@/utils/format'

// 邀请链接页 /invite/<邀请码>（docs/05 §4）：显示服务器名称，可以下载 App，或在浏览器中注册。
// 打开页面只查询邀请是否有效，不消耗邀请码；注册成功后直接登录。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const code = String(route.params.code ?? '')
const checking = ref(true)
const invalid = ref('')
const serverName = ref('')
const expiresAt = ref('')
const registering = ref(false)

const username = ref('')
const displayName = ref('')
const password = ref('')
const busy = ref(false)
const error = ref('')

onMounted(async () => {
  try {
    const { data, error: e } = await api.POST('/invites/check', { body: { code } })
    if (e || !data) throw toApiError(e)
    serverName.value = data.serverName
    expiresAt.value = data.expiresAt
  } catch (e) {
    invalid.value = errorMessage(toApiError(e), t, te)
  } finally {
    checking.value = false
  }
})

async function submit() {
  error.value = ''
  busy.value = true
  try {
    const { data, error: e } = await api.POST('/invites/accept', {
      body: {
        code,
        username: username.value.trim(),
        displayName: displayName.value.trim() || undefined,
        password: password.value,
        client: 'web',
      },
    })
    if (e || !data) throw toApiError(e)
    session.user = data.user
    await router.replace({ name: 'live' })
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <CenteredCard :width="430" :badge="serverName || undefined" data-test="invite-page">
    <div v-if="checking" class="center"><NSpin /></div>
    <template v-else-if="invalid">
      <BrandHeader :title="t('invite.invalidTitle')" />
      <NAlert type="error" data-test="invite-invalid">{{ invalid }}</NAlert>
    </template>
    <template v-else>
      <BrandHeader
        :title="t('invite.title', { name: serverName })"
        :subtitle="t('invite.expires', { time: formatDateTime(expiresAt) })"
      />
      <template v-if="!registering">
        <div class="choices">
          <NButton type="primary" size="large" block data-test="invite-browser" @click="registering = true">
            <template #icon><AppIcon name="person_add" /></template>
            {{ t('invite.browser') }}
          </NButton>
          <NButton tag="a" href="/download/android" size="large" block data-test="invite-app">
            <template #icon><AppIcon name="download" /></template>
            {{ t('invite.app') }}
          </NButton>
        </div>
        <p class="muted">{{ t('invite.appHelp') }}</p>
      </template>
      <NForm v-else label-placement="top" :show-feedback="false" class="form" @submit.prevent="submit">
        <NFormItem :label="t('invite.username')">
          <NInput
            v-model:value="username"
            size="large"
            :placeholder="t('invite.usernameHelp')"
            data-test="invite-username"
          >
            <template #prefix><AppIcon name="person" class="field-icon" /></template>
          </NInput>
        </NFormItem>
        <NFormItem :label="t('invite.displayName')">
          <NInput
            v-model:value="displayName"
            size="large"
            :placeholder="t('invite.displayNameHelp')"
            :maxlength="32"
          />
        </NFormItem>
        <NFormItem :label="t('invite.password')">
          <NInput
            v-model:value="password"
            size="large"
            type="password"
            show-password-on="click"
            :input-props="{ autocomplete: 'new-password' }"
            data-test="invite-password"
          >
            <template #prefix><AppIcon name="key" class="field-icon" /></template>
          </NInput>
        </NFormItem>
        <NAlert v-if="error" type="error" :show-icon="false" data-test="invite-error">{{ error }}</NAlert>
        <NButton
          type="primary"
          size="large"
          attr-type="submit"
          block
          :loading="busy"
          :disabled="!username || password.length < 8"
          data-test="invite-submit"
        >
          {{ t('invite.submit') }}
        </NButton>
      </NForm>
    </template>
  </CenteredCard>
</template>

<style scoped>
.muted {
  margin: 0;
  padding: 10px 12px;
  color: var(--ee-muted);
  font-size: 12px;
  line-height: 1.65;
  background: var(--ee-field);
  border-radius: var(--ee-r-md);
}
.center {
  display: flex;
  justify-content: center;
  padding: 28px;
}
.choices {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 14px;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.field-icon {
  margin-right: 4px;
  color: var(--ee-muted);
}
</style>
