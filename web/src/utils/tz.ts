// 按家庭时区处理日期（docs/05 §1.3）：时间轴和日历按家里的时间划分“某一天”，不用设备时区。
// 日期用 'YYYY-MM-DD' 字符串表示，时刻用 UTC 毫秒数。

export interface ZonedParts {
  year: number
  month: number // 1～12
  day: number
  hour: number
  minute: number
  second: number
}

const formatters = new Map<string, Intl.DateTimeFormat>()
function formatter(timeZone: string): Intl.DateTimeFormat {
  let f = formatters.get(timeZone)
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', {
      timeZone,
      hourCycle: 'h23',
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: 'numeric',
      minute: 'numeric',
      second: 'numeric',
    })
    formatters.set(timeZone, f)
  }
  return f
}

/** 某一时刻在时区中的年月日时分秒。 */
export function zonedParts(ms: number, timeZone: string): ZonedParts {
  const out: Record<string, number> = {}
  for (const p of formatter(timeZone).formatToParts(ms)) {
    if (p.type !== 'literal') out[p.type] = Number(p.value)
  }
  return {
    year: out.year!,
    month: out.month!,
    day: out.day!,
    hour: out.hour! % 24,
    minute: out.minute!,
    second: out.second!,
  }
}

const pad = (n: number) => String(n).padStart(2, '0')

export function dateKey(year: number, month: number, day: number): string {
  return `${year}-${pad(month)}-${pad(day)}`
}

export function parseDate(d: string): { year: number; month: number; day: number } {
  const [year, month, day] = d.split('-').map(Number)
  return { year: year!, month: month!, day: day! }
}

/** 某一时刻在时区中是哪一天。 */
export function dayOf(ms: number, timeZone: string): string {
  const p = zonedParts(ms, timeZone)
  return dateKey(p.year, p.month, p.day)
}

/** 时区中某一天 0 点对应的时刻。夏令时切换的那天也正确（那一天可能是 23 或 25 小时）。 */
export function startOfDay(d: string, timeZone: string): number {
  const { year, month, day } = parseDate(d)
  const want = Date.UTC(year, month - 1, day)
  let guess = want
  // 用时区偏移修正两次：第一次得到大致的偏移，第二次处理偏移在这期间变化的情况
  for (let i = 0; i < 2; i++) {
    const p = zonedParts(guess, timeZone)
    guess -= Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - want
  }
  return guess
}

export function addDays(d: string, n: number): string {
  const { year, month, day } = parseDate(d)
  const t = new Date(Date.UTC(year, month - 1, day + n))
  return dateKey(t.getUTCFullYear(), t.getUTCMonth() + 1, t.getUTCDate())
}

/** 'YYYY-MM' 加减月份 */
export function addMonths(m: string, n: number): string {
  const [year, month] = m.split('-').map(Number)
  const t = new Date(Date.UTC(year!, month! - 1 + n, 1))
  return `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}`
}

/** 时区中的时:分:秒，例如 14:32:05 */
export function formatClock(ms: number, timeZone: string): string {
  const p = zonedParts(ms, timeZone)
  return `${pad(p.hour)}:${pad(p.minute)}:${pad(p.second)}`
}

/** 日期的短写法，例如“12月10日 周四”。 */
export function formatDayShort(d: string): string {
  const { year, month, day } = parseDate(d)
  const weekday = new Intl.DateTimeFormat('zh-CN', { weekday: 'short', timeZone: 'UTC' }).format(
    Date.UTC(year, month - 1, day),
  )
  return `${month}月${day}日 ${weekday}`
}

/** 这一天所在的一周，周一到周日 */
export function weekOf(d: string): string[] {
  const { year, month, day } = parseDate(d)
  const monday = addDays(d, -((new Date(Date.UTC(year, month - 1, day)).getUTCDay() + 6) % 7))
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i))
}

/** 时长：不到 1 分钟写秒，不到 1 小时写分钟，否则写小时和分钟 */
export function formatDuration(ms: number): string {
  const sec = Math.max(1, Math.round(ms / 1000))
  if (sec < 60) return `${sec} 秒`
  const min = Math.round(sec / 60)
  if (min < 60) return `${min} 分钟`
  return `${Math.floor(min / 60)} 小时 ${min % 60} 分`
}
