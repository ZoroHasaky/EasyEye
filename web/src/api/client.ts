import createClient from 'openapi-fetch'
import type { paths } from './schema'

// 只通过生成的类型调用接口，不手写请求路径（docs/05 §1.3）。
// 使用绝对地址：fetch 的 Request 构造在测试环境（Node）中不接受相对路径。
// fetch 在调用时再取，测试里可以替换全局 fetch。
export const api = createClient<paths>({
  baseUrl: `${location.origin}/api/v1`,
  fetch: (req) => globalThis.fetch(req),
})
