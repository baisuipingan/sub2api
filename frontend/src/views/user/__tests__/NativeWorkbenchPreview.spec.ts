import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick, reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { NativeCheckPoint, NativeRunPhase } from '@/workbench-native/protocol'
import type { NativeFileVersion } from '@/workbench-native/workspace'
import type { NativeConversationFile } from '@/workbench-native/workspace/conversationSync'
import NativeWorkbenchChatView from '../NativeWorkbenchChatView.vue'

const mocks = vi.hoisted(() => ({
  openWorkspace: vi.fn(),
  files: vi.fn(),
  manifest: vi.fn(),
  version: vi.fn(),
  checkpoint: vi.fn(),
  earlier: vi.fn(),
  conversationState: vi.fn(),
  read: vi.fn(),
  observe: vi.fn(),
  hydrate: vi.fn(),
  renderDocument: vi.fn(),
  media: vi.fn(),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { conversationId: 'thread-1' } }),
  useRouter: () => ({}),
}))
vi.mock('@vueuse/core', async importOriginal => ({
  ...await importOriginal<typeof import('@vueuse/core')>(),
  useMediaQuery: mocks.media,
}))
vi.mock('@/stores', () => ({
  useAppStore: () => ({}),
  useAuthStore: () => ({ user: { id: 42 } }),
}))
vi.mock('@/stores/nativeWorkbench', () => ({
  useNativeWorkbenchStore: () => runtime,
}))
vi.mock('@/api/workbenchChat', () => ({
  workbenchChatApi: {
    status: async () => ({ browser_native_enabled: true, agent_group_id: 1, files_enabled: true, uploads_enabled: true }),
    models: async () => ({ models: [{ id: 'gpt', name: 'GPT', protocol: 'responses' }] }),
  },
}))
vi.mock('@/workbench-native/workspace', () => ({ openNativeWorkspace: mocks.openWorkspace }))
vi.mock('@/workbench-native/workspace/cloud', async importOriginal => ({
  ...await importOriginal<typeof import('@/workbench-native/workspace/cloud')>(),
  assertWorkbenchAccountToken: () => 'fixture-session',
}))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({
    open: async () => 'synced',
    list: async () => ({ more: false }),
    loadEarlier: mocks.earlier,
    flush: async () => {},
    close: () => {},
  }),
  selectedConversationTurns: () => [],
  syncTurnPresentation: (turns: unknown[]) => turns,
}))
vi.mock('@/workbench-native/workspace/deliveries', () => ({
  createNativeDeliveries: () => ({ hydrate: mocks.hydrate, flush: async () => {} }),
}))
vi.mock('@/components/workbench/chat/docxPreview', () => ({ renderDOCXPreview: mocks.renderDocument }))

const createdAt = '2026-11-28T10:00:00Z'
const local: NativeFileVersion = {
  id: 'local-version', resourceId: 'local-resource', name: '草稿.docx', mime: 'application/octet-stream',
  bytes: 12, sha256: 'a'.repeat(64), source: 'generated', createdAt, inLibrary: false,
}
const remote: NativeConversationFile = {
  version_id: 'remote-version', resource_id: 'remote-resource', cloud_version_id: 'cloud-version',
  name: '报告.docx', mime: 'application/octet-stream', bytes: 12, sha256: 'b'.repeat(64), source: 'generated', state: 'synced',
}

let wrapper: VueWrapper | undefined
const compact = ref(false)
const runtime = reactive({
  busy: false, accountId: 42, sessionId: 'thread-1', phase: undefined as NativeRunPhase | undefined,
  commentary: '', output: '', recoverableSteering: new Map(), start: vi.fn(),
})

async function setup() {
  const view = mount(NativeWorkbenchChatView, {
    attachTo: document.body,
    global: {
      stubs: {
        WorkbenchChatLayout: { template: '<div><slot /></div>' },
        BaseDialog: true, ConfirmDialog: true, ChatComposer: true, Icon: true, RouterLink: true,
      },
    },
  })
  wrapper = view
  await flushPromises()
  return view
}

async function activate(view: VueWrapper, selector: string) {
  const button = view.get<HTMLButtonElement>(selector)
  button.element.focus()
  await button.trigger('click')
  return button.element
}

