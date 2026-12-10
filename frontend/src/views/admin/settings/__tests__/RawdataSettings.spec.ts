import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { RawdataConfig } from '@/api/admin/rawdata'
import Select from '@/components/common/Select.vue'
import OpenAIFastPolicyUserSelector from '../OpenAIFastPolicyUserSelector.vue'
import adminSettings from '@/i18n/locales/en/admin/settings'
import common from '@/i18n/locales/en/common'
import RawdataSettings from '../RawdataSettings.vue'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  getStatus: vi.fn(),
  listBatches: vi.fn(),
  flushBatch: vi.fn(),
  uploadBatch: vi.fn(),
  prepareBatchDownload: vi.fn(),
  prepareS3Download: vi.fn(),
  deleteBatch: vi.fn(),
  batchDeleteBatches: vi.fn(),
  listS3Objects: vi.fn(),
  deleteS3Objects: vi.fn(),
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
  records_per_file: 100,
  archive_format: 'jsonl',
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

function mountSettings(props: { section?: 'all' | 'batches' | 'config' } = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: {
      en: { ...common, admin: { ...adminSettings, backup: { s3: { testConnection: 'Test connection', testSuccess: 'Passed' } } } },
    },
    missingWarn: false,
  })
  return mount(RawdataSettings, {
    props,
    global: {
      plugins: [i18n],
      stubs: {
        GroupSelector: true,
        OpenAIFastPolicyUserSelector: true,
        TotpStepUpDialog: true,
        ConfirmDialog: {
          template: '<div v-if="show" class="confirm-dialog"><slot /><button class="confirm-ok" @click="$emit(\'confirm\')">ok</button></div>',
          props: ['show', 'title', 'message', 'confirmText', 'danger'],
          emits: ['confirm', 'cancel'],
        },
        teleport: true,
      },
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
      stats: { saved: 0, open_records: 0, pending: 0, uploaded: 0, dropped: {} },
    })
    mocks.listBatches.mockResolvedValue({ node: 'gateway-2', batches: [] })
    mocks.listS3Objects.mockResolvedValue({
      objects: [],
      s3_capabilities: { checked: true, can_list: true, can_delete: true },
    })
  })

  it('使用站内 Select 与 Toggle 组件库，配置区无原生 select/checkbox，并正确提交白名单', async () => {
    mocks.updateConfig.mockResolvedValue({ ...initial, version: 4, enabled: true, model_allowlist: ['gpt-6-astra', 'gemini-4-carbon'] })
    const wrapper = mountSettings()
    await flushPromises()

    expect(wrapper.find('select').exists()).toBe(false)
    expect(wrapper.find('fieldset input[type="checkbox"]').exists()).toBe(false)
    expect(wrapper.findAllComponents(Select)).toHaveLength(1)
    expect(wrapper.text()).toContain('Excluded users')

    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    // 未修改时保存按钮禁用
    expect(save.attributes('disabled')).toBeDefined()
    expect(wrapper.find('#rawdata-local-quota').exists()).toBe(false)
    expect(wrapper.find('#rawdata-records').exists()).toBe(false)
    expect(wrapper.text()).toContain('10 GB')
    expect(wrapper.get<HTMLInputElement>('#rawdata-retention').element.value).toBe('24')

    await wrapper.get('[role="switch"]').trigger('click')
    expect(save.attributes('disabled')).toBeDefined()

    // 含空格的非法模型 ID 会直接点名具体项
    await wrapper.get('#rawdata-models').setValue('gpt-6-astra\nGemini 4 Carbon')
    expect(wrapper.text()).toContain('Gemini 4 Carbon')
    expect(save.attributes('disabled')).toBeDefined()

    await wrapper.get('#rawdata-models').setValue('gpt-6-astra, gemini-4-carbon\ngpt-6-astra')
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith({
      expected_version: 3,
      enabled: true,
      group_ids: [5],
      user_scope: 'all',
      user_ids: [],
      model_allowlist: ['gpt-6-astra', 'gemini-4-carbon'],
      records_per_file: 100,
      archive_format: 'jsonl',
      retention_hours: 24,
      memory_limit_gb: 5,
      disk_limit_gb: 30,
      seal_size_gb: 10,
      storage_mode: 'local',
      pause_upload: false,
      clear_secret_access_key: undefined,
      s3: undefined,
    })
    wrapper.unmount()
  })

  it('fills capture limit defaults for older configs, validates ranges and saves edited limits', async () => {
    mocks.updateConfig.mockResolvedValue({ ...initial, version: 4, memory_limit_gb: 8, disk_limit_gb: 50, seal_size_gb: 2 })
    const wrapper = mountSettings({ section: 'config' })
    await flushPromises()
    const value = (id: string) => wrapper.get<HTMLInputElement>(`#rawdata-${id}`).element.value
    expect([value('memory-limit'), value('disk-limit'), value('seal-size')]).toEqual(['5', '30', '10'])
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!

    await wrapper.get('#rawdata-seal-size').setValue('11')
    expect(wrapper.text()).toContain('Auto-seal size (GB) must be a whole number from 1 to 10.')
    expect(save.attributes('disabled')).toBeDefined()

    await wrapper.get('#rawdata-seal-size').setValue('2')
    await wrapper.get('#rawdata-disk-limit').setValue('1')
    expect(wrapper.text()).toContain('The capture disk limit cannot be smaller than the auto-seal size.')
    expect(save.attributes('disabled')).toBeDefined()

    await wrapper.get('#rawdata-disk-limit').setValue('50')
    await wrapper.get('#rawdata-memory-limit').setValue('8')
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      memory_limit_gb: 8, disk_limit_gb: 50, seal_size_gb: 2,
    }))
    expect([value('memory-limit'), value('disk-limit'), value('seal-size')]).toEqual(['8', '50', '2'])
    wrapper.unmount()
  })

  it('saves only the excluded users and includes everyone again when the list is cleared', async () => {
    const wrapper = mountSettings({ section: 'config' })
    await flushPromises()
    const picker = wrapper.getComponent(OpenAIFastPolicyUserSelector)
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    expect(picker.props('modelValue')).toEqual([])

    const excluded = { ...initial, version: 4, user_scope: 'excluded', user_ids: [19] } satisfies RawdataConfig
    mocks.updateConfig.mockResolvedValueOnce(excluded)
    picker.vm.$emit('update:modelValue', [19])
    await flushPromises()
    await save.trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({
      expected_version: 3, user_scope: 'excluded', user_ids: [19],
    }))
    expect(picker.props('modelValue')).toEqual([19])

    mocks.updateConfig.mockResolvedValueOnce({ ...initial, version: 5 })
    picker.vm.$emit('update:modelValue', [])
    await flushPromises()
    await save.trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({
      expected_version: 4, user_scope: 'all', user_ids: [],
    }))
    wrapper.unmount()
  })

  it('preserves a legacy inclusion list on unrelated saves and starts an empty exclusion list on explicit switch', async () => {
    const legacy = { ...initial, user_scope: 'selected', user_ids: [7, 11] } satisfies RawdataConfig
    mocks.getConfig.mockResolvedValue(legacy)
    mocks.updateConfig.mockResolvedValueOnce({ ...legacy, version: 4, retention_hours: 20 })
    const wrapper = mountSettings({ section: 'config' })
    await flushPromises()
    expect(wrapper.text()).toContain('Only capture these users (legacy rule)')
    expect(wrapper.getComponent(OpenAIFastPolicyUserSelector).props('modelValue')).toEqual([7, 11])
    await wrapper.get('#rawdata-retention').setValue('20')
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    await save.trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({ user_scope: 'selected', user_ids: [7, 11] }))

    await wrapper.findAll('button').find(button => button.text() === 'Switch to an exclusion list')!.trigger('click')
    const picker = wrapper.getComponent(OpenAIFastPolicyUserSelector)
    expect(picker.props('modelValue')).toEqual([])
    expect(wrapper.text()).toContain('Excluded users')
    expect(mocks.updateConfig).toHaveBeenCalledTimes(1)
    picker.vm.$emit('update:modelValue', [22])
    await flushPromises()
    mocks.updateConfig.mockResolvedValueOnce({ ...initial, version: 5, user_scope: 'excluded', user_ids: [22] })
    await save.trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({ user_scope: 'excluded', user_ids: [22] }))
    wrapper.unmount()
  })

  it('preserves saved retention when saving S3 settings with an unfinished local edit', async () => {
    const s3Config = { ...initial, retention_hours: 48, local_quota_gib: 8, storage_mode: 's3', s3: savedS3 } satisfies RawdataConfig
    mocks.getConfig.mockResolvedValue(s3Config)
    mocks.updateConfig.mockResolvedValue({ ...s3Config, version: 4, pause_upload: true })
    const wrapper = mountSettings({ section: 'config' })
    await flushPromises()
    expect(wrapper.find('#rawdata-local-quota').exists()).toBe(false)
    const storage = wrapper.findAllComponents(Select).find(select => select.props('ariaLabel') === 'Storage')!
    storage.vm.$emit('update:modelValue', 'local')
    await flushPromises()
    await wrapper.get('#rawdata-retention').setValue('')
    storage.vm.$emit('update:modelValue', 's3')
    await flushPromises()
    expect(wrapper.find('#rawdata-retention').exists()).toBe(false)
    await wrapper.get('[aria-labelledby="rawdata-pause-upload-label"]').trigger('click')
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    await save.trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      expected_version: 3,
      storage_mode: 's3',
      retention_hours: 48,
      pause_upload: true,
    }))
    wrapper.unmount()
  })

  it('requires a new S3 secret before testing a different storage destination', async () => {
    mocks.getConfig.mockResolvedValue({ ...initial, storage_mode: 's3', s3: savedS3 })
    mocks.testStorage.mockResolvedValue({ ok: true, s3_capabilities: { checked: true, can_list: true, can_delete: false } })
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
    expect(mocks.showSuccess).toHaveBeenCalledWith(
      'S3 write test succeeded (no delete permission detected; remote delete buttons will be disabled).',
    )
    wrapper.unmount()
  })

  it('asks to clear the saved secret via Toggle only when local-storage action is enabled', async () => {
    mocks.getConfig.mockResolvedValue({ ...initial, s3: savedS3 })
    mocks.updateConfig.mockResolvedValue({ ...initial, version: 4, s3: { ...savedS3, secret_access_key_configured: false } })
    const wrapper = mountSettings()
    await flushPromises()
    expect(wrapper.text()).toContain('Files on gateway node gateway-2')

    const clearSwitch = wrapper.get('[aria-labelledby="rawdata-clear-secret-label"]')
    await clearSwitch.trigger('click')
    const save = wrapper.findAll('button').find(button => button.text() === 'Save capture settings')!
    await save.trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      storage_mode: 'local',
      clear_secret_access_key: true,
      s3: undefined,
    }))
    expect(wrapper.find('[aria-labelledby="rawdata-clear-secret-label"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('展示凑包进度、支持手动封存与本机多选批量删除', async () => {
    mocks.getStatus.mockResolvedValue({
      node: 'gateway-1',
      active_version: 3,
      ready: true,
      stats: { saved: 100, open_records: 34, open_records_by_model: { alpha: 30, beta: 4 }, pending: 0, uploaded: 1, dropped: {} },
    })
    mocks.listBatches.mockResolvedValue({
      node: 'gateway-1',
      batches: [
        {
          id: 'b-1',
          filename: 'b-1.zip',
          created_at: '2026-12-07T02:00:00Z',
          expires_at: '2026-12-08T02:00:00Z',
          records: 100,
          bytes: 102400,
          models: { 'gpt-6.2-sol': 60, 'claude-opus-5-5': 40 },
          status: 'local',
          checksum: 'abc',
        },
        {
          id: 'b-2',
          filename: 'b-2.zip',
          created_at: '2026-12-07T03:00:00Z',
          expires_at: '2026-12-08T03:00:00Z',
          records: 100,
          bytes: 204800,
          models: { 'gpt-6.2-sol': 100 },
          status: 'local',
          checksum: 'def',
        },
      ],
    })
    mocks.flushBatch.mockResolvedValue({ flushed: true })
    mocks.batchDeleteBatches.mockResolvedValue({ deleted_ids: ['b-1', 'b-2'], s3_deleted: [] })

    const wrapper = mountSettings({ section: 'batches' })
    await flushPromises()

    expect(wrapper.text()).toContain('34')
    expect(wrapper.text()).toContain('Buffered records by model')
    expect(wrapper.text()).toMatch(/alpha\s*30/)
    expect(wrapper.text()).toMatch(/beta\s*4/)
    expect(wrapper.text()).toContain('gpt-6.2-sol')
    expect(wrapper.text()).toContain('160')
    expect(wrapper.text()).toContain('claude-opus-5-5')

    const flushBtn = wrapper.findAll('button').find(button => button.text() === 'Seal open batches for all models')!
    expect(flushBtn.attributes('disabled')).toBeUndefined()
    await flushBtn.trigger('click')
    await flushPromises()
    expect(mocks.flushBatch).toHaveBeenCalledOnce()

    // 全选当前页并触发批量删除
    await wrapper.get('input[aria-label="Select all"]').trigger('change')
    const batchDelBtn = wrapper.findAll('button').find(button => button.text().includes('Delete selected (2)'))!
    expect(batchDelBtn.attributes('disabled')).toBeUndefined()
    await batchDelBtn.trigger('click')
    await wrapper.get('.confirm-ok').trigger('click')
    await flushPromises()

    expect(mocks.batchDeleteBatches).toHaveBeenCalledWith(['b-1', 'b-2'], false)
    wrapper.unmount()
  })

  it('reloads local and S3 lists after a fast manual upload finishes', async () => {
    mocks.getConfig.mockResolvedValue({ ...initial, enabled: true, storage_mode: 's3', s3: savedS3 })
    mocks.listBatches.mockResolvedValue({
      node: 'gateway-1',
      batches: [{
        id: 'local-1',
        filename: 'local-1.jsonl',
        created_at: '2026-12-07T03:00:00Z',
        records: 3,
        bytes: 128,
        models: { 'gpt-6.2-sol': 3 },
        status: 'local',
        checksum: 'abc',
      }],
    })
    mocks.listS3Objects.mockResolvedValue({
      objects: [],
      s3_capabilities: { checked: true, can_list: true, can_delete: true },
    })
    mocks.uploadBatch.mockImplementation(async () => {
      mocks.listBatches.mockResolvedValue({ node: 'gateway-1', batches: [] })
      mocks.listS3Objects.mockResolvedValue({
        objects: [{
          key: 'rawdata/local-1.jsonl',
          filename: 'local-1.jsonl',
          bytes: 128,
          last_modified: '2026-12-07T03:01:00Z',
        }],
        s3_capabilities: { checked: true, can_list: true, can_delete: true },
      })
      return { queued: true }
    })

    const wrapper = mountSettings({ section: 'batches' })
    await flushPromises()
    const listCallsBefore = mocks.listBatches.mock.calls.length
    const s3CallsBefore = mocks.listS3Objects.mock.calls.length
    await wrapper.findAll('button').find(button => button.text() === 'Upload')!.trigger('click')
    await flushPromises()

    expect(mocks.uploadBatch).toHaveBeenCalledWith('local-1')
    expect(mocks.listBatches.mock.calls.length).toBeGreaterThan(listCallsBefore)
    expect(mocks.listS3Objects.mock.calls.length).toBeGreaterThan(s3CallsBefore)
    expect(wrapper.findAll('button').some(button => button.text() === 'Upload')).toBe(false)
    expect(wrapper.text()).toContain('local-1.jsonl')
    wrapper.unmount()
  })

  it('hands a large archive to browser downloads without locking refresh', async () => {
    mocks.listBatches.mockResolvedValue({ node: 'gateway-1', batches: [{
      id: 'large-batch',
      filename: 'large.jsonl',
      created_at: '2026-12-07T03:00:00Z',
      records: 100,
      bytes: 10_000_000_000,
      models: { 'gpt-6.2-sol': 100 },
      status: 'local',
      checksum: 'def',
    }] })
    let deliverGrant!: (url: string) => void
    mocks.prepareBatchDownload.mockReturnValue(new Promise<string>(resolve => {
      deliverGrant = resolve
    }))
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.getAttribute('href')).toBe('/api/v1/rawdata-download/test-grant')
      expect(this.download).toBe('large.jsonl')
    })
    const wrapper = mountSettings({ section: 'batches' })
    try {
      await flushPromises()
      await wrapper.findAll('button').find(button => button.text() === 'Download')!.trigger('click')
      expect(mocks.prepareBatchDownload).toHaveBeenCalledWith('large-batch')
      const refresh = wrapper.findAll('button').find(button => button.text() === 'Refresh')!
      expect(refresh.attributes('disabled')).toBeUndefined()
      await refresh.trigger('click')
      await flushPromises()
      expect(mocks.listBatches).toHaveBeenCalledTimes(2)
      deliverGrant('/api/v1/rawdata-download/test-grant')
      await flushPromises()
      expect(click).toHaveBeenCalledOnce()
      expect(mocks.showError).not.toHaveBeenCalled()
    } finally {
      click.mockRestore()
      wrapper.unmount()
    }
  })

  it('S3 无删除权限时自动置灰远端删除按钮与联动删除开关，有权限时允许批量删除 S3 文件', async () => {
    mocks.getConfig.mockResolvedValue({ ...initial, storage_mode: 's3', s3: savedS3 })
    mocks.getStatus.mockResolvedValue({
      node: 'gateway-1',
      active_version: 3,
      ready: true,
      s3_capabilities: { checked: true, can_list: true, can_delete: false },
      stats: { saved: 100, open_records: 0, pending: 0, uploaded: 1, dropped: {} },
    })
    mocks.listS3Objects.mockResolvedValue({
      objects: [
        { key: 'rawdata/2026-12-07/gpt-6.2-sol/b-1.jsonl', filename: '2026-12-07/gpt-6.2-sol/b-1.jsonl', bytes: 4096, last_modified: '2026-12-07T02:00:00Z' },
        { key: 'rawdata/b-2.zip', filename: 'b-2.zip', bytes: 4096, last_modified: '2026-12-07T02:00:00Z' },
      ],
      s3_capabilities: { checked: true, can_list: true, can_delete: false },
    })

    const noDeleteWrapper = mountSettings({ section: 'batches' })
    await flushPromises()

    // 无删除权限：S3 批量删除按钮、行删除按钮、行复选框全部置灰禁用
    const s3BatchBtn = noDeleteWrapper.findAll('button').find(b => b.text().includes('Delete selected S3'))!
    expect(s3BatchBtn.attributes('disabled')).toBeDefined()
    const s3RowCheckbox = noDeleteWrapper.get('input[aria-label="2026-12-07/gpt-6.2-sol/b-1.jsonl"]')
    expect(s3RowCheckbox.attributes('disabled')).toBeDefined()
    expect(noDeleteWrapper.text()).toContain('Current S3 credential lacks delete permission')
    const downloadURL = 'https://objects.example.invalid/archive.jsonl?X-Amz-Signature=test'
    mocks.prepareS3Download.mockResolvedValue(downloadURL)
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.href).toBe(downloadURL)
      expect(this.download).toBe('b-1.jsonl')
    })
    try {
      const download = noDeleteWrapper.findAll('button').find(button => button.text() === 'Download')!
      expect(download.attributes('disabled')).toBeUndefined()
      await download.trigger('click')
      await flushPromises()
      expect(mocks.prepareS3Download).toHaveBeenCalledWith('2026-12-07/gpt-6.2-sol/b-1.jsonl')
      expect(click).toHaveBeenCalledOnce()
    } finally {
      click.mockRestore()
    }
    noDeleteWrapper.unmount()

    // 有删除权限：勾选并批量删除 S3 对象成功
    mocks.getStatus.mockResolvedValue({
      node: 'gateway-1',
      active_version: 3,
      ready: true,
      s3_capabilities: { checked: true, can_list: true, can_delete: true },
      stats: { saved: 100, open_records: 0, pending: 0, uploaded: 1, dropped: {} },
    })
    mocks.listS3Objects.mockResolvedValue({
      objects: [
        { key: 'rawdata/2026-12-07/gpt-6.2-sol/b-1.jsonl', filename: '2026-12-07/gpt-6.2-sol/b-1.jsonl', bytes: 4096, last_modified: '2026-12-07T02:00:00Z' },
        { key: 'rawdata/b-2.zip', filename: 'b-2.zip', bytes: 4096, last_modified: '2026-12-07T02:00:00Z' },
      ],
      s3_capabilities: { checked: true, can_list: true, can_delete: true },
    })
    mocks.deleteS3Objects.mockResolvedValue({
      deleted: ['2026-12-07/gpt-6.2-sol/b-1.jsonl'],
      s3_capabilities: { checked: true, can_list: true, can_delete: true },
    })

    const fullWrapper = mountSettings({ section: 'batches' })
    await flushPromises()

    const checkbox = fullWrapper.get('input[aria-label="2026-12-07/gpt-6.2-sol/b-1.jsonl"]')
    expect(checkbox.attributes('disabled')).toBeUndefined()
    await checkbox.trigger('change')
    const deleteS3Btn = fullWrapper.findAll('button').find(b => b.text().includes('Delete selected S3 (1)'))!
    expect(deleteS3Btn.attributes('disabled')).toBeUndefined()
    await deleteS3Btn.trigger('click')
    await fullWrapper.get('.confirm-ok').trigger('click')
    await flushPromises()

    expect(mocks.deleteS3Objects).toHaveBeenCalledWith(['2026-12-07/gpt-6.2-sol/b-1.jsonl'])
    expect(fullWrapper.find('input[aria-label="b-2.zip"]').exists()).toBe(true)
    fullWrapper.unmount()
  })
})
