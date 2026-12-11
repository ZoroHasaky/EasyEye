<script setup lang="ts">
import { NAlert, NButton, NCard, NCheckbox, NForm, NFormItem, NInput } from 'naive-ui'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BrandHeader from '@/components/BrandHeader.vue'
import { safeRedirect } from '@/router'
import { useSessionStore } from '@/stores/session'

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const username = ref('')
const password = ref('')
const remember = ref(false)
const busy = ref(false)
const error = ref('')
const showForgot = ref(false)
const expired = computed(() => route.query.expired === '1' && !error.value)

async function submit() {
  if (!username.value.trim() || !password.value) return
  busy.value = true
  error.value = ''
  try {
    await session.login(username.value, password.value, remember.value)
    await router.replace(safeRedirect(route.query.redirect))
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
    password.value = ''
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="page">
    <NCard class="card">
      <BrandHeader :subtitle="session.info?.name" />
      <NAlert v-if="expired" type="info" class="alert">{{ t('login.expired') }}</NAlert>
      <NAlert v-if="error" type="error" class="alert" data-test="error">{{ error }}</NAlert>
      <NForm @submit.prevent="submit">
        <NFormItem :label="t('login.username')" :show-feedback="false" class="item">
          <NInput
            v-model:value="username"
            :input-props="{ autocomplete: 'username', autocapitalize: 'off', spellcheck: false }"
            data-test="username"
            autofocus
          />
        </NFormItem>
        <NFormItem :label="t('login.password')" :show-feedback="false" class="item">
          <NInput
            v-model:value="password"
            type="password"
            show-password-on="click"
            :input-props="{ autocomplete: 'current-password' }"
            data-test="password"
          />
        </NFormItem>
        <div class="row">
          <NCheckbox v-model:checked="remember">{{ t('login.remember') }}</NCheckbox>
          <NButton text type="primary" @click="showForgot = !showForgot">{{ t('login.forgot') }}</NButton>
        </div>
        <p v-if="showForgot" class="help">
          {{ t('login.forgotHelp') }}<br />
          <code>docker exec -it easyeye easyeye reset-password &lt;{{ t('login.username') }}&gt;</code>
        </p>
        <NButton
          type="primary"
          attr-type="submit"
          block
          :loading="busy"
          :disabled="!username.trim() || !password"
          data-test="submit"
        >
          {{ t('login.submit') }}
        </NButton>
      </NForm>
    </NCard>
  </main>
</template>

<style scoped>
.page {
  min-height: 80vh;
  display: grid;
  place-items: center;
  padding: 24px 16px;
}
.card {
  width: 100%;
  max-width: 380px;
}
.alert {
  margin-bottom: 16px;
}
.item {
  margin-bottom: 16px;
}
.row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 20px;
}
.help {
  margin: -8px 0 20px;
  color: var(--ee-text-2);
  font-size: 13px;
  line-height: 1.7;
}
code {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: 12px;
  word-break: break-all;
  color: var(--ee-text);
}
</style>
