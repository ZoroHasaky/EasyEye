import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api, toApiError } from '@/api/client'
import type { components } from '@/api/schema'

type SystemInfo = components['schemas']['SystemInfo']
type User = components['schemas']['User']
type SetupRequest = components['schemas']['SetupRequest']

// 服务器信息与当前登录的用户。页面加载时由路由守卫调用 load()。
// 接口出错时抛出 ApiError（见 toApiError），由页面按错误码显示文案。
export const useSessionStore = defineStore('session', () => {
  const info = ref<SystemInfo>()
  const user = ref<User>()
  const loaded = ref(false)

  async function loadInfo() {
    const { data, error } = await api.GET('/system/info')
    if (error || !data) throw toApiError(error)
    info.value = data
  }

  /** 读取服务器信息和登录状态。 */
  async function load() {
    await loadInfo()
    user.value = undefined
    if (!info.value?.setupRequired) {
      const { data, error, response } = await api.GET('/me')
      if (data) user.value = data
      else if (response.status !== 401) throw toApiError(error)
    }
    loaded.value = true
  }

  async function login(username: string, password: string, rememberMe: boolean) {
    const { data, error } = await api.POST('/auth/login', {
      body: { username, password, client: 'web', rememberMe },
    })
    if (error || !data) throw toApiError(error)
    user.value = data.user
  }

  async function logout() {
    // 会话已经失效时服务端返回 401，本地照样清除
    await api.POST('/auth/logout')
    user.value = undefined
  }

  async function setup(req: SetupRequest) {
    const { error, response } = await api.POST('/setup', { body: req })
    if (error || !response.ok) throw toApiError(error)
    await loadInfo()
  }

  /** 会话在别处失效（例如被注销）时调用。 */
  function expire() {
    user.value = undefined
  }

  return { info, user, loaded, load, loadInfo, login, logout, setup, expire }
})
