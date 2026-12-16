import type { PaymentCryptoFields } from '@/types/payment'

/** Whether the order carries an on-chain paid amount to display. */
export function hasCryptoPaymentInfo(order: PaymentCryptoFields | null | undefined): boolean {
  return typeof order?.crypto_amount === 'string' && order.crypto_amount.trim() !== ''
}

/** Normalize the network key for display, e.g. "bsc" → "BSC". */
export function normalizeCryptoNetwork(network: string | null | undefined): string {
  return String(network || '').trim().toUpperCase()
}

/** Format the token amount paid, e.g. "1.51 USDT". */
export function formatCryptoPaidAmount(order: PaymentCryptoFields | null | undefined): string {
  if (!hasCryptoPaymentInfo(order)) return ''
  const amount = String(order?.crypto_amount || '').trim()
  const currency = String(order?.crypto_currency || 'USDT').trim().toUpperCase() || 'USDT'
  return `${amount} ${currency}`
}
