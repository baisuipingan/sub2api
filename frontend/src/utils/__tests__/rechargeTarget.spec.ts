import { describe, expect, it } from 'vitest'
import { resolveRechargeTarget } from '@/utils/rechargeTarget'

const usdtOnly = {
  payment_enabled: false,
  payment_balance_disabled: false,
  usdt_recharge_enabled: true,
  usdt_recharge_locales: ['en'],
}

describe('resolveRechargeTarget', () => {
  it('keeps a valid custom recharge link as the highest priority', () => {
    expect(
      resolveRechargeTarget(
        {
          ...usdtOnly,
          payment_enabled: true,
          recharge_link_mode: 'custom',
          recharge_custom_url: '/redeem?from=dashboard',
        },
        'en',
      ),
    ).toEqual({ path: '/redeem?from=dashboard' })
  })

  it('uses the regular recharge page when regular payment is usable', () => {
    expect(
      resolveRechargeTarget(
        { payment_enabled: true, payment_balance_disabled: false, usdt_recharge_enabled: true, usdt_recharge_locales: ['en'] },
        'en',
      ),
    ).toEqual({ path: '/purchase' })
  })

  it('falls back to the standalone USDT page when only USDT is enabled', () => {
    expect(resolveRechargeTarget(usdtOnly, 'en')).toEqual({ path: '/usdt-recharge' })
    // A disabled regular balance recharge should not block the USDT shortcut.
    expect(resolveRechargeTarget({ ...usdtOnly, payment_enabled: true, payment_balance_disabled: true }, 'en')).toEqual({
      path: '/usdt-recharge',
    })
  })

  it('respects USDT locale visibility for the quick recharge entry', () => {
    expect(resolveRechargeTarget(usdtOnly, 'zh')).toBeUndefined()
    expect(resolveRechargeTarget({ ...usdtOnly, usdt_recharge_locales: ['en', 'zh'] }, 'zh')).toEqual({
      path: '/usdt-recharge',
    })
  })

  it('returns undefined when no recharge channel is usable', () => {
    expect(resolveRechargeTarget({ payment_enabled: false, usdt_recharge_enabled: false }, 'en')).toBeUndefined()
    expect(
      resolveRechargeTarget({ payment_enabled: true, payment_balance_disabled: true, usdt_recharge_enabled: false }, 'en'),
    ).toBeUndefined()
  })
})