beforeEach(() => {
  vi.clearAllMocks()
  compact.value = false
  Object.assign(runtime, { busy: false, phase: undefined, commentary: '', output: '' })
  mocks.media.mockReturnValue(compact)
  mocks.files.mockResolvedValue([local])
  mocks.checkpoint.mockResolvedValue(undefined)
  mocks.conversationState.mockResolvedValue({})
  mocks.manifest.mockResolvedValue([remote])
  mocks.version.mockImplementation(async id => id === local.id ? local : undefined)
  mocks.read.mockResolvedValue({ name: local.name, arrayBuffer: async () => new ArrayBuffer(12) })
  mocks.renderDocument.mockResolvedValue('<p>Preview</p>')
  mocks.observe.mockReturnValue(() => {})
  mocks.openWorkspace.mockResolvedValue({
    listSessions: async () => [{ id: 'thread-1', title: '测试对话', createdAt, updatedAt: createdAt }],
    listFiles: mocks.files,
    loadCheckpoint: mocks.checkpoint,
    conversationState: mocks.conversationState,
    listConversationChanges: async () => [],
    listConversationFiles: mocks.manifest,
    listConversationOutbox: async () => [],
    listConversationDeliveryFailures: async () => ({}),
    getFileVersion: mocks.version,
    readFile: mocks.read,
    observe: mocks.observe,
    close: () => {},
  })
})

afterEach(() => {
  wrapper?.unmount()
  document.body.replaceChildren()
})

it('distinguishes the first wait, model reasoning, streamed text and file preparation', async () => {
  runtime.busy = true
  runtime.phase = { kind: 'waiting-for-model' }
  const view = await setup()
  const progress = () => view.find('.bso-breathing')
  expect(progress().text()).toBe('正在等待模型响应…')

  runtime.phase = { kind: 'reasoning' }
  await nextTick()
  expect(progress().text()).toBe('模型正在推理…')

  runtime.phase = { kind: 'streaming-answer' }
  await nextTick()
  expect(progress().text()).toBe('正在接收回答…')

  runtime.output = '准备写文件'
  await nextTick()
  expect(progress().exists()).toBe(false)

  runtime.phase = { kind: 'preparing-file' }
  await nextTick()
  expect(progress().text()).toBe('模型正在编写文件内容…')

  runtime.phase = { kind: 'reconnecting', attempt: 2, limit: 8 }
  await nextTick()
  expect(progress().text()).toBe('正在接回模型响应… 2/8')
})

