import type { PublicSettings } from '@/types'
import { FeatureFlags, resolveFeatureFlag } from './featureFlags'
import { isUSDTRechargeVisible } from './usdtRecharge'

type RechargeTarget = { path: string } | { url: string }

export function resolveRechargeTarget(
  settings: Partial<PublicSettings> | null | undefined,
  locale?: string | null,
): RechargeTarget | undefined {
  // A valid custom recharge link always wins.
  if (settings?.recharge_link_mode === 'custom') {
    const custom = parseRechargeTarget(settings.recharge_custom_url)
    if (custom) return custom
  }
  // Prefer the regular recharge page when it is usable.
  if (settings?.payment_balance_disabled !== true && resolveFeatureFlag(settings, FeatureFlags.payment)) {
    return { path: '/purchase' }
  }
  // USDT-only sites fall back to the standalone USDT recharge page when it is
  // visible for the current locale. Callers that do not have a locale fall back
  // to the raw switch (e.g. generic link helpers/tests).
  const usdtAvailable = locale === undefined || locale === null
    ? settings?.usdt_recharge_enabled === true
    : isUSDTRechargeVisible(settings, locale)
  if (usdtAvailable) return { path: '/usdt-recharge' }
}

export function parseRechargeTarget(value: string | undefined): RechargeTarget | undefined {
  const target = value?.trim()
  if (!target || /[\\\s\p{Cc}]/u.test(target)) return
  if (target.startsWith('/')) {
    if (!target.startsWith('//')) return { path: target }
    return
  }
  if (!/^https?:\/\/[^/]/i.test(target)) return
  try {
    const url = new URL(target)
    if (!url.hostname || url.username || url.password) return
    return { url: url.href }
  } catch {
    return
  }
}
