import { describe, expect, it } from 'vitest'
import { addDays, addMonths, dayOf, formatClock, formatDay, startOfDay } from './tz'

describe('home timezone helpers', () => {
  it('finds the start of a day in the home timezone', () => {
    expect(new Date(startOfDay('2026-12-10', 'Asia/Shanghai')).toISOString()).toBe('2026-12-09T16:00:00.000Z')
    expect(new Date(startOfDay('2026-12-10', 'UTC')).toISOString()).toBe('2026-12-10T00:00:00.000Z')
  })

  it('handles daylight saving days', () => {
    const tz = 'America/New_York'
    // 2026-03-08 夏令时开始，这一天只有 23 小时
    const day = startOfDay('2026-03-09', tz) - startOfDay('2026-03-08', tz)
    expect(day).toBe(23 * 3600_000)
    expect(new Date(startOfDay('2026-03-09', tz)).toISOString()).toBe('2026-03-09T04:00:00.000Z')
  })

  it('tells the day and time of an instant at home, not on the device', () => {
    const t = Date.parse('2026-12-10T17:30:05Z')
    expect(dayOf(t, 'Asia/Shanghai')).toBe('2026-12-11')
    expect(dayOf(t, 'America/New_York')).toBe('2026-12-10')
    expect(formatClock(t, 'Asia/Shanghai')).toBe('01:30:05')
  })

  it('moves days and months', () => {
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
    expect(addDays('2026-03-01', -1)).toBe('2026-02-28')
    expect(addMonths('2026-12', 1)).toBe('2027-01')
    expect(addMonths('2026-01', -1)).toBe('2025-12')
  })

  it('formats a day in Chinese', () => {
    expect(formatDay('2026-12-10')).toBe('12月10日 星期四')
  })
})