it('offers only stop reconciliation for an interrupted turn with a saved stop intent', async () => {
  const policy = { model: { id: 'fixture' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 }
  mocks.checkpoint.mockResolvedValue({ version: 1, status: 'interrupted', stopRequested: true, runId: 'original-turn',
    modelCalls: 1, toolCalls: 0, policy, messages: [{ role: 'user', content: '保存结果', timestamp: 1 }] })
  const view = await setup()
  const controls = view.get('.native-resume')
  expect(controls.text()).toContain('远端停止状态待确认')
  expect(controls.findAll('button').map(button => button.text())).toEqual(['确认停止状态'])
  await controls.get('button').trigger('click')
  expect(runtime.start).toHaveBeenCalledWith({ userId: 42, sessionId: 'thread-1', sessionToken: 'fixture-session', policy,
    stopTurnId: 'original-turn' })
})

it('keeps loaded history available and anchors the same turn when older messages are inserted', async () => {
  const policy = { model: { id: 'gpt' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 }
  const history = Array.from({ length: 28 }, (_, index) => ({ role: 'user' as const, content: `消息 ${index}`, timestamp: index + 2 }))
  const earlier = { role: 'user' as const, content: '更早的消息', timestamp: 1 }
  const checkpoint = (messages: NativeCheckPoint['messages']): NativeCheckPoint => ({
    version: 1, status: 'completed', runId: 'last-turn', modelCalls: 1, toolCalls: 0, policy, messages,
    turnsByMessage: Object.fromEntries(messages.map((message, index) => [index, { runId: `turn-${message.timestamp}` }])),
  })
  mocks.checkpoint.mockResolvedValue(checkpoint(history))
  mocks.conversationState.mockResolvedValue({ oldestBefore: 1 })
  let prepended = false
  mocks.earlier.mockImplementation(async () => {
    prepended = true
    mocks.checkpoint.mockResolvedValue(checkpoint([earlier, ...history]))
  })

  const view = await setup()
  const turns = view.findAll<HTMLElement>('.native-turn')
  expect(turns).toHaveLength(28)
  expect(view.findAll('.native-turn-deferred')).toHaveLength(24)
  expect(turns[0]?.text()).toBe('消息 0')
  expect(turns.at(-1)?.classes()).not.toContain('native-turn-deferred')
  const scroll = view.get<HTMLElement>('.bs-chat-message-scroll').element
  vi.spyOn(scroll, 'getBoundingClientRect').mockReturnValue({ top: 0 } as DOMRect)
  scroll.scrollTop = 80
  turns.forEach((turn, index) => {
    vi.spyOn(turn.element, 'getBoundingClientRect').mockImplementation(() => {
      const top = index * 40 - scroll.scrollTop + (prepended && view.findAll('.native-turn').length > 28 ? 60 : 0)
      return { top, bottom: top + 40 } as DOMRect
    })
  })
  const anchor = turns[2]?.element
  await view.get('.bs-chat-message-scroll > .bs-chat-content > button').trigger('click')
  await flushPromises()
  expect(view.findAll('.native-turn')).toHaveLength(29)
  expect(view.findAll('.native-turn')[3]?.element).toBe(anchor)
  expect(scroll.scrollTop).toBe(140)
})

describe('native workbench document preview', () => {
  it('shows the diff against the exact cloud parent and returns to the current file preview', async () => {
    const parent = { ...remote, version_id: 'parent', name: '结果.txt' }
    const parentVersion = { ...local, id: parent.version_id, name: parent.name }
    const result = { ...local, id: 'updated', parentVersionId: parent.version_id, name: parent.name }
    const bytes = new TextEncoder()
    mocks.files.mockResolvedValue([result])
    mocks.manifest.mockResolvedValue([parent])
    mocks.version.mockImplementation(async id => id === result.id ? result : undefined)
    mocks.hydrate.mockResolvedValue(parentVersion)
    mocks.read.mockImplementation(async id => {
      const text = id === result.id ? '保留\n<script>source</script>\n' : '保留\n旧版本\n'
      return { name: result.name, size: bytes.encode(text).length, slice: () => ({ text: async () => text }),
        arrayBuffer: async () => bytes.encode(text).buffer }
    })
    const view = await setup()
    await activate(view, '[aria-label="对话文件"]')
    await activate(view, '.native-local-drafts [title="结果.txt"]')
    await flushPromises()
    const toggle = view.get('button[aria-pressed="false"]')
    expect(toggle.text()).toBe('查看差异')
    await toggle.trigger('click')
    await flushPromises()
    expect(mocks.hydrate).toHaveBeenCalledWith('thread-1', parent, expect.any(AbortSignal))
    expect(mocks.read).toHaveBeenCalledWith(parentVersion.id, expect.any(AbortSignal))
    expect(view.get('.native-diff-removed code').text()).toBe('旧版本')
    expect(view.get('.native-diff-added code').text()).toBe('<script>source</script>')
    expect(view.find('.native-diff script').exists()).toBe(false)
    await toggle.trigger('click')
    expect(view.get('.native-preview-text').text()).toContain('<script>source</script>')
  })

  it('opens a local Word file in the desktop reader, enlarges without rereading, and returns focus', async () => {
    const view = await setup()
    const panelToggle = await activate(view, '[aria-label="对话文件"]')
    const fileButton = await activate(view, '[title="草稿.docx"]')
    await flushPromises()
    const pane = view.get('aside')
    expect(pane.classes()).toContain('native-files-previewing')
    expect(pane.get('iframe').attributes('srcdoc')).toBe('<p>Preview</p>')
    expect(document.activeElement).toBe(pane.get('[aria-label="返回文件列表"]').element)
    expect(pane.text()).toContain('保存到我的文件')

    await pane.get('.native-preview-resize').trigger('click')
    expect(pane.classes()).toContain('native-files-expanded')
    expect(pane.get('.native-preview-resize').text()).toContain('恢复分栏')
    expect(mocks.read).toHaveBeenCalledTimes(1)
    await pane.get('.native-preview-resize').trigger('keydown', { key: 'Escape' })
    expect(pane.classes()).not.toContain('native-files-expanded')
    expect(document.activeElement).toBe(pane.get('.native-preview-resize').element)

    await pane.get('[aria-label="返回文件列表"]').trigger('click')
    expect(pane.classes()).not.toContain('native-files-previewing')
    expect(document.activeElement).toBe(fileButton)
    await pane.get('[aria-label="关闭文件面板"]').trigger('click')
    expect(view.find('aside').exists()).toBe(false)
    expect(document.activeElement).toBe(panelToggle)
  })

  it('keeps the compact overlay and aborts cloud hydration when it closes', async () => {
    compact.value = true
    mocks.hydrate.mockImplementationOnce(async (_session, _file, signal: AbortSignal) =>
      new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason), { once: true })),
    )
    const view = await setup()
    const panelToggle = await activate(view, '[aria-label="对话文件"]')
    const pane = view.get('aside')
    await nextTick()
    expect(document.activeElement).toBe(pane.get('[aria-label="关闭文件面板"]').element)
    await activate(view, '[title="报告.docx"]')
    await flushPromises()
    expect(pane.find('.native-preview-resize').exists()).toBe(false)
    expect(pane.text()).toContain('正在读取文件')
    expect(mocks.hydrate).toHaveBeenCalledWith('thread-1', remote, expect.any(AbortSignal))
    const signal = mocks.hydrate.mock.calls[0][2] as AbortSignal
    await pane.get('[aria-label="关闭文件面板"]').trigger('click')
    expect(signal.aborted).toBe(true)
    expect(view.find('aside').exists()).toBe(false)
    expect(document.activeElement).toBe(panelToggle)
  })
})
