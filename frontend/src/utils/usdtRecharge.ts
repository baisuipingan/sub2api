/**
 * Standalone USDT recharge visibility helpers.
 *
 * USDT recharge is independent from the regular payment method menu:
 * - Opt-in via `usdt_recharge_enabled` (default false).
 * - Requires the payment system to be enabled and balance recharge not to be
 *   disabled (`payment_enabled`, `payment_balance_disabled`).
 * - Only visible in the configured locales (`usdt_recharge_locales`, default
 *   `["en"]`). The menu label is localized: "USDT Recharge" in English,
 *   "USDT充值" in Chinese.
 */
import type { PublicSettings } from '@/types'

export type USDTRechargeLocale = 'en' | 'zh'

export const DEFAULT_USDT_RECHARGE_LOCALES: readonly USDTRechargeLocale[] = ['en'] as const

const SUPPORTED_USDT_RECHARGE_LOCALES: readonly USDTRechargeLocale[] = ['en', 'zh'] as const

export type USDTRechargeSettings = Partial<Pick<
  PublicSettings,
  'usdt_recharge_enabled' | 'usdt_recharge_locales' | 'payment_enabled' | 'payment_balance_disabled'
>>

/** Normalize any locale tag (en, en-US, zh-CN, ZH) to its base locale code. */
export function normalizeUSDTRechargeLocale(raw: unknown): USDTRechargeLocale | '' {
  if (typeof raw !== 'string') return ''
  const base = raw.trim().toLowerCase().split(/[-_]/)[0]
  if (base === 'en' || base === 'zh') return base
  return ''
}

/**
 * Normalize the configured locale list into canonical order (`en`, `zh`) with
 * deduplication. Missing, invalid, or empty input falls back to `["en"]`,
 * matching the backend default.
 */
export function normalizeUSDTRechargeLocales(raw: unknown): USDTRechargeLocale[] {
  const candidates: unknown[] = Array.isArray(raw)
    ? raw
    : typeof raw === 'string'
      ? raw.split(',')
      : []
  const selected = new Set<USDTRechargeLocale>()
  for (const candidate of candidates) {
    const locale = normalizeUSDTRechargeLocale(candidate)
    if (locale) selected.add(locale)
  }
  const normalized = SUPPORTED_USDT_RECHARGE_LOCALES.filter(locale => selected.has(locale))
  return normalized.length > 0 ? normalized : [...DEFAULT_USDT_RECHARGE_LOCALES]
}

/**
 * Whether the standalone USDT recharge menu/page should be visible for the
 * given UI locale. Missing/unloaded settings always resolve to false (opt-in).
 */
export function isUSDTRechargeVisible(
  settings: USDTRechargeSettings | null | undefined,
  locale: string | null | undefined,
): boolean {
  if (!settings) return false
  if (settings.usdt_recharge_enabled !== true) return false
  if (settings.payment_enabled !== true) return false
  if (settings.payment_balance_disabled === true) return false
  const baseLocale = normalizeUSDTRechargeLocale(locale)
  if (!baseLocale) return false
  return normalizeUSDTRechargeLocales(settings.usdt_recharge_locales).includes(baseLocale)
}
