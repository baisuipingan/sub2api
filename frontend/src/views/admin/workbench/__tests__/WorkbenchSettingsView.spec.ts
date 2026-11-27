import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import WorkbenchSettingsView from '../WorkbenchSettingsView.vue'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  getGroups: vi.fn(),
  getModelOptions: vi.fn(),
  updateConfig: vi.fn(),
  refreshPublicSettings: vi.fn(),
  showSuccess: vi.fn(),
  stepUpRun: vi.fn((action: () => unknown) => action()),
}))

vi.mock('@/api', () => ({ adminAPI: { groups: { getAll: mocks.getGroups } } }))
vi.mock('@/api/admin/workbench', () => ({
  getWorkbenchConfig: mocks.getConfig,
  getWorkbenchModelOptions: mocks.getModelOptions,
  updateWorkbenchConfig: mocks.updateConfig,
}))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: mocks.showSuccess, fetchPublicSettings: mocks.refreshPublicSettings }) }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) => params?.id ? key + ':' + params.id : key,
    n: (value: number) => value.toLocaleString('en-US'),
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
  agent_group_id: 3,
  default_model_id: 'routed-model',
  models: [
    { id: 'routed-model', display_name: 'Public Alias', default_reasoning: 'high', default_max_output_tokens: 4096 },
    { id: 'another-model', default_reasoning: 'legacy-effort' },
  ],
}
const wrappers: ReturnType<typeof mount>[] = []

async function mountSettings() {
  const wrapper = mount(WorkbenchSettingsView, {
    attachTo: document.body,
    global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } },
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
    expect(wrapper.get('#files_enabled').attributes('aria-checked')).toBe('true')
    await wrapper.get('#files_enabled').trigger('click')
    expect(wrapper.get('#office_enabled').attributes('aria-checked')).toBe('false')
    await wrapper.get('#office_enabled').trigger('click')
    await wrapper.get('#search_enabled').trigger('click')
    await wrapper.get('#chat_enabled').trigger('click')
    expect(wrapper.get('#office_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#search_enabled').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('#files_enabled').attributes('aria-checked')).toBe('true')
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
      models: [
        { id: 'routed-model', display_name: 'Updated Alias', default_reasoning: 'medium', default_max_output_tokens: 10000 },
        { id: 'another-model', default_reasoning: 'legacy-effort' },
      ],
    })
    expect(wrapper.get('#workbench-default-model').text()).toBe('Updated Alias')
    expect(mocks.refreshPublicSettings).toHaveBeenCalledWith(true)
  })

  it('explains when the selected group cannot route a configured model', async () => {
    mocks.updateConfig.mockRejectedValueOnce({ reason: 'WORKBENCH_MODEL_UNAVAILABLE', message: 'model unavailable' })
    const wrapper = await mountSettings()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.workbenchSettings.saveModelUnavailable')
  })

  it('preserves an unavailable group, requires a replacement to enable chat, and clears a removed default model', async () => {
    mocks.getConfig.mockResolvedValue({ ...structuredClone(base), chat_enabled: true, agent_group_id: 99 })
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
