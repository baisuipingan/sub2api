import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, KeepAlive } from 'vue'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import type {
  RawdataConfig,
  RawdataLocalFile,
  RawdataOverview,
  RawdataS3Object,
  RawdataUploadProgress,
} from '@/api/admin/rawdata'
import adminSettings from '@/i18n/locales/en/admin/settings'
import common from '@/i18n/locales/en/common'
import RawdataSettings from '../RawdataSettings.vue'
import { beijingToday } from '../rawdata/shared'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  setUploadPause: vi.fn(),
  testStorage: vi.fn(),
  getOverview: vi.fn(),
  uploadFile: vi.fn(),
  listS3Objects: vi.fn(),
  prepareS3Download: vi.fn(),
  deleteS3Objects: vi.fn(),
  getGroups: vi.fn(),
  listUsers: vi.fn(),
  getUserById: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/rawdata', () => ({
  getConfig: mocks.getConfig,
  updateConfig: mocks.updateConfig,
  setUploadPause: mocks.setUploadPause,
  testStorage: mocks.testStorage,
  getOverview: mocks.getOverview,
  uploadFile: mocks.uploadFile,
  listS3Objects: mocks.listS3Objects,
  prepareS3Download: mocks.prepareS3Download,
  deleteS3Objects: mocks.deleteS3Objects,
}))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: { getAll: mocks.getGroups },
    users: { list: mocks.listUsers, getById: mocks.getUserById },
  },
}))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ showError: mocks.showError, showSuccess: mocks.showSuccess }),
}))

enableAutoUnmount(afterEach)

const caps = { checked: true, can_write: true, can_list: true, can_delete: true }

const savedS3 = {
  endpoint: 'https://objects.example.invalid',
  region: 'auto',
  bucket: 'gateway-samples',
  prefix: 'rawdata',
  access_key_id: 'test-id',
  force_path_style: true,
  secret_access_key_configured: true,
}

function makeConfig(overrides: Partial<RawdataConfig> = {}): RawdataConfig {
  return {
    version: 3,
    enabled: true,
    pause_upload: false,
    group_ids: [5],
    excluded_user_ids: [],
    model_allowlist: ['gpt-6-astra', 'gemini-4-carbon'],
    memory_limit_gb: 5,
    disk_limit_gb: 30,
    seal_size_gb: 10,
    upload_concurrency: 2,
    s3: { ...savedS3 },
    ...overrides,
  }
}

function makeOverview(overrides: Partial<RawdataOverview> = {}): RawdataOverview {
  return {
    node: 'gateway-1',
    ready: true,
    capturing: true,
    paused: false,
    bucket: 'gateway-samples',
    prefix: 'rawdata',
    since: '2026-12-11T00:00:00Z',
    written: 42,
    dropped: {},
    memory_bytes: 0,
    memory_limit_bytes: 5e9,
    disk_bytes: 1e9,
    disk_limit_bytes: 30e9,
    seal_bytes: 10e9,
    upload: null,
    last_upload_error: '',
    models: [],
    s3_capabilities: { ...caps },
    ...overrides,
  }
}

function localFile(overrides: Partial<RawdataLocalFile>): RawdataLocalFile {
  return {
    id: 'f',
    filename: 'gpt-6-astra/2026-12-11/part-0001.jsonl',
    data_date: '2026-12-11',
    created_at: '2026-12-11T01:00:00Z',
    records: 1,
    bytes: 1,
    state: 'queued',
    error: '',
    ...overrides,
  }
}

const writingFile = localFile({ id: 'w1', filename: 'gpt-6-astra/2026-12-11/part-0003.jsonl', records: 120, bytes: 2.5e9, state: 'writing' })
const uploadingFile = localFile({ id: 'p1', filename: 'gpt-6-astra/2026-12-11/part-0002.jsonl', records: 900, bytes: 10e9, state: 'uploading' })
const failedFile = localFile({ id: 'p0', filename: 'gpt-6-astra/2026-12-10/part-0009.jsonl', data_date: '2026-12-10', state: 'failed', error: 'store_rejected' })
const progress: RawdataUploadProgress = {
  file_id: 'p1',
  manual: false,
  sent_bytes: 4e9,
  total_bytes: 10e9,
  bytes_per_second: 50e6,
  started_at: '2026-12-11T02:00:00Z',
}

function s3Object(name: string): RawdataS3Object {
  return {
    key: `rawdata/2026-12-11/gpt-6-astra/${name}`,
    filename: `2026-12-11/gpt-6-astra/${name}`,
    date: '2026-12-11',
    model: 'gpt-6-astra',
    bytes: 1e9,
    last_modified: '2026-12-11T03:00:00Z',
  }
}

const users = [
  { id: 1, email: 'ann@example.com', username: 'ann' },
  { id: 2, email: 'bob@example.com', username: 'bob' },
  { id: 3, email: 'cai@example.com', username: 'cai' },
]

