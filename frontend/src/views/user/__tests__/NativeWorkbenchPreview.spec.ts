import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { nextTick, reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import zhWorkbench from '@/i18n/locales/zh/workbench'
import ChatComposer from '@/components/workbench/chat/ChatComposer.vue'
import { workbenchChatApi } from '@/api/workbenchChat'
import { writeUserImageGenSettings } from '@/workbench-native/imageGenConfig'
import type { NativeCheckPoint, NativeRunPhase } from '@/workbench-native/protocol'
import type { NativeFileVersion } from '@/workbench-native/workspace'
import { resetSharedNativeWorkspacesForTesting } from '@/workbench-native/workspace/shared'
import type { NativeConversationFile } from '@/workbench-native/workspace/conversationSync'
import { useWorkbenchStore } from '@/stores/workbench'
import NativeWorkbenchChatView from '../NativeWorkbenchChatView.vue'

const mocks = vi.hoisted(() => ({
  openWorkspace: vi.fn(),
  files: vi.fn(),
  manifest: vi.fn(),
  version: vi.fn(),
  checkpoint: vi.fn(),
  earlier: vi.fn(),
  conversationState: vi.fn(),
  listSessions: vi.fn(),
  getSession: vi.fn(),
  getProject: vi.fn(),
  prepareProjectRun: vi.fn(),
  changeGoal: vi.fn(),
  conversationChanges: vi.fn(),
  copyToClipboard: vi.fn(),
  read: vi.fn(),
  readConversationFile: vi.fn(),
  observe: vi.fn(),
  hydrate: vi.fn(),
  renderDocument: vi.fn(),
  media: vi.fn(),
  syncOpen: vi.fn(),
  createSession: vi.fn(),
  routerPush: vi.fn(),
}))

vi.mock('vue-router', () => ({
  onBeforeRouteLeave: vi.fn(),
  useRoute: () => route,
  useRouter: () => ({ push: mocks.routerPush, replace: mocks.routerPush }),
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
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: ref(false), copyToClipboard: mocks.copyToClipboard }) }))
vi.mock('@/api/workbenchChat', () => ({
  workbenchChatApi: {
    status: async () => ({ browser_native_enabled: true, agent_group_id: 1, files_enabled: true, uploads_enabled: true }),
    models: async () => ({
      default_model: 'gpt',
      models: [
        { id: 'gpt', name: 'GPT', protocol: 'responses', default_reasoning_effort: 'high', reasoning_efforts: ['low', 'high'] },
        { id: 'deepseek', name: 'DeepSeek', protocol: 'responses', default_reasoning_effort: 'medium', reasoning_efforts: ['low', 'medium'] },
      ],
    }),
  },
}))
vi.mock('@/workbench-native/workspace', () => ({ openNativeWorkspace: mocks.openWorkspace }))
vi.mock('@/workbench-native/workspace/projectCloudSync', () => ({
  createNativeProjectCloudSync: () => ({ refresh: async () => [], prepareRun: mocks.prepareProjectRun, close: () => {} }),
}))
vi.mock('@/workbench-native/extensions/policy', async importOriginal => ({
  ...await importOriginal<typeof import('@/workbench-native/extensions/policy')>(),
  getNativeExtensionPolicy: async () => ({ allow_imports: true, allow_direct_mcp: true, disabled_builtins: [] }),
}))
vi.mock('@/workbench-native/workspace/cloud', async importOriginal => ({
  ...await importOriginal<typeof import('@/workbench-native/workspace/cloud')>(),
  assertWorkbenchAccountToken: () => 'fixture-session',
}))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({
    open: (...args: unknown[]) => mocks.syncOpen(...args),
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
const session = { id: 'thread-1', title: '测试对话', createdAt, updatedAt: createdAt }
const route = reactive({ params: { conversationId: session.id }, query: {} as Record<string, string>, hash: '' })
const local: NativeFileVersion = {
  id: 'local-version', resourceId: 'local-resource', name: '草稿.docx', mime: 'application/octet-stream',
  bytes: 12, sha256: 'a'.repeat(64), source: 'generated', createdAt, inLibrary: false,
}
const remote: NativeConversationFile = {
  version_id: 'remote-version', resource_id: 'remote-resource', cloud_version_id: 'cloud-version',
  name: '报告.docx', mime: 'application/octet-stream', bytes: 12, sha256: 'b'.repeat(64), source: 'generated', state: 'synced',
}

let wrapper: VueWrapper | undefined
let pinia = createPinia()
const compact = ref(false)
const runtime = reactive({
  approvals: [] as unknown[],
  busy: false,
  accountId: 42,
  sessionId: 'thread-1',
  phase: undefined as NativeRunPhase | undefined,
  commentary: '',
  output: '',
  startedAt: undefined as number | undefined,
  steeringPending: false,
  checkpoint: undefined as unknown,
  turns: [] as unknown[],
  error: '',
  recoverableSteering: new Map<string, string>(),
  runningSessionIds: [] as string[],
  waitingApprovalSessionIds: [] as string[],
  unreadCompletedSessionIds: new Set<string>(),
  activeRunCount: 0,
  atCapacity: false,
  completedRunCounter: 0,
  maxConcurrentRuns: 3,
  viewedSessionId: '',
  setViewedSession: vi.fn((id: string) => { runtime.viewedSessionId = id }),
  getSessionRun: vi.fn((_id: string): unknown => undefined),
  isSessionBusy: vi.fn((id: string) => runtime.runningSessionIds.includes(id)),
  runningProjectSessionId: vi.fn((_projectId: string): string | undefined => undefined),
  start: vi.fn(),
  stop: vi.fn(),
  stopChild: vi.fn(),
  stopAndWait: vi.fn(async () => {}),
  stopAllAndWait: vi.fn(async () => {}),
  stopForeignAccountRuns: vi.fn(async () => {}),
})

async function setup({ realComposer = false } = {}) {
  pinia = createPinia()
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: zhWorkbench } })
  const view = mount(NativeWorkbenchChatView, {
    attachTo: document.body,
    global: {
      plugins: [pinia, i18n],
      stubs: {
        BaseDialog: true, ChatComposer: !realComposer, ChatExportDialog: true, Icon: true,
        RouterLink: { name: 'RouterLink', props: ['to'], template: '<a><slot /></a>' },
        WorkbenchSessionMenu: true,
        ProjectFilesDrawer: true,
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
  localStorage.clear()
  route.params.conversationId = session.id
  route.query = {}
  compact.value = false
  Object.assign(runtime, {
    busy: false,
    sessionId: 'thread-1',
    phase: undefined,
    commentary: '',
    output: '',
    startedAt: undefined,
    steeringPending: false,
    checkpoint: undefined,
    turns: [],
    error: '',
    runningSessionIds: [],
    waitingApprovalSessionIds: [],
    unreadCompletedSessionIds: new Set(),
    activeRunCount: 0,
    atCapacity: false,
    completedRunCounter: 0,
    viewedSessionId: '',
  })
  runtime.getSessionRun.mockImplementation((id: string) => {
    if (!id || (!runtime.busy && runtime.sessionId !== id)) return undefined
    return runtime.sessionId === id ? runtime : undefined
  })
  runtime.isSessionBusy.mockImplementation((id: string) => (
    runtime.runningSessionIds.includes(id) || (runtime.busy && runtime.sessionId === id)
  ))
  runtime.runningProjectSessionId.mockReturnValue(undefined)
  mocks.media.mockReturnValue(compact)
  mocks.files.mockResolvedValue([local])
  mocks.checkpoint.mockResolvedValue(undefined)
  mocks.conversationState.mockResolvedValue({})
  mocks.listSessions.mockResolvedValue([session])
  mocks.getSession.mockResolvedValue(session)
  mocks.getProject.mockResolvedValue(undefined)
  mocks.conversationChanges.mockResolvedValue([])
  mocks.manifest.mockResolvedValue([remote])
  mocks.version.mockImplementation(async id => id === local.id ? local : undefined)
  mocks.read.mockResolvedValue({ name: local.name, arrayBuffer: async () => new ArrayBuffer(12) })
  mocks.renderDocument.mockResolvedValue('<p>Preview</p>')
  mocks.media.mockReturnValue(compact)
  mocks.syncOpen.mockResolvedValue('synced')
  mocks.createSession.mockImplementation(async (title: string) => ({
    id: 'created-session', title, createdAt, updatedAt: createdAt,
  }))
  mocks.routerPush.mockImplementation(async (to: string | { path?: string; params?: { conversationId?: string } }) => {
    if (typeof to === 'string') {
      const match = to.match(/\/workbench\/native\/([^/?#]+)/)
      route.params.conversationId = match ? decodeURIComponent(match[1]!) : ''
    } else if (to?.params?.conversationId !== undefined) {
      route.params.conversationId = to.params.conversationId
    }
  })
  mocks.observe.mockReturnValue(() => {})
  mocks.openWorkspace.mockResolvedValue({
    listSessions: mocks.listSessions,
    getSession: mocks.getSession,
    getProject: mocks.getProject,
    createSession: mocks.createSession,
    listFiles: mocks.files,
    loadCheckpoint: mocks.checkpoint,
    conversationState: mocks.conversationState,
    changeGoal: mocks.changeGoal,
    withSession: async (_id: string, use: (lease: unknown) => Promise<unknown>) => use({}),
    listConversationChanges: mocks.conversationChanges,
    listConversationFiles: mocks.manifest,
    listConversationOutbox: async () => [],
    listConversationDeliveryFailures: async () => ({}),
    getFileVersion: mocks.version,
    readFile: mocks.read,
    readConversationFile: mocks.readConversationFile,
    observe: mocks.observe,
    close: () => {},
  })
})

afterEach(() => {
  wrapper?.unmount()
  resetSharedNativeWorkspacesForTesting()
  document.body.replaceChildren()
})

it('opens a browser project in hosted chat and supplies the project to the account runtime', async () => {
  const project = { id: 'local-project', name: '资料项目', createdAt, updatedAt: createdAt }
  const inProject = { ...session, projectId: project.id }
  mocks.listSessions.mockResolvedValue([inProject])
  mocks.getSession.mockResolvedValue(inProject)
  mocks.getProject.mockResolvedValue(project)
  mocks.conversationState.mockResolvedValue({ revision: 1, remote: { revision: 1 } })
  const view = await setup()

  expect(view.text()).toContain('已同步到账号')
  await view.get('button[aria-label="项目文件"]').trigger('click')
  expect(view.getComponent({ name: 'ProjectFilesDrawer' }).props('project')).toEqual(project)

  const composer = view.getComponent(ChatComposer)
  composer.vm.$emit('update:modelValue', '读取项目文件')
  await nextTick()
  composer.vm.$emit('send')
  await flushPromises()

  expect(mocks.prepareProjectRun).toHaveBeenCalledWith(project.id, session.id)
  expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({
    userId: 42, sessionId: session.id, sessionToken: 'fixture-session', prompt: '读取项目文件',
  }), { id: project.id })
})

it('explains a project bookmark opened in a browser without the project', async () => {
  route.params.conversationId = ''
  route.query = { project: 'other-browser-project', panel: 'project-files' }
  const view = await setup()

  expect(mocks.getProject).toHaveBeenCalledWith('other-browser-project')
  expect(view.text()).toContain('此项目在当前浏览器不可用')
  expect(view.find('button[aria-label="项目文件"]').exists()).toBe(false)
  expect(view.getComponent(ChatComposer).props('disabled')).toBe(true)
})

it('saves the composer goal and starts its persisted revision', async () => {
  const goal = { id: 'saved-goal', revision: 1, objective: '检查文档', acceptance: '列出所有遗漏', status: 'active', updatedAt: createdAt }
  mocks.changeGoal.mockResolvedValue(goal)
  const view = await setup()
  const composer = view.getComponent(ChatComposer)
  composer.vm.$emit('command', 'goal')
  await nextTick()
  expect(composer.props('placeholderOverride')).toContain('验收条件')
  composer.vm.$emit('update:modelValue', '检查文档\n验收条件：列出所有遗漏')
  composer.vm.$emit('send')
  await flushPromises()

  expect(mocks.changeGoal).toHaveBeenCalledWith('thread-1', { kind: 'set', objective: goal.objective, acceptance: goal.acceptance, autoContinue: true })
  expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({ goal: { id: goal.id, revision: goal.revision }, files: [] }))
  expect(runtime.start.mock.calls[0]?.[0]).not.toHaveProperty('prompt')
  expect(composer.props('placeholderOverride')).toBeUndefined()
})

describe('composer image command', () => {
  function configureImageGeneration(imageEnabled = true, supportsTools = true) {
    vi.spyOn(workbenchChatApi, 'status').mockResolvedValueOnce({
      browser_native_enabled: true, agent_group_id: 1, image_enabled: imageEnabled,
      image_models: [{
        id: 'test-image', display_name: 'Test image', protocol: 'openai_images',
        supports_edit: false, supports_transparent: false, supports_streaming_partial: false,
        supports_input_fidelity: false, supports_complexity: false, supports_gif: false,
        max_reference_images: 0, max_partial_images: 0,
        sizes: ['auto'], qualities: ['medium'], output_formats: ['png'],
        default_size: 'auto', default_quality: 'medium', default_output_format: 'png',
      }],
    })
    vi.spyOn(workbenchChatApi, 'models').mockResolvedValueOnce({
      default_model: 'gpt', models: [{ id: 'gpt', protocol: 'responses', supports_tools: supportsTools }],
    })
  }

  afterEach(() => vi.restoreAllMocks())

  it('opens image mode from the landing suggestions and focuses the unsent draft', async () => {
    route.params.conversationId = ''
    configureImageGeneration()
    const view = await setup({ realComposer: true })
    const suggestions = view.findAll<HTMLButtonElement>('button.wb-suggestion-row')
    expect(suggestions.map(button => button.get('.wb-suggestion-label').text())).toEqual([
      '模型智商测试', '生图', '联网深度调研', '开启目标模式',
    ])
    const image = suggestions[1]!
    image.element.focus()
    await image.trigger('click')
    await flushPromises()

    const composer = view.getComponent(ChatComposer)
    expect(composer.get('button[aria-label="退出生图模式"]').exists()).toBe(true)
    expect(document.activeElement).toBe(composer.get('[contenteditable]').element)
    expect(runtime.start).not.toHaveBeenCalled()
  })

  it('selects image mode from the command menu and applies it only to the next send', async () => {
    configureImageGeneration()
    const view = await setup({ realComposer: true })
    const composer = view.getComponent(ChatComposer)
    await composer.get('button[aria-label="快捷指令与技能"]').trigger('click')
    await flushPromises()
    const options = [...document.querySelectorAll<HTMLButtonElement>('[role="listbox"][aria-label="输入命令"] [role="option"]')]
    const imageOption = options.find(option => option.querySelector('.bs-composer-command-name')?.textContent === '/image')
    expect(imageOption?.querySelector('.bs-composer-command-description')?.textContent).toMatch(/图/)
    imageOption!.click()
    await flushPromises()
    expect(composer.props('placeholderOverride')).toMatch(/图/)
    expect(composer.text()).toContain('生图')
    expect(runtime.start).not.toHaveBeenCalled()

    const editor = composer.get<HTMLElement>('[contenteditable]')
    editor.element.textContent = '海上的帆船'
    await editor.trigger('input')
    await composer.get('button[aria-label="发送消息"]').trigger('click')
    await flushPromises()
    expect(runtime.start).toHaveBeenCalledTimes(1)
    expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({ prompt: '/image 海上的帆船' }))
    expect(composer.props('placeholderOverride')).toBeUndefined()
  })

  it('normalizes a directly entered Chinese image command when sending', async () => {
    configureImageGeneration()
    const composer = (await setup()).getComponent(ChatComposer)
    composer.vm.$emit('update:modelValue', '/生图 海上的帆船')
    composer.vm.$emit('send')
    await flushPromises()
    expect(runtime.start).toHaveBeenCalledTimes(1)
    expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({ prompt: '/image 海上的帆船' }))
  })

  it.each([
    ['admin setting', false, true, true],
    ['model capabilities', true, false, true],
    ['user preference', true, true, false],
  ] as const)('blocks a directly entered image command when unavailable due to %s', async (_, imageEnabled, supportsTools, userEnabled) => {
    configureImageGeneration(imageEnabled, supportsTools)
    writeUserImageGenSettings(42, { enabled: userEnabled })
    const composer = (await setup()).getComponent(ChatComposer)
    composer.vm.$emit('update:modelValue', '/image 海上的帆船')
    composer.vm.$emit('send')
    await flushPromises()
    expect(runtime.start).not.toHaveBeenCalled()
    expect(composer.props('error')).toBeTruthy()
  })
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
  await flushPromises()
  expect(runtime.start).toHaveBeenCalledWith({ userId: 42, sessionId: 'thread-1', sessionToken: 'fixture-session', policy,
    stopTurnId: 'original-turn' })
})

it('shows the partial reason and offers a one-click continue button without touching the composer draft', async () => {
  const policy = { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 }
  mocks.checkpoint.mockResolvedValue({
    version: 1, status: 'partial', runId: 'partial-turn', modelCalls: 2, toolCalls: 4, policy,
    error: '连续多批工具调用均未成功，已自动暂停以避免空转。你可以调整指令后继续。',
    messages: [{ role: 'user', content: '调研多个助手', timestamp: 1 }],
  })
  const view = await setup()
  const strip = view.get('.native-partial')
  expect(strip.text()).toContain('连续多批工具调用均未成功')
  const button = strip.get('button')
  expect(button.text()).toBe('继续执行')
  await button.trigger('click')
  await flushPromises()
  expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({
    userId: 42,
    sessionId: 'thread-1',
    prompt: '继续',
  }))
})

