import { describe, expect, it } from 'vitest'
import { beijingToday, formatDuration, formatGb, formatSize, parseModelInput, percent } from '../rawdata/shared'

describe('rawdata shared helpers', () => {
  it('parseModelInput splits on all separators, dedupes and keeps invalid IDs apart', () => {
    expect(parseModelInput('a, b\nb；c d*  ，c;bad model?')).toEqual({
      valid: ['a', 'b', 'c', 'bad'],
      invalid: ['d*', 'model?'],
    })
    expect(parseModelInput('   ')).toEqual({ valid: [], invalid: [] })
    expect(parseModelInput('openai/gpt-6:latest@2026')).toEqual({ valid: ['openai/gpt-6:latest@2026'], invalid: [] })
  })

  it('formats sizes, durations and percentages', () => {
    expect(formatSize(0)).toBe('0 B')
    expect(formatSize(3_200_000)).toBe('3.2 MB')
    expect(formatSize(10e9)).toBe('10 GB')
    expect(formatGb(2.5e9)).toBe('2.5')
    expect(formatGb(0)).toBe('0')
    expect(formatDuration(59)).toBe('59s')
    expect(formatDuration(125)).toBe('2m 05s')
    expect(formatDuration(3_900)).toBe('1h 05m')
    expect(formatDuration(Number.POSITIVE_INFINITY)).toBe('-')
    expect(percent(1, 3)).toBe(33)
    expect(percent(5, 0)).toBe(0)
    expect(percent(20, 10)).toBe(100)
  })

  it('beijingToday uses the Asia/Shanghai calendar date', () => {
    expect(beijingToday(new Date('2026-12-10T16:30:00Z'))).toBe('2026-12-11')
    expect(beijingToday(new Date('2026-12-10T15:59:00Z'))).toBe('2026-12-10')
  })
})