/** 配置页取总人数时 page_size 为 1，选择器每页 20 */
async function listUsersImpl(_page: number, pageSize: number) {
  return pageSize === 1 ? { items: [], total: 12 } : { items: users, total: users.length }
}

const stubs = {
  GroupSelector: true,
  TotpStepUpDialog: true,
  Pagination: true,
  teleport: true,
  ConfirmDialog: {
    props: ['show', 'title', 'message', 'confirmText', 'danger'],
    emits: ['confirm', 'cancel'],
    template:
      '<div v-if="show" class="confirm-dialog">{{ message }}<button class="confirm-ok" @click="$emit(\'confirm\')">ok</button><button class="confirm-cancel" @click="$emit(\'cancel\')">cancel</button></div>',
  },
  BaseDialog: {
    props: ['show', 'title', 'width', 'closeLabel'],
    emits: ['close'],
    template: '<div v-if="show" class="base-dialog"><slot /><slot name="footer" /></div>',
  },
  SearchInput: {
    props: ['modelValue', 'placeholder'],
    emits: ['update:modelValue', 'search'],
    template:
      '<input class="search-input" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" @keydown.enter="$emit(\'search\', modelValue)" />',
  },
  Select: {
    props: ['modelValue', 'options'],
    emits: ['update:modelValue'],
    template:
      '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option></select>',
  },
}

function globalOptions() {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: { en: { ...common, admin: adminSettings } },
    missingWarn: false,
    fallbackWarn: false,
  })
  return { plugins: [i18n, createPinia()], stubs }
}

function mountSettings(section: 'data' | 'config' = 'data') {
  return mount(RawdataSettings, { props: { section }, global: globalOptions() })
}

/** 模拟路由层 keep-alive：show=false 时页面被停用但不卸载 */
const KeepAliveHost = defineComponent({
  props: { show: { type: Boolean, default: true } },
  setup(props) {
    return () => h(KeepAlive, null, { default: () => (props.show ? h(RawdataSettings, { section: 'data' }) : null) })
  },
})

async function advance(ms: number) {
  await vi.advanceTimersByTimeAsync(ms)
  await flushPromises()
}

beforeEach(() => {
  vi.resetAllMocks()
  mocks.getConfig.mockResolvedValue(makeConfig())
  mocks.getGroups.mockResolvedValue([{ id: 5, name: 'Production', status: 'active' }])
  mocks.getOverview.mockResolvedValue(makeOverview())
  mocks.listS3Objects.mockResolvedValue({ objects: [], truncated: false, s3_capabilities: { ...caps } })
  mocks.listUsers.mockImplementation(listUsersImpl)
  mocks.getUserById.mockRejectedValue(new Error('not found'))
})

afterEach(() => {
  vi.useRealTimers()
})

