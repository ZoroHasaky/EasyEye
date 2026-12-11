import type { ApiError } from './client'

type Translate = (key: string, named?: Record<string, unknown>) => string
type HasKey = (key: string) => boolean

/**
 * 按错误码显示本地化文案，不直接显示 message（docs/03 §9.1）。没有对应文案的错误码显示通用提示。
 */
export function errorMessage(e: ApiError, t: Translate, te: HasKey): string {
  const details = e.details ?? {}
  switch (e.code) {
    case 'rate_limited': {
      const secs = Number(details.retryAfterSeconds) || 60
      return t('errors.rate_limited', { minutes: Math.max(1, Math.ceil(secs / 60)) })
    }
    case 'setup_code_invalid':
      return t('errors.setup_code_invalid', { remaining: Number(details.remainingAttempts) || 0 })
    case 'weak_password': {
      const key = `errors.weak_password.${String(details.reason)}`
      return te(key) ? t(key) : t('errors.weak_password.common')
    }
    case 'invalid_stream_url': {
      const key = `errors.invalid_stream_url.${String(details.reason)}`
      return te(key) ? t(key) : t('errors.invalid_stream_url.common')
    }
    case 'camera_no_video': {
      const codecs = Array.isArray(details.codecs) ? details.codecs.join('、') : ''
      return t('errors.camera_no_video', { codecs: codecs || '-' })
    }
    case 'camera_rtsp_error':
      return t('errors.camera_rtsp_error', { status: String(details.status ?? '') })
    case 'bad_request':
      if (details.field === 'timezone') return t('errors.timezone')
      return t('errors.bad_request')
  }
  const key = `errors.${e.code}`
  return te(key) ? t(key) : t('errors.unknown')
}
