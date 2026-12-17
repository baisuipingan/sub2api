export const DEFAULT_PAYMENT_CURRENCY = 'CNY'

const PAYMENT_CURRENCY_SYMBOLS: Record<string, string> = {
  USD: '$',
  CNY: '¥',
  RMB: '¥',
  EUR: '€',
  GBP: '£',
  JPY: '¥',
  HKD: 'HK$',
  TWD: 'NT$',
  KRW: '₩',
  AUD: 'A$',
  CAD: 'C$',
  SGD: 'S$',
  NZD: 'NZ$',
  MOP: 'MOP$',
  MYR: 'RM',
  THB: '฿',
  PHP: '₱',
  INR: '₹',
}

export function normalizePaymentCurrency(currency?: string | null): string {
  const normalized = String(currency || '').trim().toUpperCase()
  return /^[A-Z]{3}$/.test(normalized) ? normalized : DEFAULT_PAYMENT_CURRENCY
}

export function currencySymbol(currency?: string | null): string {
  const normalized = normalizePaymentCurrency(currency)
  return PAYMENT_CURRENCY_SYMBOLS[normalized] || normalized
}

export function paymentCurrencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

export function formatPaymentAmount(amount: number, currency?: string | null, locale?: string): string {
  const normalized = normalizePaymentCurrency(currency)
  const fractionDigits = paymentCurrencyFractionDigits(normalized)
  try {
    return new Intl.NumberFormat(locale || undefined, {
      style: 'currency',
      currency: normalized,
      currencyDisplay: 'narrowSymbol',
      minimumFractionDigits: fractionDigits,
      maximumFractionDigits: fractionDigits,
    }).format(Number.isFinite(amount) ? amount : 0)
  } catch {
    return `${normalized} ${(Number.isFinite(amount) ? amount : 0).toFixed(fractionDigits)}`
  }
}

/**
 * Calculate the gateway fee and final payable amount in integer minor units so
 * the result matches the backend's decimal RoundUp calculation exactly.
 * payBase is the gateway base amount (after discount, before fee); feeRate is
 * a percentage with at most two decimal places (e.g. 0.29 or 5).
 */
export function calculateRechargePayAmount(
  payBase: number,
  feeRate: number,
  currency?: string | null,
): { feeAmount: number; totalAmount: number } {
  const normalized = normalizePaymentCurrency(currency)
  const scale = 10 ** paymentCurrencyFractionDigits(normalized)
  const baseMinor = Math.round((Number.isFinite(payBase) && payBase > 0 ? payBase : 0) * scale)
  if (baseMinor <= 0) return { feeAmount: 0, totalAmount: 0 }
  if (!Number.isFinite(feeRate) || feeRate <= 0) {
    return { feeAmount: 0, totalAmount: baseMinor / scale }
  }
  // feeRate has at most 2 decimals: represent it in hundredths of a percent.
  const rateHundredths = Math.round(feeRate * 100)
  // fee (minor units) = ceil(payBase * feeRate / 100 * scale)
  //                   = ceil(baseMinor * rateHundredths / 10000)
  const feeMinor = Math.ceil((baseMinor * rateHundredths) / 10000)
  return {
    feeAmount: feeMinor / scale,
    totalAmount: (baseMinor + feeMinor) / scale,
  }
}
