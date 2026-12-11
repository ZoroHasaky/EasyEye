import { API_BASE } from '@/api/client'

/** 摄像头截图地址，用于列表缩略图和截图模式。n 用于强制刷新 */
export function snapshotUrl(id: number, n?: number): string {
  return `${API_BASE}/cameras/${id}/snapshot` + (n === undefined ? '' : `?_=${n}`)
}
