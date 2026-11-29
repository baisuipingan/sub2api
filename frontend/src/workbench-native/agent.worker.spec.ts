import { createAssistantMessageEventStream, type AssistantMessage } from '@earendil-works/pi-ai'
import { afterEach, expect, it, vi } from 'vitest'
import type { NativeCheckPoint, NativeRunInput, NativeWorkerCommand, NativeWorkerEvent } from './protocol'

const { openNativeWorkspace, streamNativeResponses } = vi.hoisted(() => ({
  openNativeWorkspace: vi.fn(),
  streamNativeResponses: vi.fn(),
}))
vi.mock('./workspace', () => ({ openNativeWorkspace }))
vi.mock('./responses', () => ({ streamNativeResponses }))

function reply(text: string, stopReason: 'stop' | 'error' = 'stop') {
  const stream = createAssistantMessageEventStream()
  const message: AssistantMessage = {
    role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'test-model',
    content: [{ type: 'text', text }], timestamp: Date.now(), stopReason,
    usage: {
      input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
    },
  }
  if (stopReason === 'error') stream.push({ type: 'error', reason: 'error', error: { ...message, errorMessage: text } })
  else stream.push({ type: 'done', reason: 'stop', message })
  return stream
}

afterEach(() => {
  vi.resetModules()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})

it('saves steering on its original turn and restores that turn if regeneration fails', async () => {
  const worker = new EventTarget()
  let saved: NativeCheckPoint | undefined
  const events: Array<{ event: NativeWorkerEvent; at: NativeCheckPoint | undefined }> = []
  const commitProgress = vi.fn(async ({ checkpoint }: { checkpoint: NativeCheckPoint }) => {
    saved = structuredClone(checkpoint)
  })
  vi.stubGlobal('self', Object.assign(worker, {
    postMessage: (event: NativeWorkerEvent) => events.push({ event, at: saved }),
  }))
  const send = (data: NativeWorkerCommand) => worker.dispatchEvent(new MessageEvent('message', { data }))
  openNativeWorkspace.mockResolvedValue({
    close: vi.fn(),
    withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
      listFiles: async () => [],
      loadCheckpoint: async () => saved && structuredClone(saved),
      saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
      listRemoteRequests: async () => [],
      listConversationFiles: async () => [],
      commitProgress,
    }),
  })
  const first = createAssistantMessageEventStream()
  streamNativeResponses
    .mockReturnValueOnce(first)
    .mockReturnValueOnce(reply('已根据补充要求回答'))
    .mockReturnValueOnce(reply('模型暂不可用', 'error'))
  const input: NativeRunInput = {
    sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '原始问题',
    policy: { model: { id: 'test-model' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 },
  }
  await import('./agent.worker')
  send({ type: 'run', input })
  await vi.waitFor(() => expect(streamNativeResponses).toHaveBeenCalledTimes(1))
  send({ type: 'steer', id: 'steering-command', text: '补充要求' })
  first.end(await reply('原始回答').result())
  await vi.waitFor(() => expect(events.at(-1)?.event.type).toBe('idle'))

  expect(saved?.turnsByMessage).toEqual({
    0: { runId: saved?.runId, attachments: [], steeringMessageIndexes: [2], completedAt: expect.any(Number) },
  })
  const ack = events.find(({ event }) => event.type === 'steering-saved')
  expect(ack?.event).toEqual({ type: 'steering-saved', id: 'steering-command' })
  expect(ack?.at?.messages[2]).toMatchObject({ role: 'user', content: '补充要求' })
  expect(commitProgress).toHaveBeenCalledOnce()
  expect(commitProgress).toHaveBeenCalledWith(expect.objectContaining({
    completedTurn: expect.objectContaining({
      promptIndex: 0,
      replay: expect.objectContaining({ messages: expect.arrayContaining([expect.objectContaining({ role: 'user', content: '补充要求' })]) }),
    }),
  }))

  const completed = saved
  events.length = 0
  send({ type: 'run', input: { ...input, replaceRunId: completed?.runId } })
  await vi.waitFor(() => expect(events.at(-1)?.event.type).toBe('idle'))
  expect(streamNativeResponses).toHaveBeenCalledTimes(3)
  expect(events.some(({ event }) => event.type === 'error' && event.message === '模型暂不可用')).toBe(true)
  expect(saved).toEqual(completed)
  expect(commitProgress).toHaveBeenCalledOnce()
})