describe('RawdataSettings data tab', () => {
  it('colors disk usage at the 80% and 95% thresholds', async () => {
    const cases: Array<[number, string]> = [
      [23.9e9, 'normal'],
      [24e9, 'warning'],
      [28.4e9, 'warning'],
      [28.5e9, 'danger'],
    ]
    for (const [diskBytes, level] of cases) {
      mocks.getOverview.mockResolvedValue(makeOverview({ disk_bytes: diskBytes, disk_limit_bytes: 30e9 }))
      const wrapper = mountSettings('data')
      await flushPromises()
      expect(wrapper.get('[data-testid="rawdata-disk"]').attributes('data-level')).toBe(level)
      wrapper.unmount()
    }
  })

  it('shows the status bar, the writing file, a pending upload with progress and speed, and models without data', async () => {
    mocks.getOverview.mockResolvedValue(
      makeOverview({
        dropped: { memory_limit: 3, disk_limit: 1, shutdown: 0 },
        disk_bytes: 29e9,
        upload: progress,
        models: [
          { model: 'gpt-6-astra', writing: writingFile, pending: [uploadingFile] },
          { model: 'gemini-4-carbon', writing: null, pending: [] },
        ],
      }),
    )
    const wrapper = mountSettings('data')
    await flushPromises()

    expect(wrapper.get('[data-testid="rawdata-state"]').text()).toBe('Capturing')
    expect(wrapper.text()).toContain('Node gateway-1')
    expect(wrapper.text()).toContain('42 written since start')
    expect(wrapper.get('[data-testid="rawdata-disk"]').attributes('data-level')).toBe('danger')

    const dropped = wrapper.get('[data-testid="rawdata-dropped"]')
    expect(dropped.text()).toBe('4 dropped')
    await dropped.trigger('click')
    const reasons = wrapper.findAll('#rawdata-drops li').map(li => li.text())
    expect(reasons).toEqual(['Memory limit reached3', 'Disk limit reached1'])

    const models = wrapper.findAll('[data-testid="rawdata-model"]')
    expect(models).toHaveLength(2)

    const writingRow = models[0].findAll('tr')[0]
    expect(writingRow.text()).toContain('gpt-6-astra')
    expect(writingRow.text()).toContain('120')
    expect(writingRow.text()).toContain('2.5 GB / 10 GB')
    expect(writingRow.text()).toContain('Writing')
    expect(writingRow.get('[data-testid="rawdata-upload-writing"]').attributes('disabled')).toBeUndefined()

    const pending = models[0].get('[data-testid="rawdata-pending"]')
    expect(pending.text()).toContain('part-0002.jsonl')
    expect(pending.text()).toContain('Uploading')
    const bar = pending.get('[data-testid="rawdata-progress"]')
    expect(bar.text()).toContain('40% · 4 GB / 10 GB')
    expect(bar.text()).toContain('50 MB/s · about 2m 00s left')
    // 正在上传的文件没有操作按钮
    expect(pending.find('[data-testid="rawdata-upload-pending"]').exists()).toBe(false)

    expect(models[1].text()).toContain('gemini-4-carbon')
    expect(models[1].text()).toContain('No open file')
    expect(wrapper.text()).toContain('first upload start time in Beijing')
    expect(models[1].get('[data-testid="rawdata-upload-writing"]').attributes('disabled')).toBeDefined()
  })

  it('upload now queues the file and is disabled while uploads are paused', async () => {
    mocks.getOverview.mockResolvedValue(
      makeOverview({ models: [{ model: 'gpt-6-astra', writing: writingFile, pending: [failedFile] }] }),
    )
    mocks.uploadFile.mockResolvedValue({ queued: true })
    const wrapper = mountSettings('data')
    await flushPromises()
    expect(mocks.getOverview).toHaveBeenCalledTimes(1)

    const retry = wrapper.get('[data-testid="rawdata-upload-pending"]')
    expect(retry.text()).toBe('Retry')
    expect(wrapper.get('[data-testid="rawdata-pending"]').text()).toContain('Rejected by bucket')

    await wrapper.get('[data-testid="rawdata-upload-writing"]').trigger('click')
    await flushPromises()
    expect(mocks.uploadFile).toHaveBeenCalledWith('w1')
    expect(mocks.showSuccess).toHaveBeenCalledWith(`${writingFile.filename} moved to the front of the upload queue`)
    expect(mocks.getOverview).toHaveBeenCalledTimes(2)

    await retry.trigger('click')
    await flushPromises()
    expect(mocks.uploadFile).toHaveBeenLastCalledWith('p0')
    wrapper.unmount()

    // 配置里暂停上传
    mocks.getConfig.mockResolvedValue(makeConfig({ pause_upload: true }))
    const paused = mountSettings('data')
    await flushPromises()
    expect(paused.get('[data-testid="rawdata-upload-writing"]').attributes('disabled')).toBeDefined()
    expect(paused.get('[data-testid="rawdata-upload-pending"]').attributes('disabled')).toBeDefined()
    paused.unmount()

    // 节点报告已暂停（例如磁盘满）
    mocks.getConfig.mockResolvedValue(makeConfig())
    mocks.getOverview.mockResolvedValue(
      makeOverview({ paused: true, models: [{ model: 'gpt-6-astra', writing: writingFile, pending: [] }] }),
    )
    const nodePaused = mountSettings('data')
    await flushPromises()
    expect(nodePaused.get('[data-testid="rawdata-upload-writing"]').attributes('disabled')).toBeDefined()
    const pausedHint = nodePaused.get('[data-testid="rawdata-paused-hint"]').text()
    expect(pausedHint).toContain('Uploads are paused')
    expect(pausedHint).toContain('across days')
    expect(pausedHint).toContain('10.0 GB')
    expect(nodePaused.get('[data-testid="rawdata-state"]').text()).toBe('Uploads paused')
    expect(mocks.uploadFile).toHaveBeenCalledTimes(2)
  })

  it('pause and resume send expected_version and keep unsaved settings edits', async () => {
    mocks.setUploadPause
      .mockResolvedValueOnce(makeConfig({ version: 4, pause_upload: true }))
      .mockResolvedValueOnce(makeConfig({ version: 5, pause_upload: false }))
    const wrapper = mountSettings('data')
    await flushPromises()

    // 配置 Tab 一直挂载，先留一处未保存的修改
    await wrapper.get('#rawdata-memory-limit').setValue(8)

    const pause = wrapper.get('[data-testid="rawdata-pause"]')
    expect(pause.text()).toBe('Pause uploads')
    await pause.trigger('click')
    await flushPromises()
    expect(mocks.setUploadPause).toHaveBeenCalledWith(3, true)
    expect(mocks.showSuccess).toHaveBeenCalledWith('Uploads paused')
    expect(pause.text()).toBe('Resume uploads')

    await pause.trigger('click')
    await flushPromises()
    expect(mocks.setUploadPause).toHaveBeenLastCalledWith(4, false)
    expect(mocks.showSuccess).toHaveBeenLastCalledWith('Uploads resumed')
    expect(pause.text()).toBe('Pause uploads')

    await wrapper.setProps({ section: 'config' })
    expect(wrapper.get<HTMLInputElement>('#rawdata-memory-limit').element.value).toBe('8')
    mocks.updateConfig.mockResolvedValue(makeConfig({ version: 6, memory_limit_gb: 8 }))
    await wrapper.get('[data-testid="rawdata-save"]').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0]).toMatchObject({ expected_version: 5, memory_limit_gb: 8 })
  })

  it('polls every 2s while uploading, every 10s otherwise, and stops while deactivated', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const uploading = makeOverview({ upload: progress, models: [{ model: 'gpt-6-astra', writing: null, pending: [uploadingFile] }] })
    mocks.getOverview.mockResolvedValueOnce(uploading).mockResolvedValueOnce(uploading).mockResolvedValue(makeOverview())

    const wrapper = mount(KeepAliveHost, { props: { show: true }, global: globalOptions() })
    await flushPromises()
    expect(mocks.getOverview).toHaveBeenCalledTimes(1)

    await advance(1999)
    expect(mocks.getOverview).toHaveBeenCalledTimes(1)
    await advance(1)
    expect(mocks.getOverview).toHaveBeenCalledTimes(2)
    // 第 3 次返回空闲状态，之后改为 10 秒
    await advance(2000)
    expect(mocks.getOverview).toHaveBeenCalledTimes(3)
    await advance(9999)
    expect(mocks.getOverview).toHaveBeenCalledTimes(3)
    await advance(1)
    expect(mocks.getOverview).toHaveBeenCalledTimes(4)

    await wrapper.setProps({ show: false })
    await advance(30_000)
    expect(mocks.getOverview).toHaveBeenCalledTimes(4)

    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(mocks.getOverview).toHaveBeenCalledTimes(5)
  })

  it('stops polling on the settings tab and while the browser tab is hidden', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const wrapper = mountSettings('data')
    await flushPromises()
    expect(mocks.getOverview).toHaveBeenCalledTimes(1)

    await wrapper.setProps({ section: 'config' })
    await advance(30_000)
    expect(mocks.getOverview).toHaveBeenCalledTimes(1)

    await wrapper.setProps({ section: 'data' })
    await flushPromises()
    expect(mocks.getOverview).toHaveBeenCalledTimes(2)

    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' })
    try {
      document.dispatchEvent(new Event('visibilitychange'))
      await advance(30_000)
      expect(mocks.getOverview).toHaveBeenCalledTimes(2)
    } finally {
      Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' })
    }
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(mocks.getOverview).toHaveBeenCalledTimes(3)
  })
})

