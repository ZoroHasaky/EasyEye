import type { components } from '@/api/schema'

type Camera = components['schemas']['Camera']
type StreamInfo = components['schemas']['StreamInfo']

/** 状态点的颜色：录像中、在线、正在连接、离线 / 停用（styles/ui.css 的 .ee-dot） */
export type StateKind = 'recording' | 'online' | 'waiting' | 'idle'

/** 摄像头的状态：状态点的颜色和文案（i18n 的键） */
export function cameraState(c: Camera): { kind: StateKind; key: string } {
  if (!c.enabled) return { kind: 'idle', key: 'camera.disabled' }
  if (!c.status) return { kind: 'waiting', key: 'camera.connecting' }
  if (!c.status.online) return { kind: 'idle', key: 'camera.offline' }
  if (c.status.recording) return { kind: 'recording', key: 'camera.recording' }
  return { kind: 'online', key: 'camera.online' }
}

/** 码流的编码、分辨率和帧率，例如 H.264 · 2560×1440 · 15 fps。没有检测结果时返回 undefined */
export function describeStream(s?: StreamInfo): string | undefined {
  const v = s?.video
  if (!v) return undefined
  const parts = [v.codec === 'H264' ? 'H.264' : 'H.265', `${v.width}×${v.height}`]
  if (v.fps) parts.push(`${Math.round(v.fps)} fps`)
  return parts.join(' · ')
}

/** 码率，1000 kbps 以上用 Mbps */
export function formatBitrate(kbps: number): string {
  return kbps >= 1000 ? `${(kbps / 1000).toFixed(1)} Mbps` : `${Math.round(kbps)} kbps`
}
