import { API_BASE } from './client'
import type { components } from './schema'
import { retryDelay } from '@/utils/backoff'

type CameraStatus = components['schemas']['CameraStatus']
type StorageAlert = components['schemas']['StorageAlert']

/** 服务端推送的消息（docs/03 §9.3）。 */
export type ServerEvent =
  | { type: 'camera.status'; data: { id: number; status: CameraStatus } }
  | { type: 'system.alert'; data: StorageAlert | { level: null } }
  | { type: 'session.revoked'; data: Record<string, never> }

export interface EventHandlers {
  onEvent(e: ServerEvent): void
  /** 每次连上（包括重连）时调用。重连后应重新拉取完整状态 */
  onOpen?(): void
  /** 连接断开、开始自动重连时调用 */
  onClose?(): void
}

export function eventsUrl(): string {
  return `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${API_BASE}/ws`
}

/**
 * WebSocket 推送连接，断开后按 1、2、4、8、15 秒的间隔自动重连。
 * 浏览器握手时自动带 Cookie 和 Origin，不需要额外鉴权。
 */
export class EventStream {
  private ws?: WebSocket
  private closed = false
  private attempt = 0
  private timer?: ReturnType<typeof setTimeout>

  constructor(
    private readonly url: string,
    private readonly handlers: EventHandlers,
  ) {
    this.open()
  }

  private open() {
    const ws = new WebSocket(this.url)
    this.ws = ws
    ws.onopen = () => {
      this.attempt = 0
      this.handlers.onOpen?.()
    }
    ws.onmessage = (m) => {
      let e: ServerEvent
      try {
        e = JSON.parse(String(m.data)) as ServerEvent
      } catch {
        return
      }
      this.handlers.onEvent(e)
    }
    ws.onclose = () => {
      if (this.closed || this.ws !== ws) return
      this.handlers.onClose?.()
      this.timer = setTimeout(() => this.open(), retryDelay(this.attempt++) * 1000)
    }
  }

  close() {
    this.closed = true
    clearTimeout(this.timer)
    this.ws?.close()
    this.ws = undefined
  }
}