it.each(['delivery', 'error'] as const)('keeps the branch menu available when a committed turn has only a %s', async outcome => {
  const policy = { model: { id: 'fixture' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 }
  const status = outcome === 'error' ? 'failed' : 'completed'
  const timestamp = Date.parse(createdAt)
  const turnId = 'branch-point'
  const run: NativeCheckPoint = { version: 1, status, runId: turnId, modelCalls: 1, toolCalls: 0, policy,
    messages: [{ role: 'user', content: '保存结果', timestamp }], turnsByMessage: { 0: {
      runId: turnId, ...(outcome === 'delivery' ? { deliveryVersionIds: [local.id] } : {}),
    } } }
  mocks.checkpoint.mockResolvedValue(run)
  mocks.conversationChanges.mockResolvedValue([{ kind: 'turn', turn: { id: turnId, status, messages: [] } }])
  const view = await setup()

  expect(view.get('.bs-chat-user-actions time').attributes('datetime')).toBe(new Date(timestamp).toISOString())
  if (outcome === 'error') {
    expect(view.get('.wb-reply-error').text()).toContain('模型响应失败')
    expect(view.get('.wb-reply-error').text()).toContain('重新发送')
  }
  await view.get('[aria-label="复制问题"]').trigger('click')
  expect(mocks.copyToClipboard).toHaveBeenCalledWith('保存结果')
  const menu = view.get('[aria-label="更多回答操作"]')
  expect(menu.attributes('aria-expanded')).toBe('false')
  expect(view.find('[aria-label="重新生成"]').exists()).toBe(false)
  await menu.trigger('click')
  await flushPromises()
  const branch = [...document.querySelectorAll('[role="menuitem"]')].find(button => button.textContent?.includes('从此轮创建分支'))
  expect(branch).toBeDefined()
  expect(branch?.getAttribute('aria-disabled')).toBeNull()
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
  expect(turns[0]?.get('.bs-chat-user-bubble').text()).toBe('消息 0')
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
  it('lazily shows a patch rename from the exact local versions and clears the diff when a version is removed', async () => {
    const before = { ...local, id: '9ee0832a-26b9-4f9e-8ba7-937f03f9460e', name: '旧稿.html' }
    const after = { ...local, id: '826ad9bc-8e9e-4450-806a-b9594a677b86', name: '新稿.html', parentVersionId: before.id }
    const timestamp = Date.parse(createdAt)
    const tool = { type: 'toolCall' as const, id: 'rename-patch', name: 'apply_patch', arguments: { patch: 'uncommitted patch text' } }
    mocks.files.mockResolvedValue([before, after])
    mocks.checkpoint.mockResolvedValue({
      version: 1, status: 'completed', runId: 'rename-run', modelCalls: 1, toolCalls: 1,
      policy: { model: { id: 'gpt' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 },
      messages: [
        { role: 'user', content: '改名并更新内容', timestamp },
        { role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'gpt', timestamp,
          stopReason: 'toolUse', content: [tool], usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
            cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } } },
        { role: 'toolResult', toolCallId: tool.id, toolName: tool.name, isError: false, timestamp,
          content: [], details: { files: [{ name: after.name, previous_name: before.name, status: 'moved',
            version_id: after.id, parent_version_id: before.id }] } },
      ],
    } satisfies NativeCheckPoint)
    mocks.readConversationFile.mockImplementation(async (_session: string, id: string) => {
      const bytes = new TextEncoder().encode(id === before.id ? '本机旧内容\n' : '<script>本机新内容</script>\n')
      return { size: bytes.length, arrayBuffer: async () => bytes.buffer }
    })

    const view = await setup()
    const disclosure = view.get('.native-activity-disclosure')
    const diffButton = disclosure.get('button[aria-label="查看 旧稿.html → 新稿.html 的差异"]')
    expect(mocks.readConversationFile).not.toHaveBeenCalled()
    await diffButton.trigger('click')
    await flushPromises()
    expect(mocks.readConversationFile.mock.calls).toEqual([
      ['thread-1', before.id, expect.any(AbortSignal)], ['thread-1', after.id, expect.any(AbortSignal)],
    ])
    expect(view.get('.native-diff-removed code').text()).toBe('本机旧内容')
    expect(view.get('.native-diff-added code').text()).toBe('<script>本机新内容</script>')
    expect(view.find('.native-diff script').exists()).toBe(false)
    expect(mocks.hydrate).not.toHaveBeenCalled()

    mocks.files.mockResolvedValue([after])
    const observe = mocks.observe.mock.calls[0]?.[0] as (event: { type: 'files'; sessionId: string }) => void
    observe({ type: 'files', sessionId: 'thread-1' })
    await flushPromises()
    expect(view.find('.native-diff').exists()).toBe(false)
    expect(disclosure.text()).toContain('无法显示差异')
    expect(disclosure.text()).not.toContain('本机旧内容')
    await diffButton.trigger('click')
    await diffButton.trigger('click')
    expect(mocks.readConversationFile).toHaveBeenCalledTimes(2)
  })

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

  it('skips remote sync.open when creating and submitting a brand-new local conversation', async () => {
    route.params.conversationId = ''
    const view = await setup()
    expect(mocks.syncOpen).not.toHaveBeenCalled()

    const composer = view.getComponent(ChatComposer)
    composer.vm.$emit('update:modelValue', '你好')
    await nextTick()
    composer.vm.$emit('send')
    await flushPromises()

    expect(mocks.createSession).toHaveBeenCalledTimes(1)
    expect(mocks.routerPush).toHaveBeenCalled()
    expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 'created-session',
      prompt: '你好',
    }))
    // 刚创建的本地会话尚未同步到服务端，不应立即发 GET ?view=sync 导致必现 404
    expect(mocks.syncOpen).not.toHaveBeenCalled()
  })

  it('restores remembered model and reasoning effort immediately without flashing the default catalog model', async () => {
    const policy = {
      model: { id: 'deepseek', supports_tools: true },
      reasoning: 'low',
      webSearch: false,
      office: false,
      maxModelCalls: 8,
      maxToolCalls: 8,
    }
    mocks.checkpoint.mockResolvedValue({
      version: 1,
      status: 'completed',
      runId: 'prev-turn',
      modelCalls: 1,
      toolCalls: 0,
      policy,
      messages: [{ role: 'user', content: '测试问题', timestamp: 1 }],
    })
    const seenModels: string[] = []
    mocks.syncOpen.mockImplementationOnce(async () => {
      // 在远端 sync.open 完成前，本地已恢复记忆模型
      const currentComposer = wrapper?.findComponent(ChatComposer)
      if (currentComposer?.exists()) seenModels.push(String(currentComposer.props('model')))
      return 'synced'
    })

    const view = await setup()
    const composer = view.getComponent(ChatComposer)
    expect(seenModels).toEqual(['deepseek'])
    expect(composer.props('model')).toBe('deepseek')
    expect(composer.props('effort')).toBe('low')
  })

  it('keeps new conversation composer interactive while another background conversation is running', async () => {
    route.params.conversationId = ''
    runtime.busy = true
    runtime.sessionId = 'thread-1'
    runtime.runningSessionIds = ['thread-1']
    runtime.activeRunCount = 1
    runtime.atCapacity = false

    const view = await setup()
    const composer = view.getComponent(ChatComposer)
    expect(composer.props('disabled')).toBe(false)
    expect(view.find('.native-blocked-strip').exists()).toBe(false)

    composer.vm.$emit('update:modelValue', '并行的新问题')
    await nextTick()
    composer.vm.$emit('send')
    await flushPromises()

    expect(mocks.createSession).toHaveBeenCalledTimes(1)
    expect(runtime.start).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 'created-session',
      prompt: '并行的新问题',
    }))
  })

  it('shows clear capacity / background approval strips when blocked or waiting approval', async () => {
    route.params.conversationId = ''
    runtime.runningSessionIds = ['thread-1', 'thread-2', 'thread-3']
    runtime.activeRunCount = 3
    runtime.atCapacity = true
    runtime.waitingApprovalSessionIds = ['thread-1']

    const view = await setup()
    expect(view.getComponent(ChatComposer).props('disabled')).toBe(true)
    expect(view.get('.native-blocked-strip').text()).toContain('已有 3 个对话并行运行')
    expect(view.get('.native-blocked-strip').text()).toContain('查看运行中对话')
    expect(view.get('.native-blocked-strip').findComponent({ name: 'RouterLink' }).props('to')).toEqual({
      name: 'NativeWorkbenchChat',
      params: { conversationId: 'thread-1' },
    })
    expect(view.get('.native-bg-notice').text()).toContain('测试对话')
    expect(view.get('.native-bg-notice').text()).toContain('前往处理')
    expect(view.get('.native-bg-notice').findComponent({ name: 'RouterLink' }).props('to')).toEqual({
      name: 'NativeWorkbenchChat',
      params: { conversationId: 'thread-1' },
    })
  })

  it('preserves unsent drafts across conversation switches and remembers user model preference', async () => {
    const secondSession = { id: 'thread-2', title: '第二个对话', createdAt, updatedAt: createdAt }
    mocks.listSessions.mockResolvedValue([session, secondSession])
    const view = await setup()
    const composer = view.getComponent(ChatComposer)

    composer.vm.$emit('update:modelValue', '留在 thread-1 的草稿')
    composer.vm.$emit('update:model', 'deepseek')
    await nextTick()
    composer.vm.$emit('update:effort', 'low')
    await nextTick()

    route.params.conversationId = 'thread-2'
    await flushPromises()
    expect(composer.props('modelValue')).toBe('')

    composer.vm.$emit('update:modelValue', '留在 thread-2 的草稿')
    await nextTick()

    route.params.conversationId = 'thread-1'
    await flushPromises()
    expect(composer.props('modelValue')).toBe('留在 thread-1 的草稿')

    // 切回新对话（无历史 checkpoint）时应自动沿用用户偏好 deepseek / low
    route.params.conversationId = ''
    await flushPromises()
    expect(composer.props('model')).toBe('deepseek')
    expect(composer.props('effort')).toBe('low')
  })

  it('does not abort active same-account background runs when returning to workbench chat view', async () => {
    route.params.conversationId = 'thread-1'
    runtime.runningSessionIds = ['thread-1']
    runtime.activeRunCount = 1
    runtime.busy = true
    runtime.accountId = 42

    await setup()

    expect(runtime.stopAllAndWait).not.toHaveBeenCalled()
    expect(runtime.stopAndWait).not.toHaveBeenCalled()
    expect(runtime.stopForeignAccountRuns).toHaveBeenCalledWith(42)
  })
})
