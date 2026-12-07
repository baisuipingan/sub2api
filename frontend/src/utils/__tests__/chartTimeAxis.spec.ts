import { describe, expect, it } from 'vitest'
import { categoryTimeTicks, formatChartTimeTitle, isHourlySeries, timeAxisTitle } from '../chartTimeAxis'

describe('chartTimeAxis', () => {
  const hours = ['2026-12-03 00:00', '2026-12-03 04:00', '2026-12-04 00:00']

  it('treats wall-clock hours as an hourly series and leaves dates alone', () => {
    expect(isHourlySeries(hours)).toBe(true)
    expect(isHourlySeries(['2026-12-03', '2026-12-04'])).toBe(false)
    expect(isHourlySeries(['2026-12-03T00:05:00Z'])).toBe(false)
  })

  it('draws only the hour and keeps the full time for the tooltip', () => {
    const ticks = categoryTimeTicks(hours)
    expect(ticks.maxRotation).toBe(0)
    expect(ticks.callback(0)).toBe('00')
    expect(ticks.callback(1)).toBe('04')
    expect(formatChartTimeTitle(hours[2])).toBe('2026-12-04 00:00')
    expect(timeAxisTitle([{ dataIndex: 2 }], hours)).toBe('2026-12-04 00:00')
  })

  it('keeps a non-hourly fallback label', () => {
    const labels = ['2026-12-03T00:05:00Z']
    const ticks = categoryTimeTicks(labels, () => '00:05')
    expect(ticks.callback(0)).toBe('00:05')
  })
})