describe('RawdataSettings bucket files', () => {
  it('lists bucket files for the chosen date and model', async () => {
    const wrapper = mountSettings('data')
    await flushPromises()
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(1)
    expect(mocks.listS3Objects).toHaveBeenLastCalledWith({ date: beijingToday(), model: undefined })

    await wrapper.get('#rawdata-bucket-date').setValue('2026-12-10')
    await flushPromises()
    expect(mocks.listS3Objects).toHaveBeenLastCalledWith({ date: '2026-12-10', model: undefined })

    const options = wrapper.findAll('#rawdata-bucket-model option').map(option => option.text())
    expect(options).toEqual(['All models', 'gpt-6-astra', 'gemini-4-carbon'])
    await wrapper.get('#rawdata-bucket-model').setValue('gpt-6-astra')
    await flushPromises()
    expect(mocks.listS3Objects).toHaveBeenLastCalledWith({ date: '2026-12-10', model: 'gpt-6-astra' })
  })

  it('deletes only after confirmation and hides delete without permission', async () => {
    const first = s3Object('a.jsonl')
    const second = s3Object('b.jsonl')
    mocks.listS3Objects.mockResolvedValue({ objects: [first, second], truncated: false, s3_capabilities: { ...caps } })
    mocks.deleteS3Objects.mockResolvedValue({ deleted: [first.filename], s3_capabilities: { ...caps } })
    const wrapper = mountSettings('data')
    await flushPromises()

    let rows = wrapper.findAll('[data-testid="rawdata-bucket-row"]')
    expect(rows).toHaveLength(2)

    // 取消时不删除
    await rows[1].get('[data-testid="rawdata-bucket-delete"]').trigger('click')
    await wrapper.get('.confirm-cancel').trigger('click')
    expect(wrapper.find('.confirm-dialog').exists()).toBe(false)

    await rows[0].get('[data-testid="rawdata-bucket-delete"]').trigger('click')
    expect(mocks.deleteS3Objects).not.toHaveBeenCalled()
    expect(wrapper.get('.confirm-dialog').text()).toContain('Delete a.jsonl?')
    await wrapper.get('.confirm-ok').trigger('click')
    await flushPromises()

    expect(mocks.deleteS3Objects).toHaveBeenCalledTimes(1)
    expect(mocks.deleteS3Objects).toHaveBeenCalledWith([first.filename])
    rows = wrapper.findAll('[data-testid="rawdata-bucket-row"]')
    expect(rows).toHaveLength(1)
    expect(rows[0].text()).toContain('b.jsonl')
    expect(mocks.showSuccess).toHaveBeenCalledWith('Deleted 1 files')
    wrapper.unmount()

    mocks.listS3Objects.mockResolvedValue({
      objects: [first, second],
      truncated: false,
      s3_capabilities: { ...caps, can_delete: false },
    })
    const readOnly = mountSettings('data')
    await flushPromises()
    expect(readOnly.findAll('[data-testid="rawdata-bucket-row"]')).toHaveLength(2)
    expect(readOnly.find('[data-testid="rawdata-bucket-delete"]').exists()).toBe(false)
    expect(readOnly.find('[data-testid="rawdata-bucket-delete-selected"]').exists()).toBe(false)
    expect(readOnly.find('[data-testid="rawdata-bucket-row"] input[type="checkbox"]').exists()).toBe(false)
  })
})

