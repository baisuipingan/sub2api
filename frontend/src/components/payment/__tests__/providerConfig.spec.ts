import { describe, expect, it } from 'vitest'
import {
  METHOD_ORDER,
  PAYMENT_CURRENCY_OPTIONS,
  PROVIDER_CALLBACK_PATHS,
  PROVIDER_CONFIG_FIELDS,
  PROVIDER_SUPPORTED_TYPES,
  WEBHOOK_PATHS,
  isBuiltInAlipayMethod,
  isBuiltInWxpayMethod,
  isGMpayProvider,
  isProviderEnabledByTypes,
  parseEasyPayCustomMethods,
  serializeEasyPayCustomMethods,
} from '@/components/payment/providerConfig'

function findField(providerKey: string, key: string) {
  const fields = PROVIDER_CONFIG_FIELDS[providerKey] || []
  return fields.find(field => field.key === key)
}

describe('PROVIDER_CONFIG_FIELDS.wxpay', () => {
  it('keeps admin form validation aligned with backend-required credentials', () => {
    expect(findField('wxpay', 'publicKeyId')?.optional).toBeFalsy()
    expect(findField('wxpay', 'certSerial')?.optional).toBeFalsy()
  })

  it('only keeps the simplified visible credential set in the admin form', () => {
    expect(findField('wxpay', 'mpAppId')).toBeUndefined()
    expect(findField('wxpay', 'h5AppName')).toBeUndefined()
    expect(findField('wxpay', 'h5AppUrl')).toBeUndefined()
  })
})

describe('PROVIDER_CONFIG_FIELDS.airwallex', () => {
  it('adds currency config with CNY as the default', () => {
    const currency = findField('airwallex', 'currency')

    expect(currency?.defaultValue).toBe('CNY')
    expect(currency?.hintKey).toBe('admin.settings.payment.field_paymentCurrencyHint')
    expect(currency?.options).toBe(PAYMENT_CURRENCY_OPTIONS)
  })

  it('marks accountId as optional and explains when it can be left blank', () => {
    const accountId = findField('airwallex', 'accountId')

    expect(accountId?.optional).toBe(true)
    expect(accountId?.clearable).toBe(true)
    expect(accountId?.hintKey).toBe('admin.settings.payment.field_accountIdHint')
  })

  it('explains that apiBase must match the Airwallex key environment', () => {
    expect(findField('airwallex', 'apiBase')?.hintKey).toBe('admin.settings.payment.field_airwallexApiBaseHint')
  })
})

describe('PROVIDER_CONFIG_FIELDS.stripe', () => {
  it('adds currency config with CNY as the default', () => {
    const currency = findField('stripe', 'currency')

    expect(currency?.defaultValue).toBe('CNY')
    expect(currency?.hintKey).toBe('admin.settings.payment.field_paymentCurrencyHint')
    expect(currency?.options).toBe(PAYMENT_CURRENCY_OPTIONS)
  })
})

