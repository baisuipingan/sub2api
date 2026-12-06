import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import WorkbenchSettingsView from '../WorkbenchSettingsView.vue'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  getGroups: vi.fn(),
  getModelOptions: vi.fn(),
  getProfiles: vi.fn(),
  getImageModels: vi.fn(),
  importProfiles: vi.fn(),
  resetProfiles: vi.fn(),
  exportProfiles: vi.fn(),
  saveAs: vi.fn(),
  updateConfig: vi.fn(),
  refreshPublicSettings: vi.fn(),
  showSuccess: vi.fn(),
  stepUpRun: vi.fn((action: () => unknown) => action()),
}))

vi.mock('@/api', () => ({ adminAPI: { groups: { getAll: mocks.getGroups } } }))
vi.mock('@/api/admin/workbench', () => ({
  getWorkbenchConfig: mocks.getConfig,
  getWorkbenchModelOptions: mocks.getModelOptions,
  getWorkbenchModelProfiles: mocks.getProfiles,
  getAdminWorkbenchImageModels: mocks.getImageModels,
  importWorkbenchProfileCatalog: mocks.importProfiles,
  resetWorkbenchProfileCatalog: mocks.resetProfiles,
  exportWorkbenchProfileCatalog: mocks.exportProfiles,
  updateWorkbenchConfig: mocks.updateConfig,
}))
vi.mock('file-saver', () => ({ saveAs: mocks.saveAs }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: mocks.showSuccess, fetchPublicSettings: mocks.refreshPublicSettings }) }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) => {
      const value = params?.id ?? params?.count ?? params?.name ?? params?.protocol
      return value === undefined ? key : key + ':' + value
    },
    n: (value: number) => value.toLocaleString('en-US'),
    te: (key: string) => key.endsWith('official_shared_context'),
  }),
}))
vi.mock('@/composables/useStepUp', () => ({
  useStepUp: () => ({ run: mocks.stepUpRun }),
  isStepUpCancelled: () => false,
  isStepUpBlocked: () => false,
  stepUpBlockReason: () => '',
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/admin/workbench/WorkbenchSearchSettings.vue', () => ({
  default: {
    emits: ['configured'],
    template: '<section id="workbench-search"><button type="button" @click="$emit(\'configured\', true)">Configure</button></section>',
  },
}))
vi.mock('@/components/admin/workbench/OfficeStorageSettings.vue', () => ({ default: { template: '<section id="office-storage" />' } }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({ default: { template: '<div />' } }))

const base = {
  chat_enabled: false,
  files_enabled: false,
  office_enabled: false,
  search_enabled: false,
  image_enabled: false,
  agent_group_id: 3,
  default_model_id: 'routed-model',
  output_limit_mode: 'custom',
  max_output_tokens: 8192,
  models: [
    { id: 'routed-model', display_name: 'Public Alias', default_reasoning: 'high', default_max_output_tokens: 4096 },
    { id: 'another-model', default_reasoning: 'legacy-effort' },
  ],
}
const wrappers: ReturnType<typeof mount>[] = []

async function mountSettings() {
  const wrapper = mount(WorkbenchSettingsView, {
    attachTo: document.body,
    global: { stubs: {
      RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
      ConfirmDialog: { props: ['show'], emits: ['confirm'], template: '<button v-if="show" data-test="confirm-reset-profile" @click="$emit(\'confirm\')">Confirm</button>' },
    } },
  })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}

function option(label: string) {
  const element = Array.from(document.querySelectorAll<HTMLElement>('[role="listbox"]:not(.select-dropdown-leave-active) [role="option"]'))
    .find(item => item.textContent?.trim() === label)
  if (!element) throw new Error('Missing select option: ' + label)
  return element
}

async function selectOption(label: string) {
  option(label).click()
  await nextTick()
}

describe('WorkbenchSettingsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.getConfig.mockResolvedValue(structuredClone(base))
    mocks.getGroups.mockResolvedValue([
      { id: 3, name: 'Chat group', status: 'active', platform: 'openai', subscription_type: 'standard' },
      { id: 4, name: 'Alternate group', status: 'active', platform: 'composite', subscription_type: 'standard' },
      { id: 5, name: 'Subscription group', status: 'active', platform: 'openai', subscription_type: 'subscription' },
    ])
    mocks.updateConfig.mockImplementation(async config => config)
    mocks.getProfiles.mockResolvedValue({
      deployment_max_output_tokens: 8192,
      deployment_max_output_tokens_min: 128,
      deployment_max_output_tokens_max: 32768,
      profiles: [],
    })
    mocks.getImageModels.mockResolvedValue({
      group_allows_image_generation: true,
      models: [],
      profiles: [],
    })
    mocks.getModelOptions.mockResolvedValue([
      { id: 'routed-model', reasoning_efforts: ['medium', 'high'], supports_tools: true, context_window: 128000 },
      { id: 'another-model', reasoning_efforts: [], supports_tools: false },
      { id: 'available-model', reasoning_efforts: ['max'], supports_tools: true },
    ])
    mocks.refreshPublicSettings.mockResolvedValue(null)
  })

  afterEach(() => {
    wrappers.splice(0).forEach(wrapper => wrapper.unmount())
    document.body.replaceChildren()
  })

  it('keeps the search provider status independent and applies the feature dependencies', async () => {
    const wrapper = await mountSettings()
    expect(wrapper.get('a[href="#workbench-search"]').exists()).toBe(true)
    expect(wrapper.get('#office-storage').exists()).toBe(true)
    expect(wrapper.get('a[href="/admin/accounts"]').exists()).toBe(true)
    expect(wrapper.get('a[href="/admin/channels"]').exists()).toBe(true)
    expect(wrapper.get('a[href="/admin/groups"]').exists()).toBe(true)
    await wrapper.get('#workbench-search button').trigger('click')
    expect(wrapper.get('[data-testid="workbench-access-settings"] [role="status"]').text()).toBe('admin.workbenchSettings.searchProviders.configured')
    expect(wrapper.get('#search_enabled').attributes('aria-checked')).toBe('false')

    await wrapper.get('#office_enabled').trigger('click')
    expect(wrapper.get('#chat_enabled').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('#browser_native_enabled').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('#files_enabled').attributes('aria-checked')).toBe('false')
    await wrapper.get('#files_enabled').trigger('click')
    expect(wrapper.get('#office_enabled').attributes('aria-checked')).toBe('true')
    await wrapper.get('#files_enabled').trigger('click')
    expect(wrapper.get('#office_enabled').attributes('aria-checked')).toBe('true')
    await wrapper.get('#search_enabled').trigger('click')
    await wrapper.get('#chat_enabled').trigger('click')
    expect(wrapper.get('#office_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#search_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#files_enabled').attributes('aria-checked')).toBe('false')
  })

  it('requires browser-native execution for chat and offers direct repair actions', async () => {
    mocks.getConfig.mockResolvedValueOnce({ ...structuredClone(base), chat_enabled: true })
    const wrapper = await mountSettings()
    const save = wrapper.get('[data-testid="workbench-access-save"]')

    expect(wrapper.get('[role="alert"]').text()).toContain('admin.workbenchSettings.browserNativeRequired')
    expect(save.attributes('disabled')).toBeDefined()
    const enable = wrapper.findAll('button').find(button => button.text() === 'admin.workbenchSettings.enableBrowserNative')
    await enable?.trigger('click')
    expect(wrapper.get('#chat_enabled').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('#browser_native_enabled').attributes('aria-checked')).toBe('true')
    expect(save.attributes('disabled')).toBeUndefined()

    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      chat_enabled: true,
      browser_native_enabled: true,
    }))
  })

  it('turning off browser-native execution also disables chat-dependent features', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      ...structuredClone(base),
      chat_enabled: true,
      browser_native_enabled: true,
      search_enabled: true,
      office_enabled: true,
      files_enabled: true,
    })
    const wrapper = await mountSettings()
    await wrapper.get('#browser_native_enabled').trigger('click')

    expect(wrapper.get('#browser_native_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#chat_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#search_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#office_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#files_enabled').attributes('aria-checked')).toBe('true')
    expect(wrapper.text()).toContain('admin.workbenchSettings.browserNativeDisabledNotice')
  })

  it('uses shared pickers, shows model aliases, and saves supported and existing values through step-up', async () => {
    const wrapper = await mountSettings()
    expect(wrapper.findAll('select')).toHaveLength(0)
    expect(wrapper.get('#workbench-default-model').text()).toBe('Public Alias')
    await wrapper.get('#workbench-default-model').trigger('click')
    expect(option('Public Alias').getAttribute('aria-selected')).toBe('true')
    expect(option('another-model').textContent?.trim()).toBe('another-model')
    await selectOption('Public Alias')
    await wrapper.get('#workbench-agent-group').trigger('click')
    expect(document.body.textContent).not.toContain('Subscription group')
    await selectOption('Alternate group')
    await wrapper.get('#workbench-reasoning-0').trigger('click')
    expect(document.body.textContent).not.toContain('xhigh')
    await selectOption('medium')
    await wrapper.get('input#workbench-model-name-0').setValue(' Updated Alias ')
    await wrapper.get('#workbench-output-tokens-0').setValue('10000')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(mocks.stepUpRun).toHaveBeenCalledOnce()
    expect(mocks.updateConfig).toHaveBeenCalledWith({
      ...base,
      agent_group_id: 4,
      browser_run_limit_mode: 'unlimited',
      browser_max_model_calls: 64,
      browser_max_tool_calls: 256,
      models: [
        { id: 'routed-model', display_name: 'Updated Alias', default_reasoning: 'medium', default_max_output_tokens: 10000 },
        { id: 'another-model', default_reasoning: 'legacy-effort' },
      ],
    })
    expect(wrapper.get('#workbench-default-model').text()).toBe('Updated Alias')
    expect(mocks.refreshPublicSettings).toHaveBeenCalledWith(true)
  })

  it('shows and validates the browser run model and tool budgets', async () => {
    mocks.getConfig.mockResolvedValueOnce({ ...structuredClone(base), chat_enabled: true, browser_native_enabled: true })
    const wrapper = await mountSettings()
    // 默认为 Codex 无硬次数墙模式，不显示且不强校验数字输入框
    expect(wrapper.find('#workbench-browser-model-calls').exists()).toBe(false)
    expect(wrapper.text()).toContain('admin.workbenchSettings.browserRunLimitUnlimitedHint')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({
      browser_run_limit_mode: 'unlimited',
    }))

    // 切换到固定上限模式后展示并校验 1–512 与 1–9999 边界
    await wrapper.get('#workbench-browser-run-limit-mode').trigger('click')
    await selectOption('admin.workbenchSettings.browserRunLimitModeCapped')
    mocks.updateConfig.mockClear()
    const modelCalls = wrapper.get('#workbench-browser-model-calls')
    const toolCalls = wrapper.get('#workbench-browser-tool-calls')
    expect(modelCalls.attributes()).toMatchObject({ min: '1', max: '512' })
    expect(toolCalls.attributes()).toMatchObject({ min: '1', max: '9999' })
    expect((modelCalls.element as HTMLInputElement).value).toBe('64')
    expect((toolCalls.element as HTMLInputElement).value).toBe('256')

    for (const [model, tool] of [[513, 9999], [512, 10000], [0, 256], [64, 0]]) {
      await modelCalls.setValue(String(model))
      await toolCalls.setValue(String(tool))
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(wrapper.text()).toContain('admin.workbenchSettings.browserRunBudgetInvalid')
    }

    for (const [model, tool] of [[1, 1], [512, 9999]]) {
      await modelCalls.setValue(String(model))
      await toolCalls.setValue(String(tool))
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({
        browser_run_limit_mode: 'capped',
        browser_max_model_calls: model,
        browser_max_tool_calls: tool,
      }))
    }
  })

  it('explains when the selected group cannot route a configured model', async () => {
    mocks.updateConfig.mockRejectedValueOnce({ reason: 'WORKBENCH_MODEL_UNAVAILABLE', message: 'model unavailable' })
    const wrapper = await mountSettings()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.workbenchSettings.saveModelUnavailable')
  })

  it('distinguishes browser route support from models missing in the group', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      ...structuredClone(base),
      models: [...base.models, { id: 'missing-model' }, { id: 'unknown-protocol' }],
    })
    mocks.getModelOptions.mockResolvedValueOnce([
      { id: 'routed-model', protocol: 'responses', reasoning_efforts: ['high'] },
      { id: 'another-model', protocol: 'chat_completions', reasoning_efforts: [] },
      { id: 'unknown-protocol', reasoning_efforts: [] },
    ])
    const wrapper = await mountSettings()
    const card = (index: number) => wrapper.get('#workbench-model-id-' + index).element.closest('article')!
    expect(card(0).textContent).toContain('admin.workbenchSettings.modelBrowserResponses')
    expect(card(1).textContent).toContain('admin.workbenchSettings.modelBrowserUnsupported:Chat Completions')
    expect(card(2).textContent).toContain('admin.workbenchSettings.modelUnavailable')
    expect(card(3).textContent).not.toMatch(/modelBrowser|modelUnavailable/)
    expect(wrapper.get('#workbench-model-name-1').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-testid="workbench-access-save"]').attributes('disabled')).toBeUndefined()

    mocks.getModelOptions.mockRejectedValueOnce(new Error('Catalog unavailable'))
    const refresh = wrapper.findAll('button').find(button => button.text() === 'admin.workbenchSettings.refreshModels')!
    await refresh.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.workbenchSettings.catalogFailed')
    expect(wrapper.text()).not.toMatch(/modelBrowser|modelUnavailable/)
  })

  it('shows a specific backend error when the server rejects chat without browser-native execution', async () => {
    mocks.updateConfig.mockRejectedValueOnce({ reason: 'WORKBENCH_BROWSER_NATIVE_REQUIRED', message: 'browser native required' })
    const wrapper = await mountSettings()
    await wrapper.get('#chat_enabled').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.workbenchSettings.browserNativeRequired')
    expect(mocks.updateConfig).toHaveBeenCalledOnce()
  })

  it('previews and saves the global cap independently of official model limits and restrictive overrides', async () => {
    const profile = {
      id: 'gpt-6.2-sol', display_name: 'GPT-6.2 Sol', aliases: ['gpt-6.2-sol'], source: 'official_openai',
      source_url: 'https://developers.openai.com/api/docs/models/gpt-6.2-sol', reviewed_at: '2026-11-18', revision: '2026-11-18.1',
      official_context_window: 1050000, max_input_tokens: 922000, official_max_output_tokens: 128000,
      official_reasoning_levels: ['medium', 'high'], reasoning_efforts_by_protocol: { responses: ['medium', 'high'] },
      notes: ['official_shared_context'], model: { supports_tool_call: true, supports_streaming: true, input: { image: true } },
    }
    mocks.getProfiles.mockResolvedValueOnce({
      deployment_max_output_tokens: 32768,
      deployment_max_output_tokens_min: 128,
      deployment_max_output_tokens_max: 32768,
      profiles: [profile, {
        ...profile, id: 'grok-4.5', display_name: 'Grok 4.5', aliases: ['grok-4.5'],
        max_input_tokens: null, official_max_output_tokens: null,
      }],
    })
    mocks.getConfig.mockResolvedValueOnce({
      ...structuredClone(base),
      models: [{ id: 'routed-model', display_name: 'Public Alias', default_reasoning: 'high', default_max_output_tokens: 128000 }],
    })
    mocks.getModelOptions.mockResolvedValueOnce([{
      id: 'routed-model', profile_id: 'gpt-6.2-sol', profile_match: 'upstream', protocol: 'responses',
      reasoning_efforts: ['medium', 'high'], max_output_tokens: 128000, supports_tools: true, supports_vision: true,
    }])

    const wrapper = await mountSettings()
    const globalOutput = wrapper.get<HTMLInputElement>('#workbench-global-output-tokens')
    expect(globalOutput.element.value).toBe('8192')
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.effectiveOutput:8,192')
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.outputClamped')
    expect(wrapper.findAll('dd').map(node => node.text())).toEqual([
      '1,050,000', '922,000', '128,000',
    ])
    expect(wrapper.get('a[href="' + profile.source_url + '"]').attributes('target')).toBe('_blank')

    await globalOutput.setValue('16384')
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.effectiveOutput:16,384')
    await wrapper.get('#workbench-model-profile-0').trigger('click')
    await selectOption('Grok 4.5')
    expect(wrapper.findAll('dd').slice(-2).map(node => node.text())).toEqual([
      'admin.workbenchSettings.limitUnpublished', 'admin.workbenchSettings.limitUnpublished',
    ])
    const advanced = wrapper.findAll('details').find(node => node.text().includes('admin.workbenchSettings.enableOverrides'))!
    await advanced.get('input[type="checkbox"]').setValue(true)
    await wrapper.get('#workbench-profile-max_output_tokens-0').setValue('4096')
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.effectiveOutput:4,096')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      max_output_tokens: 16384,
      models: [{
        id: 'routed-model', display_name: 'Public Alias', default_reasoning: 'high', default_max_output_tokens: 128000,
        profile_id: 'grok-4.5', profile_overrides: { max_output_tokens: 4096 },
      }],
    }))
    expect(globalOutput.element.value).toBe('16384')
  })

  it('validates the global cap and allows saving it when the profile catalog is unavailable', async () => {
    mocks.getProfiles.mockRejectedValueOnce(new Error('Profiles unavailable'))
    const wrapper = await mountSettings()
    const globalOutput = wrapper.get<HTMLInputElement>('#workbench-global-output-tokens')
    const save = wrapper.get('[data-testid="workbench-access-save"]')
    expect(globalOutput.element.value).toBe('8192')
    expect(wrapper.text()).toContain('admin.workbenchSettings.profilesFailed')

    for (const invalid of ['', '127', '32769', '8192.5']) {
      await globalOutput.setValue(invalid)
      expect(globalOutput.attributes('aria-invalid')).toBe('true')
      expect(save.attributes('disabled')).toBeDefined()
      expect(wrapper.text()).toContain('admin.workbenchSettings.globalOutputInvalid')
      await wrapper.get('form').trigger('submit')
    }
    expect(mocks.updateConfig).not.toHaveBeenCalled()
    await globalOutput.setValue('128')
    expect(save.attributes('disabled')).toBeUndefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({ max_output_tokens: 128 }))
  })

  it('shows provider defaults and keeps a narrower per-model request budget editable', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      ...structuredClone(base), output_limit_mode: 'provider', max_output_tokens: 0,
      models: [{ id: 'routed-model', default_max_output_tokens: 128000 }],
    })
    mocks.getModelOptions.mockResolvedValueOnce([{
      id: 'routed-model', protocol: 'responses', max_output_tokens: 128000, reasoning_efforts: [], supports_tools: true,
    }])
    const wrapper = await mountSettings()
    expect(wrapper.find('#workbench-global-output-tokens').exists()).toBe(false)
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.providerModelOutput')
    await wrapper.get('#workbench-output-tokens-0').setValue('16000')
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.effectiveOutput:16,000')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      output_limit_mode: 'provider', max_output_tokens: 0,
      models: [expect.objectContaining({ default_max_output_tokens: 16000 })],
    }))
    await wrapper.get('#workbench-output-mode').trigger('click')
    await selectOption('admin.workbenchSettings.customOutputMode')
    expect(wrapper.get<HTMLInputElement>('#workbench-global-output-tokens').element.value).toBe('8192')
    expect(wrapper.get('#workbench-effective-output-0').text()).toContain('admin.workbenchSettings.effectiveOutput:8,192')
  })

  it('exports, imports and restores capability profiles without replacing the Workbench settings draft', async () => {
    const baseCatalog = {
      profiles: [], deployment_max_output_tokens: 8192,
      deployment_max_output_tokens_min: 128, deployment_max_output_tokens_max: 32768,
      catalog: { source: 'builtin', revision: 'builtin', profile_count: 39, imported_profile_count: 0 },
    }
    const document = { schema_version: 1, revision: 'reviewed-2026-11', profiles: [] }
    mocks.getProfiles.mockResolvedValueOnce(baseCatalog)
    mocks.exportProfiles.mockResolvedValueOnce(document)
    mocks.importProfiles.mockResolvedValueOnce({ ...baseCatalog, catalog: { source: 'imported', revision: document.revision, profile_count: 39, imported_profile_count: 1 } })
    mocks.resetProfiles.mockResolvedValueOnce(baseCatalog)
    const wrapper = await mountSettings()
    const settings = wrapper.get('details:has(#workbench-catalog-import-hint)')
    const action = (name: string) => {
      const button = settings.findAll('button').find(item => item.text() === 'admin.workbenchSettings.profileCatalog.' + name)
      if (!button) throw new Error('Missing catalog action ' + name)
      return button.trigger('click')
    }

    await wrapper.get('#workbench-global-output-tokens').setValue('16384')
    await action('download')
    await flushPromises()
    expect(mocks.saveAs).toHaveBeenCalledWith(expect.any(Blob), 'workbench-model-profiles.json')

    const raw = JSON.stringify(document)
    const file = new File([raw], 'profiles.json', { type: 'application/json' })
    Object.defineProperty(file, 'text', { value: () => Promise.resolve(raw) })
    const input = settings.get<HTMLInputElement>('input[type=file]')
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change')
    expect(settings.text()).toContain('profiles.json')
    await action('apply')
    await flushPromises()
    expect(mocks.importProfiles).toHaveBeenCalledWith(raw)
    expect(settings.text()).toContain('admin.workbenchSettings.profileCatalog.imported')
    expect(wrapper.get<HTMLInputElement>('#workbench-global-output-tokens').element.value).toBe('16384')
    expect(mocks.updateConfig).not.toHaveBeenCalled()

    await action('reset')
    await wrapper.get('[data-test="confirm-reset-profile"]').trigger('click')
    await flushPromises()
    expect(mocks.resetProfiles).toHaveBeenCalledOnce()
    expect(settings.text()).toContain('admin.workbenchSettings.profileCatalog.builtin')
    expect(mocks.stepUpRun).toHaveBeenCalledTimes(2)
  })

  it('preserves an unavailable group, requires a replacement to enable chat, and clears a removed default model', async () => {
    mocks.getConfig.mockResolvedValue({ ...structuredClone(base), chat_enabled: true, browser_native_enabled: true, agent_group_id: 99 })
    const wrapper = await mountSettings()
    const save = wrapper.get('[data-testid="workbench-access-save"]')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('#workbench-agent-group').trigger('click')
    expect(option('admin.workbenchSettings.agentGroupUnavailable:99').getAttribute('aria-disabled')).toBe('true')
    await selectOption('Chat group')
    await flushPromises()
    expect(wrapper.get('#workbench-agent-group').text()).toBe('Chat group')
    expect(save.attributes('disabled')).toBeUndefined()

    await wrapper.get('button[aria-label="admin.workbenchSettings.removeModel:Public Alias"]').trigger('click')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('#workbench-default-model').trigger('click')
    await selectOption('another-model')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      agent_group_id: 3,
      default_model_id: 'another-model',
      models: [{ id: 'another-model', default_reasoning: 'legacy-effort' }],
    }))
  })

  it('adds a group model using the catalog and keeps manual entry available during a reload failure', async () => {
    const wrapper = await mountSettings()
    expect(mocks.getModelOptions).toHaveBeenCalledWith(3, expect.any(AbortSignal))
    await wrapper.get('#workbench-model-picker').trigger('click')
    await selectOption('available-model')
    const add = wrapper.findAll('button').find(button => button.text() === 'admin.workbenchSettings.addModel')
    await add?.trigger('click')
    expect(wrapper.get<HTMLInputElement>('input#workbench-model-id-2').element.value).toBe('available-model')
    expect(wrapper.get('#workbench-default-model').text()).toBe('Public Alias')

    mocks.getModelOptions.mockRejectedValueOnce(new Error('Catalog unavailable'))
    const refresh = wrapper.findAll('button').find(button => button.text() === 'admin.workbenchSettings.refreshModels')
    await refresh?.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.workbenchSettings.catalogFailed')
    const manual = wrapper.findAll('button').find(button => button.text() === 'admin.workbenchSettings.addModelManually')
    await manual?.trigger('click')
    await wrapper.get('#workbench-model-id-3').setValue('custom-model')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      models: expect.arrayContaining([{ id: 'available-model' }, { id: 'custom-model' }]),
    }))
  })

  it('prevents saving defaults when loading the current configuration fails', async () => {
    mocks.getConfig.mockRejectedValueOnce(new Error('Configuration unavailable'))
    const wrapper = await mountSettings()
    expect(wrapper.get('[role="alert"]').text()).toBe('Configuration unavailable')
    expect(wrapper.find('[data-testid="workbench-access-save"]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(mocks.updateConfig).not.toHaveBeenCalled()
  })
})