describe('RawdataSettings config tab', () => {
  it('describes size-only uploads and warns when separate model files could fill the shared disk', async () => {
    const wrapper = mountSettings('config')
    await flushPromises()
    await wrapper.get('[data-testid="rawdata-limits-toggle"]').trigger('click')
    expect(wrapper.get('#rawdata-seal-size-hint').text()).toContain('stay open overnight')
    const hint = '[data-testid="rawdata-capacity-hint"]'
    expect(wrapper.find(hint).exists()).toBe(false)
    await wrapper.get('#rawdata-disk-limit').setValue(15)
    expect(wrapper.get(hint).text()).toContain('2 models')
    expect(wrapper.get('[data-testid="rawdata-save"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('#rawdata-seal-size').setValue(5)
    expect(wrapper.find(hint).exists()).toBe(false)
  })

  it('saves without pause_upload and leaves out the secret when it is blank', async () => {
    mocks.updateConfig.mockResolvedValue(makeConfig({ version: 4, memory_limit_gb: 8 }))
    const wrapper = mountSettings('config')
    await flushPromises()

    const save = wrapper.get('[data-testid="rawdata-save"]')
    expect(save.attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="rawdata-limits-toggle"]').trigger('click')
    await wrapper.get('#rawdata-memory-limit').setValue(8)
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledTimes(1)
    const payload = mocks.updateConfig.mock.calls[0][0]
    expect(payload).toEqual({
      expected_version: 3,
      enabled: true,
      group_ids: [5],
      excluded_user_ids: [],
      model_allowlist: ['gpt-6-astra', 'gemini-4-carbon'],
      memory_limit_gb: 8,
      disk_limit_gb: 30,
      seal_size_gb: 10,
      upload_concurrency: 2,
      s3: {
        endpoint: 'https://objects.example.invalid',
        region: 'auto',
        bucket: 'gateway-samples',
        prefix: 'rawdata',
        force_path_style: true,
        access_key_id: 'test-id',
      },
    })
    expect(payload).not.toHaveProperty('pause_upload')
    expect(payload.s3).not.toHaveProperty('secret_access_key')
    expect(mocks.showSuccess).toHaveBeenCalledWith('Saved')
    expect(save.attributes('disabled')).toBeDefined()
  })

  it('keeps the enable switch off until the bucket passes the connection test', async () => {
    mocks.getConfig.mockResolvedValue(makeConfig({ enabled: false, s3: null }))
    mocks.testStorage.mockResolvedValue({ ok: true, s3_capabilities: { ...caps } })
    mocks.updateConfig.mockResolvedValue(makeConfig({ version: 4 }))
    const wrapper = mountSettings('config')
    await flushPromises()

    const toggle = () => wrapper.get('[data-testid="rawdata-enabled"]')
    const testButton = () => wrapper.get('[data-testid="rawdata-test-storage"]')
    expect(toggle().attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="rawdata-enable-hint"]').text()).toBe(
      'Fill in the bucket and pass the connection test before enabling capture.',
    )
    expect(testButton().attributes('disabled')).toBeDefined()

    await wrapper.get('#rawdata-s3-bucket').setValue('gateway-samples')
    await wrapper.get('#rawdata-s3-access_key_id').setValue('test-id')
    await wrapper.get('#rawdata-s3-secret').setValue('test-secret')
    expect(testButton().attributes('disabled')).toBeUndefined()
    expect(toggle().attributes('disabled')).toBeDefined()

    await testButton().trigger('click')
    await flushPromises()
    expect(mocks.testStorage).toHaveBeenCalledWith(3, {
      endpoint: '',
      region: 'us-east-1',
      bucket: 'gateway-samples',
      prefix: '',
      force_path_style: false,
      access_key_id: 'test-id',
      secret_access_key: 'test-secret',
    })
    expect(wrapper.findAll('[data-testid="rawdata-capability"]').map(cap => cap.attributes('data-ok'))).toEqual(['true', 'true', 'true'])
    expect(toggle().attributes('disabled')).toBeUndefined()

    await toggle().trigger('click')
    expect(toggle().attributes('aria-checked')).toBe('true')
    await wrapper.get('[data-testid="rawdata-save"]').trigger('click')
    await flushPromises()
    const payload = mocks.updateConfig.mock.calls[0][0]
    expect(payload.enabled).toBe(true)
    expect(payload.s3.secret_access_key).toBe('test-secret')
  })

  it('locks the page on a version conflict until reloaded', async () => {
    mocks.updateConfig.mockRejectedValue({ status: 409, reason: 'RAWDATA_CONFIG_CONFLICT', message: 'conflict' })
    const wrapper = mountSettings('config')
    await flushPromises()

    await wrapper.get('#rawdata-memory-limit').setValue(8)
    await wrapper.get('[data-testid="rawdata-save"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="rawdata-conflict"]').exists()).toBe(true)
    expect(mocks.showError).not.toHaveBeenCalled()
    expect(wrapper.get('fieldset').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="rawdata-pause"]').attributes('disabled')).toBeDefined()

    mocks.getConfig.mockResolvedValue(makeConfig({ version: 4 }))
    await wrapper.get('[data-testid="rawdata-conflict"] button').trigger('click')
    await flushPromises()
    expect(mocks.getConfig).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="rawdata-conflict"]').exists()).toBe(false)
    expect(wrapper.get('fieldset').attributes('disabled')).toBeUndefined()
  })
})

