import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { RawdataConfig } from '@/api/admin/rawdata'
import adminSettings from '@/i18n/locales/en/admin/settings'
import common from '@/i18n/locales/en/common'
import RawdataSettings from '../RawdataSettings.vue'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  getStatus: vi.fn(),
  listBatches: vi.fn(),
  testStorage: vi.fn(),
  getGroups: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/rawdata', () => mocks)
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAll: mocks.getGroups } } }))
vi.mock('@/stores', () => ({ useAppStore: () => mocks }))

const initial: RawdataConfig = {
  version: 3,
  enabled: false,
  group_ids: [5],
  user_scope: 'all',
  user_ids: [],
  model_allowlist: [],
  records_per_file: 1,
  retention_hours: 24,
  pause_upload: false,
  storage_mode: 'local',
}

const savedS3 = {
  endpoint: 'https://objects.example.invalid',
  region: 'auto',
  bucket: 'gateway-samples',
  prefix: 'rawdata',
  access_key_id: 'test-id',
  force_path_style: true,
  secret_access_key_configured: true,
}

function mountSettings() {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: {
      en: { ...common, admin: { ...adminSettings, backup: { s3: { testConnection: 'Test connection', testSuccess: 'Passed' } } } },
    },
    missingWarn: false,
  })
  return mount(RawdataSettings, {
    global: {
      plugins: [i18n],
      stubs: { GroupSelector: true, OpenAIFastPolicyUserSelector: true, TotpStepUpDialog: true, ConfirmDialog: true },
    },
  })
}

describe('RawdataSettings', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    mocks.getConfig.mockResolvedValue(initial)
    mocks.getGroups.mockResolvedValue([{ id: 5, name: 'Production', status: 'active' }])
    mocks.getStatus.mockResolvedValue({
      node: 'gateway-1',
      active_version: 3,
      ready: true,
      stats: { saved: 0, pending: 0, uploaded: 0, dropped: {} },
    })
    mocks.listBatches.mockResolvedValue({ node: 'gateway-2', batches: [] })
  })

  it('submits the selected gateway scope and a deduplicated exact model allowlist', async () => {
    mocks.updateConfig.mockResolvedValue({ ...initial, version: 4, enabled: true, model_allowlist: ['gpt-6-astra', 'gemini-4-carbon'] })
    const wrapper = mountSettings()
    await flushPromises()

    await wrapper.get('[role="switch"]').trigger('click')
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    expect(save.attributes('disabled')).toBeDefined()

    await wrapper.get('#rawdata-models').setValue('gpt-6-astra, gemini-4-carbon\ngpt-6-astra')
    await save.trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith({
      expected_version: 3,
      enabled: true,
      group_ids: [5],
      user_scope: 'all',
      user_ids: [],
      model_allowlist: ['gpt-6-astra', 'gemini-4-carbon'],
      records_per_file: 1,
      retention_hours: 24,
      storage_mode: 'local',
      pause_upload: false,
      clear_secret_access_key: undefined,
      s3: undefined,
    })
    wrapper.unmount()
  })

  it('requires a new S3 secret before testing a different storage destination', async () => {
    mocks.getConfig.mockResolvedValue({ ...initial, storage_mode: 's3', s3: savedS3 })
    mocks.testStorage.mockResolvedValue({ ok: true })
    const wrapper = mountSettings()
    await flushPromises()

    const test = wrapper.findAll('button').find(button => button.text() === 'Test connection')!
    expect(test.attributes('disabled')).toBeUndefined()
    await wrapper.get('#rawdata-s3-bucket').setValue('another-bucket')
    expect(test.attributes('disabled')).toBeDefined()

    await wrapper.get('#rawdata-s3-secret').setValue('new-test-secret')
    await test.trigger('click')
    await flushPromises()
    expect(mocks.testStorage).toHaveBeenCalledWith(3, {
      endpoint: savedS3.endpoint,
      region: 'auto',
      bucket: 'another-bucket',
      prefix: savedS3.prefix,
      access_key_id: savedS3.access_key_id,
      force_path_style: true,
      secret_access_key: 'new-test-secret',
    })
    wrapper.unmount()
  })

  it('asks to clear the saved secret only when the local-storage action is selected', async () => {
    mocks.getConfig.mockResolvedValue({ ...initial, s3: savedS3 })
    mocks.updateConfig.mockResolvedValue({ ...initial, version: 4, s3: { ...savedS3, secret_access_key_configured: false } })
    const wrapper = mountSettings()
    await flushPromises()
    expect(wrapper.text()).toContain('Files on gateway node gateway-2')

    await wrapper.get('input[type="checkbox"]').setValue(true)
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    await save.trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      storage_mode: 'local',
      clear_secret_access_key: true,
      s3: undefined,
    }))
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
