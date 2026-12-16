import { describe, expect, it } from 'vitest'
import {
  formatCryptoPaidAmount,
  hasCryptoPaymentInfo,
  normalizeCryptoNetwork,
} from '@/components/payment/crypto'

describe('crypto payment display helpers', () => {
  it('detects whether an order carries an on-chain paid amount', () => {
    expect(hasCryptoPaymentInfo({ crypto_amount: '1.51' })).toBe(true)
    expect(hasCryptoPaymentInfo({ crypto_amount: '  ' })).toBe(false)
    expect(hasCryptoPaymentInfo({})).toBe(false)
    expect(hasCryptoPaymentInfo(null)).toBe(false)
  })

  it('formats the paid token amount with a default USDT symbol', () => {
    expect(formatCryptoPaidAmount({ crypto_amount: '1.51', crypto_currency: 'usdt' })).toBe('1.51 USDT')
    expect(formatCryptoPaidAmount({ crypto_amount: '1.51' })).toBe('1.51 USDT')
    expect(formatCryptoPaidAmount({ crypto_amount: '1.51', crypto_currency: 'TRX' })).toBe('1.51 TRX')
    expect(formatCryptoPaidAmount({})).toBe('')
  })

  it('normalizes network keys to uppercase for display', () => {
    expect(normalizeCryptoNetwork('bsc')).toBe('BSC')
    expect(normalizeCryptoNetwork(' tron ')).toBe('TRON')
    expect(normalizeCryptoNetwork(undefined)).toBe('')
  })
})
