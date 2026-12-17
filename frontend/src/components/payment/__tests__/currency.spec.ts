import { describe, expect, it } from 'vitest'
import { calculateRechargePayAmount, currencySymbol, formatPaymentAmount } from '../currency'

describe('formatPaymentAmount', () => {
  it('uses the currency default fraction digits', () => {
    expect(formatPaymentAmount(100, 'JPY', 'en-US')).not.toContain('.00')
    expect(formatPaymentAmount(100, 'KRW', 'en-US')).not.toContain('.00')
    expect(formatPaymentAmount(100, 'HKD', 'en-US')).toContain('.00')
  })
})

describe('currencySymbol', () => {
  it('maps common payment currencies and falls back safely', () => {
    expect(currencySymbol('USD')).toBe('$')
    expect(currencySymbol('cny')).toBe('¥')
    expect(currencySymbol('EUR')).toBe('€')
    expect(currencySymbol('')).toBe('¥')
    expect(currencySymbol('XYZ')).toBe('XYZ')
  })
})

describe('calculateRechargePayAmount', () => {
  it('rounds the fee up in minor units exactly like the backend', () => {
    expect(calculateRechargePayAmount(11, 5, 'USD')).toEqual({ feeAmount: 0.55, totalAmount: 11.55 })
    expect(calculateRechargePayAmount(71.43, 2.5, 'CNY')).toEqual({ feeAmount: 1.79, totalAmount: 73.22 })
    expect(calculateRechargePayAmount(100, 2, 'CNY')).toEqual({ feeAmount: 2, totalAmount: 102 })
  })

  it('handles two-decimal fee rates without float drift', () => {
    expect(calculateRechargePayAmount(11, 0.29, 'USD')).toEqual({ feeAmount: 0.04, totalAmount: 11.04 })
    expect(calculateRechargePayAmount(11, 1.15, 'USD')).toEqual({ feeAmount: 0.13, totalAmount: 11.13 })
    expect(calculateRechargePayAmount(11, 2.3, 'USD')).toEqual({ feeAmount: 0.26, totalAmount: 11.26 })
  })

  it('returns the base amount when the fee rate is zero or invalid', () => {
    expect(calculateRechargePayAmount(11, 0, 'USD')).toEqual({ feeAmount: 0, totalAmount: 11 })
    expect(calculateRechargePayAmount(0, 5, 'USD')).toEqual({ feeAmount: 0, totalAmount: 0 })
  })
})
