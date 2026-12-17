import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { flushPromises, shallowMount } from '@vue/test-utils'
import USDTRechargeView from '../USDTRechargeView.vue'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import { PAYMENT_RECOVERY_STORAGE_KEY } from '@/components/payment/paymentFlow'
import { formatPaymentAmount } from '@/components/payment/currency'
import { formatBalanceRechargeMultiplier } from '@/utils/rechargeBonus'
import type { USDTRechargeConfig } from '@/types/payment'

const getUSDTRechargeConfig = vi.hoisted(() => vi.fn())
const createUSDTRechargeOrder = vi.hoisted(() => vi.fn())
const openCashierPage = vi.hoisted(() => vi.fn(() => 'new_tab'))
const refreshUser = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const showError = vi.hoisted(() => vi.fn())
const isMobileDevice = vi.hoisted(() => vi.fn(() => false))
const translate = vi.hoisted(() => vi.fn((key: string) => (
  key === 'payment.errors.USDT_RECHARGE_DISABLED' ? 'USDT recharge is disabled.' : key
)))
const localeState = vi.hoisted(() => ({ value: 'en' }))
const appSettingsState = vi.hoisted(() => ({
  value: {
    payment_enabled: true,
    payment_balance_disabled: false,
  } as Record<string, unknown>,
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: translate,
      locale: localeState,
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: {
      username: 'usdt-user',
      balance: 12.5,
    },
    refreshUser,
  }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showError,
    showSuccess: vi.fn(),
    showWarning: vi.fn(),
    showInfo: vi.fn(),
    publicSettingsLoaded: true,
    get cachedPublicSettings() {
      return appSettingsState.value
    },
  }),
}))

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getUSDTRechargeConfig,
    createUSDTRechargeOrder,
  },
}))

vi.mock('@/utils/device', () => ({
  isMobileDevice,
}))

vi.mock('@/components/payment/paymentFlow', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/components/payment/paymentFlow')>()
  return {
    ...actual,
    openCashierPage,
  }
})

const PaymentStatusPanelStub = defineComponent({
  name: 'PaymentStatusPanel',
  props: [
    'orderId',
    'amount',
    'payAmount',
    'qrCode',
    'expiresAt',
    'paymentType',
    'payUrl',
    'orderType',
    'currency',
    'outTradeNo',
    'mobileAlipayDeepLink',
  ],
  emits: ['done', 'success', 'settled'],
  template: '<div data-testid="usdt-status-panel" />',
})

function configFixture(overrides: Partial<USDTRechargeConfig> = {}): USDTRechargeConfig {
  const min = overrides.min_amount ?? 10
  const max = overrides.max_amount ?? 5000
  return {
    enabled: true,
    available: true,
    visible_locales: ['en'],
    min_amount: min,
    max_amount: max,
    site_min_amount: overrides.site_min_amount ?? min,
    site_max_amount: overrides.site_max_amount ?? max,
    channel_min_amount: overrides.channel_min_amount ?? 0,
    channel_max_amount: overrides.channel_max_amount ?? 0,
    daily_limit: 50000,
    order_timeout_minutes: 30,
    balance_recharge_multiplier: 7.2,
    recharge_fee_rate: 0,
    recharge_bonus_tiers: [],
    recharge_bonus_mode: 'bonus',
    recharge_bonus_notice: '',
    help_text: '',
    help_image_url: '',
    currency: 'CNY',
    ...overrides,
  }
}

function orderFixture(overrides: Record<string, unknown> = {}) {
  return {
    order_id: 777,
    amount: 100,
    pay_amount: 100,
    fee_rate: 0,
    bonus_amount: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'usdt',
    out_trade_no: 'usdt_777',
    pay_url: 'https://pay.example.com/cashier/trade-777',
    resume_token: 'resume-usdt-777',
    currency: 'CNY',
    payment_mode: '',
    ...overrides,
  }
}