describe('RawdataSettings user picker', () => {
  it('unchecking, bulk actions and the excluded-only view update the exclusion list', async () => {
    mocks.updateConfig.mockResolvedValue(makeConfig({ version: 4, excluded_user_ids: [3] }))
    const wrapper = mountSettings('config')
    await flushPromises()

    const summary = () => wrapper.get('[data-testid="rawdata-users-summary"]').text()
    expect(summary()).toBe('All users (12 total) · 0 excluded')

    await wrapper.get('[data-testid="rawdata-open-picker"]').trigger('click')
    await flushPromises()
    expect(mocks.listUsers).toHaveBeenLastCalledWith(1, 20, { search: undefined })

    const box = (id: number) => wrapper.get<HTMLInputElement>(`input[data-user-id="${id}"]`)
    const count = () => wrapper.get('[data-testid="rawdata-picker-count"]').text()
    expect(users.every(user => box(user.id).element.checked)).toBe(true)
    expect(count()).toBe('0 excluded')

    await box(2).trigger('change')
    expect(box(2).element.checked).toBe(false)
    expect(count()).toBe('1 excluded')

    await wrapper.get('[data-testid="rawdata-picker-uncheck-page"]').trigger('click')
    expect(count()).toBe('3 excluded')
    await wrapper.get('[data-testid="rawdata-picker-check-page"]').trigger('click')
    expect(count()).toBe('0 excluded')

    await box(1).trigger('change')
    await box(3).trigger('change')
    expect(count()).toBe('2 excluded')

    await wrapper.get('[data-testid="rawdata-picker-only-excluded"]').trigger('click')
    await flushPromises()
    const rowTexts = () => wrapper.findAll('[data-testid="rawdata-picker-row"]').map(row => row.text())
    expect(rowTexts()).toHaveLength(2)
    expect(rowTexts()[0]).toContain('ann@example.com')
    expect(rowTexts()[1]).toContain('cai@example.com')

    // 在「只看已取消」里恢复的行不会立刻消失
    await box(1).trigger('change')
    expect(count()).toBe('1 excluded')
    expect(rowTexts()).toHaveLength(2)
    expect(mocks.getUserById).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="rawdata-picker-confirm"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('.base-dialog').exists()).toBe(false)
    expect(summary()).toBe('All users (12 total) · 1 excluded')
    const chips = wrapper.findAll('[data-testid="rawdata-excluded-chip"]')
    expect(chips).toHaveLength(1)
    expect(chips[0].text()).toContain('cai@example.com')

    await wrapper.get('[data-testid="rawdata-save"]').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0].excluded_user_ids).toEqual([3])
  })

  it('passes the search text and looks up a numeric ID that the list did not return', async () => {
    mocks.getUserById.mockResolvedValue({ id: 99, email: 'zed@example.com', username: 'zed' })
    const wrapper = mountSettings('config')
    await flushPromises()
    await wrapper.get('[data-testid="rawdata-open-picker"]').trigger('click')
    await flushPromises()

    mocks.listUsers.mockResolvedValue({ items: [], total: 0 })
    const search = wrapper.get('.search-input')
    await search.setValue('99')
    await search.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(mocks.listUsers).toHaveBeenLastCalledWith(1, 20, { search: '99' })
    expect(mocks.getUserById).toHaveBeenCalledWith(99)
    const rows = wrapper.findAll('[data-testid="rawdata-picker-row"]')
    expect(rows).toHaveLength(1)
    expect(rows[0].text()).toContain('zed@example.com')
  })

  it('resolves names for excluded users not on the list and restores them from chips', async () => {
    mocks.getConfig.mockResolvedValue(makeConfig({ excluded_user_ids: [99, 7] }))
    mocks.getUserById.mockImplementation(async (id: number) => {
      if (id === 99) return { id: 99, email: 'gone@example.com', username: 'gone' }
      throw new Error('not found')
    })
    mocks.updateConfig.mockResolvedValue(makeConfig({ version: 4, excluded_user_ids: [7] }))
    const wrapper = mountSettings('config')
    await flushPromises()

    expect(mocks.getUserById).toHaveBeenCalledWith(99, true)
    expect(mocks.getUserById).toHaveBeenCalledWith(7, true)
    const chips = wrapper.findAll('[data-testid="rawdata-excluded-chip"]')
    expect(chips.map(chip => chip.text().replace('✕', '').trim())).toEqual(['#7', 'gone@example.com'])
    expect(wrapper.get('[data-testid="rawdata-users-summary"]').text()).toBe('All users (12 total) · 2 excluded')

    await chips[1].get('button').trigger('click')
    expect(wrapper.get('[data-testid="rawdata-users-summary"]').text()).toBe('All users (12 total) · 1 excluded')
    await wrapper.get('[data-testid="rawdata-save"]').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0].excluded_user_ids).toEqual([7])
  })

  it('shows a non-alarming resuming hint while uploading after a previous HTTP 503 failure, and renders explicit HTTP status when waiting', async () => {
    const resumingFile = localFile({
      id: 'p1',
      filename: 'gpt-6-astra/2026-12-14/part-resume.jsonl',
      bytes: 10e9,
      state: 'uploading',
      error: 's3_upload_http_503',
    })
    const retryWaitFile = localFile({
      id: 'p2',
      filename: 'gpt-6-astra/2026-12-14/part-wait.jsonl',
      bytes: 10e9,
      state: 'retry_wait',
      error: 's3_upload_http_503',
      next_retry_at: '2026-12-14T12:00:00Z',
    })
    mocks.getOverview.mockResolvedValue(
      makeOverview({
        upload: progress,
        last_upload_error: 's3_upload_http_503',
        models: [{ model: 'gpt-6-astra', writing: writingFile, pending: [resumingFile, retryWaitFile] }],
      }),
    )

    const wrapper = mountSettings('data')
    await flushPromises()

    const pendingRows = wrapper.findAll('[data-testid="rawdata-pending"]')
    expect(pendingRows).toHaveLength(2)
    expect(pendingRows[0].text()).toContain('Previous attempt failed (Bucket returned HTTP 503), resuming')
    expect(pendingRows[1].text()).toContain('Bucket returned HTTP 503')
  })

  it('allows tuning upload concurrency within 1-8 without re-testing S3 and validates bounds', async () => {
    mocks.getConfig.mockResolvedValue(makeConfig({ enabled: true, upload_concurrency: 2 }))
    mocks.updateConfig.mockResolvedValue(makeConfig({ version: 4, enabled: true, upload_concurrency: 4 }))
    const wrapper = mountSettings('config')
    await flushPromises()

    await wrapper.get('[data-testid="rawdata-limits-toggle"]').trigger('click')
    const concurrencyInput = wrapper.get('#rawdata-upload-concurrency')

    // 超出范围 1-8 应阻止保存并提示范围校验错误
    await concurrencyInput.setValue(9)
    expect(wrapper.get('[data-testid="rawdata-validation"]').text()).toContain('1 to 8')
    expect(wrapper.get('[data-testid="rawdata-save"]').attributes('disabled')).toBeDefined()

    // 调整为合法值 4 时无需重测 S3 即可直接保存
    await concurrencyInput.setValue(4)
    expect(wrapper.find('[data-testid="rawdata-validation"]').exists()).toBe(false)
    await wrapper.get('[data-testid="rawdata-save"]').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledTimes(1)
    expect(mocks.updateConfig.mock.calls[0][0].upload_concurrency).toBe(4)
  })
})

