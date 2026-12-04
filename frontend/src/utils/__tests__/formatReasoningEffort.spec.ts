import { describe, expect, it } from 'vitest'
import { i18n, loadLocaleMessages } from '@/i18n'
import {
  formatReasoningEffort,
  formatReasoningEffortMapping,
  reasoningEffortValuesEqual,
} from '@/utils/format'

describe('formatReasoningEffort', () => {
  it('title-cases known effort values', () => {
    expect(formatReasoningEffort('max')).toBe('Max')
    expect(formatReasoningEffort('x-high')).toBe('XHigh')
    expect(formatReasoningEffort(null)).toBe('-')
    expect(formatReasoningEffort('none')).toBe('None')
    expect(formatReasoningEffort('minimal')).toBe('Minimal')
  })
})

describe('formatReasoningEffortMapping', () => {
  it.each([['en', 'Unspecified'], ['zh', '未指定']] as const)(
    'shows the defaulted request and its forwarded value in %s', async (locale, label) => {
      const previous = i18n.global.locale.value
      try {
        await loadLocaleMessages(locale)
        i18n.global.locale.value = locale
        expect(formatReasoningEffortMapping('unspecified', 'high')).toBe(`${label} → High`)
        expect(formatReasoningEffortMapping('unspecified', 'minimal')).toBe(`${label} → Minimal`)
      } finally {
        i18n.global.locale.value = previous
      }
    },
  )
  it('shows a single value when requested and forwarded match', () => {
    expect(formatReasoningEffortMapping('max', 'max')).toBe('Max')
    expect(formatReasoningEffortMapping(null, 'high')).toBe('High')
  })

  it('shows requested then forwarded when mapping changed the value', () => {
    expect(formatReasoningEffortMapping('max', 'xhigh')).toBe('Max → XHigh')
    expect(formatReasoningEffortMapping('high', 'medium')).toBe('High → Medium')
  })
})

describe('reasoningEffortValuesEqual', () => {
  it('treats x-high aliases as equal', () => {
    expect(reasoningEffortValuesEqual('x-high', 'xhigh')).toBe(true)
    expect(reasoningEffortValuesEqual('max', 'xhigh')).toBe(false)
  })
})
