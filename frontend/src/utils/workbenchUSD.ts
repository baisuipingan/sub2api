import { getLocale } from '@/i18n'
import type { ChatSearchCharge } from '@/types/workbenchChat'

export function formatWorkbenchUSD(amount: number): string {
  return new Intl.NumberFormat(getLocale(), {
    style: 'currency',
    currency: 'USD',
    currencyDisplay: 'code',
    maximumFractionDigits: 10,
  }).format(amount)
}

export function formatSearchCharge(charge: ChatSearchCharge): string {
  return formatWorkbenchUSD(charge.amount_usd)
}
