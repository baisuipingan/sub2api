import type { PublicSettings } from '@/types'
import { FeatureFlags, resolveFeatureFlag } from './featureFlags'

type RechargeTarget = { path: string } | { url: string }

export function resolveRechargeTarget(settings: Partial<PublicSettings> | null | undefined): RechargeTarget | undefined {
  if (settings?.recharge_link_mode === 'custom') {
    const custom = parseRechargeTarget(settings.recharge_custom_url)
    if (custom) return custom
  }
  if (settings?.payment_balance_disabled !== true && resolveFeatureFlag(settings, FeatureFlags.payment)) {
    return { path: '/purchase' }
  }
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
