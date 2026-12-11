import createClient, { type Middleware } from 'openapi-fetch'
import type { components, paths } from './schema'

export type ApiError = components['schemas']['ErrorBody']

// 带 Cookie 的写操作必须在这个头里带上 easyeye_csrf Cookie 的值（docs/04 §4.3）
const CSRF_COOKIE = 'easyeye_csrf'
const CSRF_HEADER = 'X-CSRF-Token'
const SAFE_METHODS = new Set(['GET', 'HEAD', 'OPTIONS'])

export function readCookie(name: string): string | undefined {
  for (const part of document.cookie.split(';')) {
    const [k, ...v] = part.trim().split('=')
    if (k === name) return decodeURIComponent(v.join('='))
  }
  return undefined
}

const csrf: Middleware = {
  onRequest({ request }) {
    if (SAFE_METHODS.has(request.method)) return undefined
    const token = readCookie(CSRF_COOKIE)
    if (token) request.headers.set(CSRF_HEADER, token)
    return request
  },
}

// 会话过期（任一接口返回 401）时通知应用回到登录页。登录接口本身的 401 是“密码错误”，不算。
let onUnauthorized: (() => void) | undefined
export function setUnauthorizedHandler(fn: (() => void) | undefined) {
  onUnauthorized = fn
}

/** 会话在别处失效时调用，例如 WebSocket 收到 session.revoked。 */
export function notifyUnauthorized() {
  onUnauthorized?.()
}

const sessionExpiry: Middleware = {
  onResponse({ response, schemaPath }) {
    if (response.status === 401 && schemaPath !== '/auth/login') onUnauthorized?.()
    return undefined
  },
}

/** 接口地址前缀。hls.js、WebSocket 和 <img> 自己发请求，只能把地址交给它们。 */
export const API_BASE = '/api/v1'

// 只通过生成的类型调用接口，不手写请求路径（docs/05 §1.3）。
// 使用绝对地址：fetch 的 Request 构造在测试环境（Node）中不接受相对路径。
// fetch 在调用时再取，测试里可以替换全局 fetch。
export const api = createClient<paths>({
  baseUrl: `${location.origin}/api/v1`,
  fetch: (req) => globalThis.fetch(req),
})
api.use(csrf, sessionExpiry)

/**
 * 把接口返回的错误体、已经转换过的错误或 fetch 抛出的异常统一成 ApiError。
 * 网络错误（fetch 抛出异常）的 code 为 network。
 * 用法：const { data, error } = await api.POST(...)；if (error || !data) throw toApiError(error)
 */
export function toApiError(e: unknown): ApiError {
  if (e && typeof e === 'object') {
    // 接口返回的错误体：{ error: { code, message } }
    const body = (e as { error?: ApiError }).error
    if (body && typeof body.code === 'string') return body
    // 已经转换过的 ApiError
    if (typeof (e as ApiError).code === 'string') return e as ApiError
  }
  return { code: 'network', message: String(e) }
}
