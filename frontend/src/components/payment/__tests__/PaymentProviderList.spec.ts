import { describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'
import PaymentProviderList from '@/components/payment/PaymentProviderList.vue'
import type { ProviderInstance } from '@/types/payment'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

const ProviderCardStub = defineComponent({
  name: 'ProviderCard',
  props: {
    provider: { type: Object, required: true },
    enabled: { type: Boolean, default: false },
    availableTypes: { type: Array, default: () => [] },
  },
  template: '<div class="provider-card-stub" />',
})

const VueDraggableStub = defineComponent({
  name: 'VueDraggable',
  template: '<div><slot /></div>',
})

function providerFixture(overrides: Partial<ProviderInstance> = {}): ProviderInstance {
  return {
    id: 1,
    provider_key: 'alipay',
    name: 'Alipay',
    config: {},
    supported_types: ['alipay'],
    enabled: true,
    payment_mode: '',
    refund_enabled: false,
    allow_user_refund: false,
    limits: '',
    sort_order: 0,
    ...overrides,
  }
}

function mountList(options: {
  usdtRechargeEnabled?: boolean
  enabledPaymentTypes?: string[]
  providers?: ProviderInstance[]
} = {}) {
  return mount(PaymentProviderList, {
    props: {
      providers: options.providers ?? [
        providerFixture({ id: 1, provider_key: 'alipay', name: 'Alipay', supported_types: ['alipay'] }),
        providerFixture({ id: 2, provider_key: 'gmpay', name: 'GM Pay', supported_types: ['usdt'] }),
      ],
      loading: false,
      canCreate: true,
      enabledPaymentTypes: options.enabledPaymentTypes ?? ['alipay'],
      allPaymentTypes: [
        { value: 'alipay', label: 'Alipay' },
        { value: 'usdt', label: 'USDT' },
      ],
      redirectLabel: 'Redirect',
      usdtRechargeEnabled: options.usdtRechargeEnabled ?? false,
    },
    global: {
      stubs: {
        VueDraggable: VueDraggableStub,
        ProviderCard: ProviderCardStub,
      },
    },
  })
}

function cardEnabledByProviderKey(wrapper: ReturnType<typeof mountList>): Record<string, boolean> {
  const result: Record<string, boolean> = {}
  for (const card of wrapper.findAllComponents(ProviderCardStub)) {
    const provider = card.props('provider') as ProviderInstance
    result[provider.provider_key] = card.props('enabled') as boolean
  }
  return result
}

describe('PaymentProviderList GM Pay gating', () => {
  it('gates the GM Pay card by the standalone USDT recharge toggle instead of regular types', async () => {
    const disabledWrapper = mountList({
      enabledPaymentTypes: ['alipay', 'usdt'],
      usdtRechargeEnabled: false,
    })
    expect(cardEnabledByProviderKey(disabledWrapper)).toEqual({
      alipay: true,
      gmpay: false,
    })

    const enabledWrapper = mountList({
      enabledPaymentTypes: ['alipay'],
      usdtRechargeEnabled: true,
    })
    expect(cardEnabledByProviderKey(enabledWrapper)).toEqual({
      alipay: true,
      gmpay: true,
    })
  })

  it('reacts to usdtRechargeEnabled prop updates', async () => {
    const wrapper = mountList({ usdtRechargeEnabled: false })
    expect(cardEnabledByProviderKey(wrapper).gmpay).toBe(false)

    await wrapper.setProps({ usdtRechargeEnabled: true })
    expect(cardEnabledByProviderKey(wrapper).gmpay).toBe(true)
  })

  it('still gates regular providers by enabled payment types', async () => {
    const wrapper = mountList({
      providers: [
        providerFixture({ id: 1, provider_key: 'alipay', name: 'Alipay', supported_types: ['alipay'] }),
        providerFixture({ id: 2, provider_key: 'stripe', name: 'Stripe', supported_types: ['card'] }),
      ],
      enabledPaymentTypes: ['alipay'],
      usdtRechargeEnabled: true,
    })
    expect(cardEnabledByProviderKey(wrapper)).toEqual({
      alipay: true,
      stripe: false,
    })
  })
})
