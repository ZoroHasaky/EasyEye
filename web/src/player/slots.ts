import { multiplexed } from './caps'

// 宫格中改用 LL-HLS 的格子最多 2 个（docs/05 §2.3）：HTTP/1.1 下浏览器对同一主机最多 6 个连接，
// 每路 LL-HLS 要占 1～2 个，再多就会把接口请求也堵住。其余格子显示定时刷新的截图。
export const GRID_HLS_LIMIT = 2
let used = 0

/** 申请一个 LL-HLS 名额，成功时返回释放函数。 */
export function acquireHls(limit = GRID_HLS_LIMIT): (() => void) | undefined {
  if (!multiplexed() && used >= limit) return undefined
  used++
  let released = false
  return () => {
    if (released) return
    released = true
    used--
  }
}

export function hlsInUse(): number {
  return used
}