function recoverySnapshot(overrides: Record<string, unknown> = {}) {
  return {
    orderId: 777,
    amount: 100,
    qrCode: '',
    expiresAt: '2099-01-01T00:10:00.000Z',
    paymentType: 'usdt',
    payUrl: 'https://pay.example.com/cashier/trade-777',
    outTradeNo: 'usdt_777',
    clientSecret: '',
    intentId: '',
    currency: 'CNY',
    countryCode: '',
    paymentEnv: '',
    payAmount: 100,
    orderType: 'balance',
    paymentMode: '',
    resumeToken: 'resume-usdt-777',
    createdAt: Date.UTC(2099, 0, 1, 0, 0, 0),
    ...overrides,
  }
}

async function mountView() {
  const wrapper = shallowMount(USDTRechargeView, {
    global: {
      stubs: {
        PaymentStatusPanel: PaymentStatusPanelStub,
        Teleport: true,
        Transition: false,
        RouterLink: { template: '<a><slot /></a>' },
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

async function setAmount(wrapper: Awaited<ReturnType<typeof mountView>>, amount: number) {
  wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', amount)
  await flushPromises()
}

async function submit(wrapper: Awaited<ReturnType<typeof mountView>>) {
  await wrapper.get('[data-testid="usdt-recharge-submit"]').trigger('click')
  await flushPromises()
  await flushPromises()
}

describe('USDTRechargeView', () => {
  beforeEach(() => {
    vi.useRealTimers()
    getUSDTRechargeConfig.mockReset().mockResolvedValue({ data: configFixture() })
    createUSDTRechargeOrder.mockReset()
    openCashierPage.mockReset().mockReturnValue('new_tab')
    refreshUser.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    isMobileDevice.mockReset().mockReturnValue(false)
    translate.mockClear()
    localeState.value = 'en'
    appSettingsState.value = { payment_enabled: true, payment_balance_disabled: false }
    window.localStorage.clear()
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('renders the standalone USDT page controls, method notice, bonus notice and help', async () => {
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture({
        balance_recharge_multiplier: 7.2,
        recharge_bonus_tiers: [{ min_amount: 100, bonus_percent: 20 }],
        recharge_bonus_notice: '**Limited promo**',
        help_text: '## USDT help\n\nChoose a network in the cashier.',
        help_image_url: 'https://example.com/usdt-help.png',
      }),
    })
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="usdt-recharge-title"]').text()).toBe('usdtRecharge.title')
    expect(wrapper.get('[data-testid="usdt-recharge-method"]').text()).toContain('usdtRecharge.methodTitle')
    expect(wrapper.get('[data-testid="usdt-recharge-method"]').text()).toContain('usdtRecharge.cashierAmountNotice')
    expect(wrapper.get('[data-testid="recharge-bonus-notice"]').html()).toContain('<strong>Limited promo</strong>')

    const amountInput = wrapper.getComponent(AmountInput)
    expect(amountInput.props('amounts')).toEqual([10, 20, 50, 100, 200, 500, 1000, 2000, 5000])
    expect(amountInput.props('min')).toBe(10)
    expect(amountInput.props('max')).toBe(5000)
    expect(amountInput.props('multiplier')).toBe(7.2)
    expect(amountInput.props('currency')).toBe('CNY')
    expect(amountInput.props('bonusTiers')).toEqual([{ min_amount: 100, bonus_percent: 20 }])

    const help = wrapper.get('[data-testid="usdt-recharge-help"]')
    expect(help.get('.markdown-body').get('h2').text()).toBe('USDT help')
    expect(help.get('img').attributes('src')).toBe('https://example.com/usdt-help.png')
  })

  it('shows fee, bonus, actual pay and credited balance using the regular recharge quote logic', async () => {
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture({
        balance_recharge_multiplier: 7.2,
        recharge_fee_rate: 2,
        recharge_bonus_tiers: [{ min_amount: 100, bonus_percent: 20 }],
        recharge_bonus_mode: 'bonus',
      }),
    })
    const wrapper = await mountView()
    await setAmount(wrapper, 100)

    // Bonus mode: pay base 100 + 2% fee = 102 CNY; credited = 100 * 7.2 * 1.2 = 864 USD.
    const text = wrapper.text()
    expect(text).toContain(formatPaymentAmount(100, 'CNY', 'en'))
    expect(wrapper.get('[data-testid="usdt-recharge-fee-row"]').text()).toContain(formatPaymentAmount(2, 'CNY', 'en'))
    expect(wrapper.get('[data-testid="usdt-recharge-actual-pay-row"]').text()).toContain(formatPaymentAmount(102, 'CNY', 'en'))
    expect(wrapper.get('[data-testid="usdt-recharge-bonus-row"]').text()).toContain('+$144.00')
    expect(wrapper.get('[data-testid="usdt-recharge-credited-row"]').text()).toContain('$864.00')
    expect(translate).toHaveBeenCalledWith('payment.rechargeRatePreview', {
      currency: 'CNY',
      usd: formatBalanceRechargeMultiplier(7.2),
    })
  })

  it('supports USD-denominated USDT recharge (1 USDT = 1 USD sites)', async () => {
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture({
        currency: 'USD',
        balance_recharge_multiplier: 1,
        min_amount: 10,
        max_amount: 5000,
      }),
    })
    createUSDTRechargeOrder.mockResolvedValue({
      data: orderFixture({ currency: 'USD', amount: 10, pay_amount: 10 }),
    })
    const wrapper = await mountView()

    const amountInput = wrapper.getComponent(AmountInput)
    expect(amountInput.props('currency')).toBe('USD')

    await setAmount(wrapper, 10)
    expect(wrapper.get('[data-testid="usdt-recharge-submit"]').text()).toContain(formatPaymentAmount(10, 'USD', 'en'))
    await submit(wrapper)

    expect(createUSDTRechargeOrder).toHaveBeenCalledWith({
      amount: 10,
      return_url: `${window.location.origin}/payment/result`,
      is_mobile: false,
    })
    const status = wrapper.getComponent(PaymentStatusPanel)
    expect(status.props()).toMatchObject({
      amount: 10,
      payAmount: 10,
      currency: 'USD',
      paymentType: 'usdt',
    })
  })

  it('validates raw input against site limits and the discounted payable amount against channel limits', async () => {
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture({
        min_amount: 60,
        max_amount: 100,
        balance_recharge_multiplier: 7,
        recharge_bonus_tiers: [{ min_amount: 100, bonus_percent: 50 }],
        recharge_bonus_mode: 'discount',
      }),
    })
    const wrapper = await mountView()

    // Input 100 is within the site range 60-100 even though the discounted
    // payable amount is 50. With no channel limit it must be submittable.
    await setAmount(wrapper, 100)
    expect(wrapper.get('[data-testid="usdt-recharge-discount-row"]').text()).toContain(formatPaymentAmount(50, 'CNY', 'en'))
    expect(wrapper.find('[data-testid="usdt-recharge-amount-error"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="usdt-recharge-submit"]').attributes('disabled')).toBeUndefined()

    // Input 120 exceeds the site maximum -> the page blocks it before submit,
    // matching backend input validation.
    await setAmount(wrapper, 120)
    expect(translate).toHaveBeenCalledWith('payment.amountTooHigh', {
      max: formatPaymentAmount(100, 'CNY', 'en'),
    })
    expect(wrapper.get('[data-testid="usdt-recharge-submit"]').attributes('disabled')).toBeDefined()
  })

  it('validates the final payable amount against channel limits separately', async () => {
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture({
        min_amount: 60,
        channel_min_amount: 60,
        channel_max_amount: 200,
        balance_recharge_multiplier: 7,
        recharge_bonus_tiers: [{ min_amount: 100, bonus_percent: 50 }],
        recharge_bonus_mode: 'discount',
      }),
    })
    const wrapper = await mountView()

    // Site input 100 is valid; final payable 50 is below channel min 60.
    await setAmount(wrapper, 100)
    expect(translate).toHaveBeenCalledWith('usdtRecharge.channelAmountTooLow', {
      min: formatPaymentAmount(60, 'CNY', 'en'),
    })
    expect(wrapper.get('[data-testid="usdt-recharge-submit"]').attributes('disabled')).toBeDefined()
  })

  it('rounds the fee up in minor units exactly like the backend quote (11 USD at 5% = 11.55)', async () => {
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture({
        currency: 'USD',
        balance_recharge_multiplier: 1,
        recharge_fee_rate: 5,
      }),
    })
    const wrapper = await mountView()
    await setAmount(wrapper, 11)

    expect(wrapper.get('[data-testid="usdt-recharge-fee-row"]').text()).toContain(
      formatPaymentAmount(0.55, 'USD', 'en'),
    )
    expect(wrapper.get('[data-testid="usdt-recharge-actual-pay-row"]').text()).toContain(
      formatPaymentAmount(11.55, 'USD', 'en'),
    )
  })

  it('creates a dedicated USDT order, opens the GM Pay cashier and tracks it with PaymentStatusPanel', async () => {
    isMobileDevice.mockReturnValue(false)
    createUSDTRechargeOrder.mockResolvedValue({ data: orderFixture() })
    const wrapper = await mountView()
    await setAmount(wrapper, 100)
    await submit(wrapper)

    expect(createUSDTRechargeOrder).toHaveBeenCalledWith({
      amount: 100,
      return_url: `${window.location.origin}/payment/result`,
      is_mobile: false,
    })
    expect(openCashierPage).toHaveBeenCalledWith('https://pay.example.com/cashier/trade-777', { isMobile: false })

    const status = wrapper.getComponent(PaymentStatusPanel)
    expect(status.props()).toMatchObject({
      orderId: 777,
      amount: 100,
      payAmount: 100,
      qrCode: '',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'usdt',
      payUrl: 'https://pay.example.com/cashier/trade-777',
      orderType: 'balance',
      currency: 'CNY',
      outTradeNo: 'usdt_777',
    })
    expect(JSON.parse(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY) || 'null')).toMatchObject({
      orderId: 777,
      paymentType: 'usdt',
      payUrl: 'https://pay.example.com/cashier/trade-777',
      outTradeNo: 'usdt_777',
    })

    status.vm.$emit('success')
    await flushPromises()
    expect(refreshUser).toHaveBeenCalledTimes(1)

    status.vm.$emit('done')
    await flushPromises()
    expect(wrapper.find('[data-testid="usdt-status-panel"]').exists()).toBe(false)
    expect(wrapper.findComponent(AmountInput).exists()).toBe(true)
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('uses the mobile cashier launch path when on a mobile device', async () => {
    isMobileDevice.mockReturnValue(true)
    createUSDTRechargeOrder.mockResolvedValue({ data: orderFixture() })
    const wrapper = await mountView()
    await setAmount(wrapper, 100)
    await submit(wrapper)

    expect(createUSDTRechargeOrder).toHaveBeenCalledWith({
      amount: 100,
      return_url: `${window.location.origin}/payment/result`,
      is_mobile: true,
    })
    expect(openCashierPage).toHaveBeenCalledWith('https://pay.example.com/cashier/trade-777', { isMobile: true })
    expect(wrapper.findComponent(PaymentStatusPanel).exists()).toBe(true)
  })

  it('restores an in-flight USDT order from the local recovery snapshot', async () => {
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify(recoverySnapshot()))
    const wrapper = await mountView()

    expect(wrapper.findComponent(AmountInput).exists()).toBe(false)
    const status = wrapper.getComponent(PaymentStatusPanel)
    expect(status.props()).toMatchObject({
      orderId: 777,
      paymentType: 'usdt',
      outTradeNo: 'usdt_777',
      payUrl: 'https://pay.example.com/cashier/trade-777',
      orderType: 'balance',
      currency: 'CNY',
    })
  })

  it.each([
    [
      'feature disabled',
      { enabled: false, available: false },
      { payment_enabled: true, payment_balance_disabled: false },
      'usdtRecharge.unavailable.featureDisabled',
    ],
    [
      'GM Pay provider missing',
      { enabled: true, available: false },
      { payment_enabled: true, payment_balance_disabled: false },
      'usdtRecharge.unavailable.providerMissing',
    ],
  ])('renders a clear unavailable state when %s', async (_name, configOverrides, settings, reasonKey) => {
    appSettingsState.value = settings
    getUSDTRechargeConfig.mockResolvedValue({
      data: configFixture(configOverrides),
    })
    const wrapper = await mountView()

    const unavailable = wrapper.get('[data-testid="usdt-recharge-unavailable"]')
    expect(unavailable.text()).toContain('usdtRecharge.unavailable.title')
    expect(unavailable.get('[data-testid="usdt-recharge-unavailable-reason"]').text()).toBe(reasonKey)
    expect(wrapper.find('[data-testid="usdt-recharge-back"]').exists()).toBe(true)
    expect(wrapper.findComponent(AmountInput).exists()).toBe(false)
  })

  it('treats a 403 USDT_RECHARGE_DISABLED config error as a feature-disabled state', async () => {
    getUSDTRechargeConfig.mockRejectedValue({
      status: 403,
      reason: 'USDT_RECHARGE_DISABLED',
      message: 'USDT recharge is disabled',
    })
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="usdt-recharge-unavailable-reason"]').text()).toBe(
      'usdtRecharge.unavailable.featureDisabled',
    )
    expect(showError).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="usdt-recharge-retry"]').exists()).toBe(false)
  })

  it('shows a retryable error state when the config request fails unexpectedly', async () => {
    getUSDTRechargeConfig.mockRejectedValueOnce(new Error('network down'))
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="usdt-recharge-unavailable-reason"]').text()).toBe(
      'usdtRecharge.unavailable.loadFailed',
    )
    expect(showError).toHaveBeenCalled()
    expect(wrapper.find('[data-testid="usdt-recharge-retry"]').exists()).toBe(true)

    getUSDTRechargeConfig.mockResolvedValue({ data: configFixture() })
    await wrapper.get('[data-testid="usdt-recharge-retry"]').trigger('click')
    await flushPromises()
    await flushPromises()
    expect(wrapper.findComponent(AmountInput).exists()).toBe(true)
  })

  it('switches to the unavailable state when order creation reports USDT recharge disabled', async () => {
    createUSDTRechargeOrder.mockRejectedValue({
      status: 400,
      reason: 'USDT_RECHARGE_DISABLED',
      message: 'USDT recharge is disabled',
    })
    const wrapper = await mountView()
    await setAmount(wrapper, 100)
    await submit(wrapper)

    expect(showError).toHaveBeenCalledWith('USDT recharge is disabled.')
    expect(wrapper.find('[data-testid="usdt-recharge-unavailable"]').exists()).toBe(true)
  })

  it('shows the error message and stays on the form when order creation fails', async () => {
    createUSDTRechargeOrder.mockRejectedValue({
      status: 400,
      reason: 'INVALID_AMOUNT',
      message: 'Invalid amount',
    })
    const wrapper = await mountView()
    await setAmount(wrapper, 100)
    await submit(wrapper)

    expect(showError).toHaveBeenCalledWith('Invalid amount')
    expect(wrapper.get('[data-testid="usdt-recharge-error"]').text()).toBe('Invalid amount')
    expect(wrapper.findComponent(AmountInput).exists()).toBe(true)
    expect(wrapper.findComponent(PaymentStatusPanel).exists()).toBe(false)
  })

  it('keeps the form when the gateway response has no cashier URL', async () => {
    createUSDTRechargeOrder.mockResolvedValue({ data: orderFixture({ pay_url: '' }) })
    const wrapper = await mountView()
    await setAmount(wrapper, 100)
    await submit(wrapper)

    expect(openCashierPage).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('usdtRecharge.errors.missingPayUrl')
    expect(wrapper.findComponent(PaymentStatusPanel).exists()).toBe(false)
    expect(wrapper.findComponent(AmountInput).exists()).toBe(true)
  })
})
