import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import WorkbenchSearchSettings from '../WorkbenchSearchSettings.vue'

const { load, save, testSearch, stepUpRun } = vi.hoisted(() => ({
  load: vi.fn(),
  save: vi.fn(),
  testSearch: vi.fn(),
  stepUpRun: vi.fn((action: () => unknown) => action()),
}))
vi.mock('@/api/admin/workbench', () => ({
  getWorkbenchSearchConfig: load,
  updateWorkbenchSearchConfig: save,
  testWorkbenchSearch: testSearch,
}))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('@/composables/useStepUp', () => ({
  useStepUp: () => ({ run: stepUpRun }),
  isStepUpCancelled: () => false,
  isStepUpBlocked: () => false,
  stepUpBlockReason: () => '',
}))

function mountSettings() {
  return mount(WorkbenchSearchSettings, { global: { stubs: {
    TotpStepUpDialog: true,
    Select: {
      props: ['modelValue', 'options'], emits: ['update:modelValue'],
      template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="option in options" :key="option.value" :value="option.value">{{ option.label }}</option></select>',
    },
  } } })
}
const wrappers: ReturnType<typeof mountSettings>[] = []

describe('Workbench search provider configuration', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    load.mockResolvedValue({ enabled: true, provider: 'brave', api_key_configured: true, ready: true, price_usd: 0 })
  })
  afterEach(() => {
    wrappers.splice(0).forEach(wrapper => wrapper.unmount())
  })

  it('requires a fresh key when changing providers and clears the input after saving', async () => {
    const wrapper = mountSettings()
    wrappers.push(wrapper)
    await flushPromises()
    expect((wrapper.get('#workbench-search-key').element as HTMLInputElement).value).toBe('')
    await wrapper.get('#workbench-search-provider').setValue('deepseek')
    const saveButton = wrapper.get('.btn-primary')
    expect(saveButton.attributes('disabled')).toBeDefined()
    await wrapper.get('#workbench-search-key').setValue('new-test-key')
    save.mockResolvedValue({ enabled: true, provider: 'deepseek', api_key_configured: true, ready: true, price_usd: 0 })
    await saveButton.trigger('click')
    await flushPromises()
    expect(stepUpRun).toHaveBeenCalledOnce()
    expect(save).toHaveBeenCalledWith({ enabled: true, provider: 'deepseek', api_key: 'new-test-key', price_usd: 0 })
    expect((wrapper.get('#workbench-search-key').element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('#workbench-search-key').attributes('type')).toBe('password')
  })

  it('preserves the search price when selecting, changing, or clearing a provider', async () => {
    load.mockResolvedValue({ enabled: false, provider: '', api_key_configured: false, ready: false, price_usd: 0.005 })
    const wrapper = mountSettings()
    wrappers.push(wrapper)
    await flushPromises()
    const provider = wrapper.get('#workbench-search-provider')
    await provider.setValue('brave')
    const price = wrapper.get('#workbench-search-price')
    expect((price.element as HTMLInputElement).value).toBe('5')
    await price.setValue('6')
    await provider.setValue('tavily')
    expect((price.element as HTMLInputElement).value).toBe('6')
    save.mockResolvedValue({ enabled: false, provider: 'tavily', api_key_configured: false, ready: false, price_usd: 0.006 })
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith({ enabled: false, provider: 'tavily', price_usd: 0.006 })
    await provider.setValue('')
    save.mockResolvedValue({ enabled: false, provider: '', api_key_configured: false, ready: false, price_usd: 0.006 })
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith({ enabled: false, provider: '', price_usd: 0.006 })
  })

  it('updates DeepSeek price without replacing its key and permits making search free again', async () => {
    load.mockResolvedValue({ enabled: true, provider: 'deepseek', api_key_configured: true, ready: true, price_usd: 0.008 })
    const wrapper = mountSettings()
    wrappers.push(wrapper)
    await flushPromises()
    const input = wrapper.get('#workbench-search-price')
    const saveButton = wrapper.get('.btn-primary')
    expect((input.element as HTMLInputElement).value).toBe('8')
    expect(saveButton.attributes('disabled')).toBeDefined()
    await input.setValue('-1')
    expect(saveButton.attributes('disabled')).toBeDefined()
    await input.setValue('5.25')
    save.mockResolvedValue({ enabled: true, provider: 'deepseek', api_key_configured: true, ready: true, price_usd: 0.00525 })
    await saveButton.trigger('click')
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith({ enabled: true, provider: 'deepseek', price_usd: 0.00525 })
    expect((input.element as HTMLInputElement).value).toBe('5.25')
    await input.setValue('0')
    save.mockResolvedValue({ enabled: true, provider: 'deepseek', api_key_configured: true, ready: true, price_usd: 0 })
    await saveButton.trigger('click')
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith({ enabled: true, provider: 'deepseek', price_usd: 0 })
    expect(saveButton.attributes('disabled')).toBeDefined()
  })
  it('tests the saved provider and renders results without activating unsafe links', async () => {
    load.mockResolvedValue({ enabled: false, provider: 'brave', api_key_configured: true, ready: false, price_usd: 0 })
    const wrapper = mountSettings()
    wrappers.push(wrapper)
    await flushPromises()
    await wrapper.get('#workbench-search-query').setValue('API docs')
    testSearch.mockResolvedValue({
      provider: 'brave', query: 'API docs', results: [
        { title: 'Official docs', url: 'https://example.test/docs', snippet: 'Documentation' },
        { title: 'Invalid URL', url: 'javascript:alert(1)', snippet: '' },
      ],
    })
    await wrapper.get('.btn-secondary').trigger('click')
    await flushPromises()
    expect(stepUpRun).toHaveBeenCalledOnce()
    expect(testSearch).toHaveBeenCalledWith('API docs')
    expect(wrapper.findAll('a').map(link => link.attributes('href'))).toEqual(['https://example.test/docs'])
  })

  it('uses server readiness and displays a localized provider test error', async () => {
    load.mockResolvedValue({ enabled: true, provider: 'brave', api_key_configured: true, ready: false, price_usd: 0 })
    const wrapper = mountSettings()
    wrappers.push(wrapper)
    await flushPromises()
    expect(wrapper.emitted('configured')).toEqual([[false]])
    expect(wrapper.text()).toContain('admin.workbenchSettings.searchProviders.keyUnreadable')

    testSearch.mockRejectedValue({ reason: 'SEARCH_PROVIDER_QUOTA_EXCEEDED', message: 'Provider quota exceeded' })
    await wrapper.get('.btn-secondary').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.workbenchSettings.searchProviders.quotaExceeded')
  })
})
