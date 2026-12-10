const UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']

/** 按 1024 进位显示容量，例如 1.1 TB、892 GB。与 NAS 系统界面的显示方式一致。 */
export function formatBytes(n: number): string {
  let v = n
  let i = 0
  while (v >= 1024 && i < UNITS.length - 1) {
    v /= 1024
    i++
  }
  const digits = v >= 100 || i === 0 ? 0 : 1
  return `${v.toFixed(digits)} ${UNITS[i]}`
}