describe('GM Pay (USDT) provider config', () => {
  it('supports usdt for GM Pay while keeping usdt out of the regular payment menu order', () => {
    expect(PROVIDER_SUPPORTED_TYPES.gmpay).toEqual(['usdt'])
    expect(isGMpayProvider('gmpay')).toBe(true)
    expect(isGMpayProvider('alipay')).toBe(false)
    expect(METHOD_ORDER).not.toContain('usdt')
    expect([...METHOD_ORDER]).toEqual([
      'alipay',
      'alipay_direct',
      'wxpay',
      'wxpay_direct',
      'stripe',
      'airwallex',
    ])
  })

  it('defines required GM Pay credentials and an optional clearable cashier origin', () => {
    expect(PROVIDER_CONFIG_FIELDS.gmpay.map(field => field.key)).toEqual([
      'apiBase',
      'pid',
      'secretKey',
      'currency',
      'cashierOrigin',
    ])
    expect(findField('gmpay', 'pid')?.label).toBe('PID')
    expect(findField('gmpay', 'secretKey')?.sensitive).toBe(true)
    expect(findField('gmpay', 'apiBase')?.optional).toBeFalsy()
    expect(findField('gmpay', 'pid')?.optional).toBeFalsy()
    expect(findField('gmpay', 'secretKey')?.optional).toBeFalsy()
    expect(findField('gmpay', 'cashierOrigin')?.optional).toBe(true)
    expect(findField('gmpay', 'cashierOrigin')?.clearable).toBe(true)
    expect(findField('gmpay', 'apiBase')?.hintKey).toBe('admin.settings.payment.field_gmpayApiBaseHint')
    expect(findField('gmpay', 'currency')?.defaultValue).toBe('CNY')
    expect(findField('gmpay', 'currency')?.options?.map(option => option.value)).toEqual(['CNY', 'USD'])
    expect(findField('gmpay', 'currency')?.hintKey).toBe('admin.settings.payment.field_gmpayCurrencyHint')
    expect(findField('gmpay', 'cashierOrigin')?.hintKey).toBe('admin.settings.payment.field_gmpayCashierOriginHint')
  })

  it('registers the GM Pay webhook and callback paths', () => {
    expect(WEBHOOK_PATHS.gmpay).toBe('/api/v1/payment/webhook/gmpay')
    expect(PROVIDER_CALLBACK_PATHS.gmpay).toEqual({
      notifyUrl: '/api/v1/payment/webhook/gmpay',
      returnUrl: '/payment/result',
    })
  })

  it('does not drive GM Pay enablement from regular payment types', () => {
    expect(isProviderEnabledByTypes('gmpay', ['usdt'])).toBe(false)
    expect(isProviderEnabledByTypes('gmpay', ['alipay', 'wxpay'])).toBe(false)
    expect(isProviderEnabledByTypes('alipay', ['alipay'])).toBe(true)
    expect(isProviderEnabledByTypes('alipay', ['usdt'])).toBe(false)
  })
})

describe('EasyPay custom methods config', () => {
  it('parses customMethods from the JSON string stored in provider config', () => {
    expect(parseEasyPayCustomMethods(
      '[{"type":"ldc","upstreamType":"epay","displayName":"LDC"},{"type":"usdt_trc20","upstreamType":"usdt","displayName":"USDT-TRC20"}]',
    )).toEqual([
      { type: 'ldc', upstreamType: 'epay', displayName: 'LDC' },
      { type: 'usdt_trc20', upstreamType: 'usdt', displayName: 'USDT-TRC20' },
    ])
  })

  it('serializes non-empty custom methods into the config string format', () => {
    expect(serializeEasyPayCustomMethods([
      { type: 'ldc', upstreamType: 'epay', displayName: 'LDC' },
      { type: '  ', upstreamType: 'ignored', displayName: 'Ignored' },
      { type: 'usdt_trc20', upstreamType: 'usdt', displayName: '' },
    ])).toBe('[{"type":"ldc","upstreamType":"epay","displayName":"LDC"},{"type":"usdt_trc20","upstreamType":"usdt","displayName":""}]')
  })

  it('returns an empty string for invalid or empty custom methods', () => {
    expect(parseEasyPayCustomMethods('not-json')).toEqual([])
    expect(serializeEasyPayCustomMethods([{ type: '', upstreamType: 'epay', displayName: 'LDC' }])).toBe('')
  })
})

describe('built-in payment method helpers', () => {
  it('only treats exact built-in aliases as Alipay or WeChat Pay', () => {
    expect(isBuiltInAlipayMethod('alipay')).toBe(true)
    expect(isBuiltInAlipayMethod('alipay_direct')).toBe(true)
    expect(isBuiltInAlipayMethod('card_alipay')).toBe(false)

    expect(isBuiltInWxpayMethod('wxpay')).toBe(true)
    expect(isBuiltInWxpayMethod('wxpay_direct')).toBe(true)
    expect(isBuiltInWxpayMethod('card_wxpay')).toBe(false)
  })
})
