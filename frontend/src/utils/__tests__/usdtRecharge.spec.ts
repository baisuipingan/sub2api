import { describe, expect, it } from 'vitest'
import {
  DEFAULT_USDT_RECHARGE_LOCALES,
  isUSDTRechargeVisible,
  normalizeUSDTRechargeLocale,
  normalizeUSDTRechargeLocales,
} from '@/utils/usdtRecharge'
import enCommon from '@/i18n/locales/en/common'
import zhCommon from '@/i18n/locales/zh/common'
import enMisc from '@/i18n/locales/en/misc'
import zhMisc from '@/i18n/locales/zh/misc'
import enAdminSettings from '@/i18n/locales/en/admin/settings'
import zhAdminSettings from '@/i18n/locales/zh/admin/settings'

describe('normalizeUSDTRechargeLocale', () => {
  it.each([
    ['en', 'en'],
    ['EN', 'en'],
    ['en-US', 'en'],
    ['zh', 'zh'],
    ['zh-CN', 'zh'],
    [' ZH_cn ', 'zh'],
  ])('normalizes %s to %s', (input, expected) => {
    expect(normalizeUSDTRechargeLocale(input)).toBe(expected)
  })

  it.each([undefined, null, '', 'fr', 'ja-JP', 123, {}])('rejects unsupported locale %s', (input) => {
    expect(normalizeUSDTRechargeLocale(input)).toBe('')
  })
})

describe('normalizeUSDTRechargeLocales', () => {
  it('defaults to English only', () => {
    expect(DEFAULT_USDT_RECHARGE_LOCALES).toEqual(['en'])
    expect(normalizeUSDTRechargeLocales(undefined)).toEqual(['en'])
    expect(normalizeUSDTRechargeLocales([])).toEqual(['en'])
    expect(normalizeUSDTRechargeLocales(['fr'])).toEqual(['en'])
  })

  it('deduplicates and canonicalizes into en, zh order', () => {
    expect(normalizeUSDTRechargeLocales(['zh', 'en', 'zh-CN', 'fr'])).toEqual(['en', 'zh'])
    expect(normalizeUSDTRechargeLocales('zh, en')).toEqual(['en', 'zh'])
  })

  it('supports Chinese-only visibility', () => {
    expect(normalizeUSDTRechargeLocales(['zh'])).toEqual(['zh'])
  })
})

describe('isUSDTRechargeVisible', () => {
  const baseSettings = {
    usdt_recharge_enabled: true,
    payment_enabled: true,
    payment_balance_disabled: false,
    usdt_recharge_locales: ['en'],
  }

  it('shows the menu in English only with the default locales', () => {
    expect(isUSDTRechargeVisible(baseSettings, 'en')).toBe(true)
    expect(isUSDTRechargeVisible(baseSettings, 'en-US')).toBe(true)
    expect(isUSDTRechargeVisible(baseSettings, 'zh')).toBe(false)
    expect(isUSDTRechargeVisible(baseSettings, 'zh-CN')).toBe(false)
  })

  it('respects configured locales', () => {
    const both = { ...baseSettings, usdt_recharge_locales: ['en', 'zh'] }
    expect(isUSDTRechargeVisible(both, 'en')).toBe(true)
    expect(isUSDTRechargeVisible(both, 'zh')).toBe(true)

    const zhOnly = { ...baseSettings, usdt_recharge_locales: ['zh'] }
    expect(isUSDTRechargeVisible(zhOnly, 'en')).toBe(false)
    expect(isUSDTRechargeVisible(zhOnly, 'zh')).toBe(true)
  })

  it('defaults the locale list to English when missing or invalid', () => {
    expect(isUSDTRechargeVisible({ ...baseSettings, usdt_recharge_locales: undefined }, 'en')).toBe(true)
    expect(isUSDTRechargeVisible({ ...baseSettings, usdt_recharge_locales: [] }, 'zh')).toBe(false)
    expect(isUSDTRechargeVisible({ ...baseSettings, usdt_recharge_locales: ['fr'] }, 'en')).toBe(true)
  })

  it('requires the feature switch, payment enabled, and balance recharge not disabled', () => {
    expect(isUSDTRechargeVisible({ ...baseSettings, usdt_recharge_enabled: false }, 'en')).toBe(false)
    expect(isUSDTRechargeVisible({ ...baseSettings, usdt_recharge_enabled: undefined }, 'en')).toBe(false)
    expect(isUSDTRechargeVisible({ ...baseSettings, payment_enabled: false }, 'en')).toBe(false)
    expect(isUSDTRechargeVisible({ ...baseSettings, payment_balance_disabled: true }, 'en')).toBe(false)
    expect(isUSDTRechargeVisible(null, 'en')).toBe(false)
    expect(isUSDTRechargeVisible(undefined, 'en')).toBe(false)
  })
})

describe('USDT recharge locale copy', () => {
  it('uses localized menu labels', () => {
    expect(enCommon.nav.usdtRecharge).toBe('USDT Recharge')
    expect(zhCommon.nav.usdtRecharge).toBe('USDT充值')
    expect(enMisc.usdtRecharge.title).toBe('USDT Recharge')
    expect(zhMisc.usdtRecharge.title).toBe('USDT充值')
  })

  it('explains the standalone USDT menu and locale visibility in the GM Pay provider guide', () => {
    expect(enAdminSettings.settings.payment.gmpayGuideNote).toContain('USDT Recharge')
    expect(enAdminSettings.settings.payment.gmpayGuideNote).toContain('USDT充值')
    expect(enAdminSettings.settings.payment.gmpayGuideNote).toContain('selected languages')
    expect(zhAdminSettings.settings.payment.gmpayGuideNote).toContain('USDT充值')
    expect(zhAdminSettings.settings.payment.gmpayGuideNote).toContain('可见语言')
  })

  it('keeps user-facing USDT copy free of gateway and internal implementation details', () => {
    const strings = (value: unknown): string[] => {
      if (typeof value === 'string') return [value]
      if (value && typeof value === 'object') return Object.values(value).flatMap(strings)
      return []
    }
    const userCopy = [
      ...strings(enMisc.usdtRecharge),
      enMisc.payment.qr.usdtWaitingHint,
      ...strings(zhMisc.usdtRecharge),
      zhMisc.payment.qr.usdtWaitingHint,
    ]
    for (const copy of userCopy) {
      expect(copy).not.toContain('GM Pay')
      expect(copy).not.toContain('矿工费')
      expect(copy).not.toContain('收银台')
      expect(copy).not.toContain('cashier')
      expect(copy).not.toContain('TRON')
      expect(copy).not.toContain('Solana')
    }
  })
})
