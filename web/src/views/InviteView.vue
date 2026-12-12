<script setup lang="ts">
import { NAlert, NButton, NCard, NForm, NFormItem, NInput, NSpin } from 'naive-ui'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BrandHeader from '@/components/BrandHeader.vue'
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
  <div class="invite-page" data-test="invite-page">
    <NCard class="card">
      <BrandHeader />
      <div v-if="checking" class="center"><NSpin /></div>
      <NAlert v-else-if="invalid" type="error" data-test="invite-invalid">{{ invalid }}</NAlert>
      <template v-else>
        <h2>{{ t('invite.title', { name: serverName }) }}</h2>
        <p class="muted">{{ t('invite.expires', { time: formatDateTime(expiresAt) }) }}</p>
        <template v-if="!registering">
          <div class="choices">
            <NButton tag="a" href="/download/android" size="large" data-test="invite-app">{{
              t('invite.app')
            }}</NButton>
            <NButton type="primary" size="large" data-test="invite-browser" @click="registering = true">
              {{ t('invite.browser') }}
            </NButton>
          </div>
          <p class="muted">{{ t('invite.appHelp') }}</p>
        </template>
        <NForm v-else label-placement="top" :show-feedback="false" class="form" @submit.prevent="submit">
          <NFormItem :label="t('invite.username')">
            <NInput
              v-model:value="username"
              :placeholder="t('invite.usernameHelp')"
              data-test="invite-username"
            />
          </NFormItem>
          <NFormItem :label="t('invite.displayName')">
            <NInput v-model:value="displayName" :placeholder="t('invite.displayNameHelp')" :maxlength="32" />
          </NFormItem>
          <NFormItem :label="t('invite.password')">
            <NInput
              v-model:value="password"
              type="password"
              show-password-on="click"
              :input-props="{ autocomplete: 'new-password' }"
              data-test="invite-password"
            />
          </NFormItem>
          <NAlert v-if="error" type="error" :show-icon="false" data-test="invite-error">{{ error }}</NAlert>
          <NButton
            type="primary"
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
    </NCard>
  </div>
</template>

<style scoped>
/* 卡片居中；窗口比卡片矮时整页滚动 */
.invite-page {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  padding: 16px;
}
.card {
  width: min(420px, 100%);
  margin: auto;
}
h2 {
  margin: 16px 0 4px;
  font-size: 18px;
}
.muted {
  color: var(--ee-muted);
  font-size: 13px;
}
.center {
  display: flex;
  justify-content: center;
  padding: 24px;
}
.choices {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 16px 0 8px;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 16px;
}
</style>
