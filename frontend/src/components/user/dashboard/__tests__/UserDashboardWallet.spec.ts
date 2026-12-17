import { shallowMount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import type { PublicSettings } from '@/types'
import { personalWorkbenchAccessKey } from '@/components/layout/shell'
import { formatUSD } from '@/utils/format'
import UserDashboardWallet from '../UserDashboardWallet.vue'

const appStore = vi.hoisted(() => ({
  cachedPublicSettings: undefined as Partial<PublicSettings> | undefined,
}))
const push = vi.hoisted(() => vi.fn())

vi.mock('vue-router', () => ({
  useRouter: () => ({ push }),
}))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: 'en' }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => appStore,
  useAuthStore: () => ({ user: { balance: 100, frozen_balance: 2.35 } }),
}))

afterEach(() => {
  appStore.cachedPublicSettings = undefined
  push.mockClear()
  vi.restoreAllMocks()
})

describe('UserDashboardWallet', () => {
  it('labels reported spend and masks frozen amounts in every view', async () => {
    const wrapper = shallowMount(UserDashboardWallet, { props: { todayCost: 8.21 } })

    expect(wrapper.get('.spend').text()).toContain('dashboard.todayCost')
    expect(wrapper.get('.spend').text()).toContain(formatUSD(8.21, 2))
    expect(wrapper.get('.note').text()).toContain(formatUSD(2.35, 2))
    expect(wrapper.get('.rear').attributes('inert')).toBeDefined()

    await wrapper.get('.eye').trigger('click')
    for (const value of [100, 102.35, 8.21, 2.35]) {
      expect(wrapper.text()).not.toContain(formatUSD(value, 2))
    }

    wrapper.unmount()
  })

  it('hides internal recharge for a subscription-only site', () => {
    appStore.cachedPublicSettings = { payment_enabled: true, payment_balance_disabled: true }
    const wrapper = shallowMount(UserDashboardWallet)

    expect(wrapper.findAll('.action').map((button) => button.text())).toEqual(['dashboard.walletRedeem'])
    wrapper.unmount()
  })

  it('only renders the Workbench shortcut when the shell confirms access', async () => {
    const allowed = ref(false)
    const wrapper = shallowMount(UserDashboardWallet, {
      global: { provide: { [personalWorkbenchAccessKey]: allowed } },
    })

    expect(wrapper.findAll('.dock')).toHaveLength(0)
    allowed.value = true
    await wrapper.vm.$nextTick()
    expect(wrapper.findAll('.dock')).toHaveLength(2)
    wrapper.unmount()
  })
})

describe('wallet recharge navigation', () => {
  it('routes to the built-in checkout and redeem page', async () => {
    appStore.cachedPublicSettings = { payment_enabled: true }
    const wrapper = shallowMount(UserDashboardWallet)

    const [recharge, redeem] = wrapper.findAll('.action')
    expect(recharge.text()).toBe('nav.recharge')
    expect(redeem.text()).toBe('dashboard.walletRedeem')
    await recharge.trigger('click')
    await redeem.trigger('click')
    expect(push.mock.calls).toEqual([['/purchase'], ['/redeem']])
    wrapper.unmount()
  })

  it('keeps the redeem action when payment is disabled', async () => {
    appStore.cachedPublicSettings = { payment_enabled: false }
    const wrapper = shallowMount(UserDashboardWallet)

    const [redeem] = wrapper.findAll('.action')
    expect(wrapper.findAll('.action')).toHaveLength(1)
    expect(redeem.text()).toBe('dashboard.walletRedeem')
    await redeem.trigger('click')
    expect(push.mock.calls).toEqual([['/redeem']])
    wrapper.unmount()
  })

  it('routes the quick recharge action to standalone USDT recharge when only USDT is enabled', async () => {
    appStore.cachedPublicSettings = {
      payment_enabled: false,
      payment_balance_disabled: true,
      usdt_recharge_enabled: true,
      usdt_recharge_locales: ['en'],
    }
    const wrapper = shallowMount(UserDashboardWallet)

    const [recharge] = wrapper.findAll('.action')
    expect(recharge.text()).toBe('nav.recharge')
    await recharge.trigger('click')
    expect(push.mock.calls).toEqual([['/usdt-recharge']])
    wrapper.unmount()
  })

  it('opens a configured external recharge target without an opener or referrer', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    appStore.cachedPublicSettings = {
      payment_enabled: false,
      recharge_link_mode: 'custom',
      recharge_custom_url: 'https://shop.example.com/credits',
    }
    const wrapper = shallowMount(UserDashboardWallet)

    await wrapper.get('.action').trigger('click')
    expect(open).toHaveBeenCalledWith('https://shop.example.com/credits', '_blank', 'noopener,noreferrer')
    expect(push).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([
    ['/redeem?source=balance#codes', '/redeem?source=balance#codes'],
    ['//shop.example.com', '/purchase'],
  ])('uses the safe site path for %s', async (url, destination) => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    appStore.cachedPublicSettings = {
      payment_enabled: true,
      recharge_link_mode: 'custom',
      recharge_custom_url: url,
    }
    const wrapper = shallowMount(UserDashboardWallet)

    await wrapper.get('.action').trigger('click')
    expect(push.mock.calls).toEqual([[destination]])
    expect(open).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
