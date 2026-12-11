// 截图（docs/05 §2.3）：把当前视频帧画到 canvas 上，下载为 PNG，文件名为“摄像头名_时间.png”。

const pad = (n: number) => String(n).padStart(2, '0')

/** 文件名中不能出现的字符替换为 _ */
export function screenshotName(camera: string, at: Date): string {
  const safe = camera.replace(/[\/:*?"<>|\s]+/g, '_') || 'camera'
  const d = `${at.getFullYear()}${pad(at.getMonth() + 1)}${pad(at.getDate())}`
  const t = `${pad(at.getHours())}${pad(at.getMinutes())}${pad(at.getSeconds())}`
  return `${safe}_${d}-${t}.png`
}

export async function saveScreenshot(video: HTMLVideoElement, camera: string): Promise<boolean> {
  if (!video.videoWidth || !video.videoHeight) return false
  const canvas = document.createElement('canvas')
  canvas.width = video.videoWidth
  canvas.height = video.videoHeight
  canvas.getContext('2d')?.drawImage(video, 0, 0)
  const blob = await new Promise<Blob | null>((r) => canvas.toBlob(r, 'image/png'))
  if (!blob) return false
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = screenshotName(camera, new Date())
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
  return true
}
