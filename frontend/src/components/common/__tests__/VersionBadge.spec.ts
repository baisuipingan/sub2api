import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { checkUpdates, type VersionInfo } from '@/api/admin/system'
import { useAuthStore } from '@/stores'
import VersionBadge from '../VersionBadge.vue'

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

vi.mock('@/api/admin/system', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/admin/system')>()
  return { ...actual, checkUpdates: vi.fn() }
})

enableAutoUnmount(afterEach)

const available: VersionInfo = {
  current_version: '0.2.25-haha.27',
  upstream_version: '0.2.25',
  latest_version: '0.2.26',
  build_type: 'managed-image',
  has_update: true,
  cached: false
}
let pinia: ReturnType<typeof createPinia>

function mountBadge(role: 'admin' | 'user' = 'admin') {
  useAuthStore().user = {
    id: 1,
    username: 'version-test',
    email: 'version@example.com',
    role,
    balance: 0,
    concurrency: 1,
    status: 'active',
    allowed_groups: null,
    balance_notify_enabled: false,
    balance_notify_threshold: null,
    balance_notify_extra_emails: [],
    created_at: '',
    updated_at: ''
  }
  return mount(VersionBadge, {
    props: { version: available.current_version },
    global: { plugins: [pinia], stubs: { Icon: true } }
  })
}

describe('VersionBadge', () => {
  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    vi.mocked(checkUpdates).mockReset().mockResolvedValue(available)
  })

  it('shows the official update and a link to HaHaCode deployment instructions', async () => {
    const wrapper = mountBadge()
    await flushPromises()
    await wrapper.get('[data-testid="fork-version-trigger"]').trigger('click')
    expect(wrapper.text()).toContain('version.forkOfficialUpdateAvailable')
    expect(wrapper.text()).toContain('v0.2.25-haha.27')
    expect(wrapper.text()).toContain('v0.2.25')
    expect(wrapper.text()).toContain('v0.2.26')
    expect(wrapper.get('a[href*="/releases/tag/"]').attributes('href')).toBe(
      'https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.26'
    )
    expect(wrapper.get('a[href$="/HAHACODE_RELEASE.md"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('version.updateNow')
    expect(checkUpdates).toHaveBeenCalledTimes(1)
  })

  it('refreshes official metadata and does not show success after detection fails', async () => {
    vi.mocked(checkUpdates)
      .mockResolvedValueOnce({ ...available, latest_version: '0.2.25', has_update: false })
      .mockResolvedValueOnce({ ...available, latest_version: '', has_update: false, warning: 'GitHub unavailable' })
    const wrapper = mountBadge()
    await flushPromises()
    await wrapper.get('[data-testid="fork-version-trigger"]').trigger('click')
    expect(wrapper.get('[data-testid="fork-version-synced"]').exists()).toBe(true)

    await wrapper.get('button[aria-label="version.refresh"]').trigger('click')
    await flushPromises()
    expect(checkUpdates).toHaveBeenLastCalledWith(true)
    expect(wrapper.get('[data-testid="fork-version-warning"]').text()).toBe('GitHub unavailable')
    expect(wrapper.text()).toContain('version.forkVersionUnknown')
    expect(wrapper.find('[data-testid="fork-version-synced"]').exists()).toBe(false)
  })

  it('keeps the version static for regular users', () => {
    const wrapper = mountBadge('user')
    expect(wrapper.text()).toBe('v0.2.25-haha.27')
    expect(wrapper.find('button').exists()).toBe(false)
    expect(checkUpdates).not.toHaveBeenCalled()
  })
})