describe('RawdataSettings bucket listing recovery', () => {
  const denied = { objects: [], truncated: false, s3_capabilities: { ...caps, can_list: false, can_delete: false } }
  const listed = { objects: [s3Object('visible.jsonl')], truncated: false, s3_capabilities: { ...caps, can_delete: false } }

  it('refreshes the selected prefix after testing the saved bucket without saving or reopening the page', async () => {
    mocks.getOverview.mockResolvedValue(makeOverview({ s3_capabilities: denied.s3_capabilities }))
    mocks.listS3Objects.mockResolvedValueOnce(denied).mockResolvedValue(listed)
    mocks.testStorage.mockResolvedValue({ ok: true, s3_capabilities: listed.s3_capabilities })
    const wrapper = mountSettings()
    await flushPromises()
    expect(wrapper.get('[data-testid="rawdata-bucket-empty-state"]').text()).toContain('denied')
    expect(wrapper.get('[data-testid="rawdata-bucket-refresh"]').attributes('disabled')).toBeUndefined()
    await wrapper.setProps({ section: 'config' })
    await wrapper.get('[data-testid="rawdata-test-storage"]').trigger('click')
    await flushPromises()
    expect(mocks.testStorage).toHaveBeenCalledTimes(1)
    expect(mocks.updateConfig).not.toHaveBeenCalled()
    await wrapper.setProps({ section: 'data' })
    await flushPromises()
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="rawdata-bucket-row"]').text()).toContain('visible.jsonl')
    expect(wrapper.find('[data-testid="rawdata-bucket-delete"]').exists()).toBe(false)
  })

  it('keeps refresh and filters available on a real denial and accepts a subsequent success', async () => {
    vi.useFakeTimers()
    mocks.listS3Objects.mockResolvedValueOnce(denied).mockResolvedValue(listed)
    const wrapper = mountSettings()
    await flushPromises()
    await advance(30000)
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(1)
    expect(wrapper.find('#rawdata-bucket-date').exists()).toBe(true)
    await wrapper.get('[data-testid="rawdata-bucket-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="rawdata-bucket-row"]')).toHaveLength(1)
    expect(mocks.testStorage).not.toHaveBeenCalled()
    expect(mocks.uploadFile).not.toHaveBeenCalled()
    expect(mocks.deleteS3Objects).not.toHaveBeenCalled()
  })

  it('retries a transient list failure without showing an empty list or permission denial', async () => {
    vi.useFakeTimers()
    mocks.listS3Objects.mockRejectedValueOnce({ status: 503, reason: 'RAWDATA_S3_LIST_UNAVAILABLE' }).mockResolvedValue(listed)
    const wrapper = mountSettings()
    await flushPromises()
    expect(wrapper.text()).toContain('Retrying shortly')
    expect(wrapper.find('[data-testid="rawdata-bucket-empty-state"]').exists()).toBe(false)
    await advance(3000)
    expect(wrapper.findAll('[data-testid="rawdata-bucket-row"]')).toHaveLength(1)
    await advance(12000)
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(2)
  })

  it('refreshes both panels on a manual overview refresh without listing on each poll', async () => {
    vi.useFakeTimers()
    mocks.listS3Objects.mockResolvedValueOnce(denied).mockResolvedValue(listed)
    const wrapper = mountSettings()
    await flushPromises()
    await advance(20000)
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(1)
    await wrapper.get('[aria-labelledby="rawdata-state"] button.btn-secondary').trigger('click')
    await flushPromises()
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="rawdata-bucket-row"]').text()).toContain('visible.jsonl')
  })

  it('bounds automatic retries and stops them while away from the tab', async () => {
    vi.useFakeTimers()
    mocks.listS3Objects.mockRejectedValue({ status: 0, code: 'ERR_NETWORK' })
    const wrapper = mountSettings()
    await flushPromises()
    await advance(40000)
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(3)
    expect(wrapper.text()).toContain('Please refresh to try again')
    await wrapper.get('[data-testid="rawdata-bucket-refresh"]').trigger('click')
    await flushPromises()
    await wrapper.setProps({ section: 'config' })
    await advance(30000)
    expect(mocks.listS3Objects).toHaveBeenCalledTimes(4)
    expect(mocks.testStorage).not.toHaveBeenCalled()
  })

  it('ignores a late denial from a previous date after a successful filtered list', async () => {
    let resolvePreviousDate!: () => void
    mocks.listS3Objects
      .mockReturnValueOnce(new Promise(resolve => { resolvePreviousDate = () => resolve(denied) }))
      .mockResolvedValue(listed)
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get('#rawdata-bucket-date').setValue('2026-12-10')
    await flushPromises()
    resolvePreviousDate()
    await flushPromises()
    expect(wrapper.get('[data-testid="rawdata-bucket-row"]').text()).toContain('visible.jsonl')
    expect(wrapper.find('[data-testid="rawdata-bucket-empty-state"]').exists()).toBe(false)
  })

  it('marks an inconclusive permission check separately from write success', async () => {
    mocks.testStorage.mockResolvedValue({ ok: true, s3_capabilities: { ...caps, checked: false, can_list: false, can_delete: false } })
    const wrapper = mountSettings('config')
    await flushPromises()
    await wrapper.get('[data-testid="rawdata-test-storage"]').trigger('click')
    await flushPromises()
    const badges = wrapper.findAll('[data-testid="rawdata-capability"]')
    expect(badges[0].attributes('data-ok')).toBe('true')
    expect(badges[1].text()).toBe('List unconfirmed')
    expect(badges[1].classes()).not.toContain('line-through')
  })
})
