import { afterEach, describe, expect, it, vi } from 'vitest'
import type { NativeCheckPoint } from '../../protocol'
import { nativeSegmentAnswer, projectCheckpoint, splitNativeTurn } from '../../presentation'
import { completedConversationTurn, nativeJSONBytes, type NativeConversationMutation, type NativeConversationRecord, type NativeConversationTurn } from '../conversationRecord'
import { createNativeConversationSync, projectNativeCheckpoint, projectPreviouslySyncedFiles, restoreConversationCheckpoint, selectedConversationTurns, syncTurnPresentation } from '../conversationSync'
import { safeFileName } from '../files'
import type { NativeWorkspace } from '../index'
import type { NativeFileVersion } from '../types'

function checkpoint(overrides: Partial<NativeCheckPoint> = {}): NativeCheckPoint {
  return {
    version: 1, runId: 'run-id', status: 'completed',
    policy: { model: { id: 'gpt-5', display_name: 'GPT-5' }, reasoning: 'high', webSearch: true, office: true, maxModelCalls: 24, maxToolCalls: 64 },
    messages: [
      { role: 'system', content: 'private prompt', timestamp: 1 },
      { role: 'user', content: [{ type: 'text', text: '完成工作' }, { type: 'image', data: 'PRIVATE_IMAGE_BYTES', mimeType: 'image/png' }], timestamp: 2 },
      { role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'gpt-5', content: [
        { type: 'thinking', thinking: 'PRIVATE_REASONING' }, { type: 'text', text: '已完成报告' },
      ], usage: { input: 10, output: 2, cacheRead: 0, cacheWrite: 0, totalTokens: 12, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } }, stopReason: 'stop', timestamp: 3 },
      { role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'gpt-5', content: [ { type: 'text', text: '未完成部分响应' } ],
        usage: { input: 1, output: 1, cacheRead: 0, cacheWrite: 0, totalTokens: 2, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } }, stopReason: 'aborted', timestamp: 4 },
      { role: 'toolResult', toolCallId: 'secret', toolName: 'web_search', content: [{ type: 'text', text: 'PRIVATE_SEARCH_RECEIPT' }], isError: false, timestamp: 5 },
    ],
    modelCalls: 2, toolCalls: 1,
    pending: { operationId: 'PRIVATE_REQUEST_BODY' } as NativeCheckPoint['pending'],
    ...overrides,
  }
}

describe('native conversation sync against earlier servers', () => {
  const sessionId = '2294478c-87ad-4b19-a485-07f59f829909'
  const turnId = 'a98a415c-c5ec-447c-929d-9ebc12e14df9'
  const now = new Date().toISOString()
  const record: NativeConversationRecord = { id: sessionId, title: '对话', revision: 1, deleted: false, created_at: now, updated_at: now }
  const entry = {
    kind: 'turn', sessionId, operationId: '3778e233-f44a-42bb-9a3f-570a115cfe9e', sequence: 1, baseRevision: 0, title: record.title,
    turn: { id: turnId, status: 'completed', messages: [{ id: 'first', turn_id: turnId, role: 'user', text: 'hi', created_at: now }],
      tools: [{ id: 'search', name: '搜索文件', state: 'done', tool_name: 'search_text', parameters_summary: '{"query":"hi"}', input_summary: 'hi' }] },
  } satisfies NativeConversationMutation

  function fixture() {
    const pending: NativeConversationMutation[] = [entry]
    const workspace = {
      userId: '42',
      conversationState: vi.fn(async () => ({ revision: 1 })),
      listConversationOutbox: vi.fn(async () => pending),
      acknowledgeConversationMutation: vi.fn(async () => { pending.length = 0 }),
      updatePendingConversationMutation: vi.fn(async (updated: NativeConversationMutation) => {
        const index = pending.findIndex(item => item.operationId === updated.operationId)
        if (index >= 0) pending[index] = updated
      }),
      updateConversationHeader: vi.fn(),
    }
    localStorage.setItem('auth_token', `header.${btoa(JSON.stringify({ user_id: 42 }))}.signature`)
    vi.stubGlobal('indexedDB', { databases: async () => [] })
    vi.stubGlobal('navigator', { locks: { request: async (_name: string, _options: LockOptions, run: () => Promise<void>) => run() } })
    return { pending, workspace, sync: createNativeConversationSync(42, workspace as unknown as NativeWorkspace) }
  }

  afterEach(() => {
    vi.unstubAllGlobals()
    localStorage.removeItem('auth_token')
  })

  it('retries a legacy decoding error with the same operation ID and only the optional fields removed', async () => {
    const { sync, workspace } = fixture()
    const requests: Array<{ operation_id: string; turn: NativeConversationTurn }> = []
    const fetch = vi.fn(async (_path: string, init: RequestInit) => {
      const body = JSON.parse(String(init.body)) as typeof requests[number]
      requests.push(body)
      if (body.turn.tools?.some(tool => tool.tool_name || tool.parameters_summary)) {
        return Response.json({ code: 400, reason: 'NATIVE_CONVERSATION_INVALID' }, { status: 400 })
      }
      return Response.json({ code: 0, data: { conversation: record, revision: 1, turn_id: turnId } })
    })
    vi.stubGlobal('fetch', fetch)
    await sync.flush()
    sync.close()

    expect(requests).toHaveLength(2)
    const compatible = { ...entry.turn, tools: [{ id: 'search', name: '搜索文件', state: 'done', input_summary: 'hi' }] }
    expect(requests[1]).toEqual({ ...requests[0], turn: compatible })
    expect(requests[1]?.operation_id).toBe(entry.operationId)
    expect(workspace.acknowledgeConversationMutation).toHaveBeenCalledTimes(1)
    expect(workspace.acknowledgeConversationMutation).toHaveBeenCalledWith({ ...entry, turn: compatible }, record, 1)
  })

  it('preserves the request after an unrelated error', async () => {
    const { sync, workspace } = fixture()
    const fetch = vi.fn(async () => Response.json({ code: 400, reason: 'OTHER_ERROR' }, { status: 400 }))
    vi.stubGlobal('fetch', fetch)
    await sync.flush()
    sync.close()
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(workspace.acknowledgeConversationMutation).not.toHaveBeenCalled()
    expect(workspace.updatePendingConversationMutation).toHaveBeenCalledWith({ ...entry, blockedReason: expect.any(String) })
  })

  it('drops projected replay on a rollback decoder error while preserving the public timeline', async () => {
    const { pending, sync } = fixture()
    const context = { v: 1, projected: true, context: { version: 1 } }
    const original = { ...entry, turn: { ...entry.turn, context } }
    pending[0] = original
    const requests: Array<{ operation_id: string; turn: NativeConversationTurn }> = []
    vi.stubGlobal('fetch', vi.fn(async (_path: string, init: RequestInit) => {
      const body = JSON.parse(String(init.body)) as typeof requests[number]
      requests.push(body)
      if (body.turn.context) return Response.json({ code: 400, reason: 'NATIVE_CONVERSATION_INVALID' }, { status: 400 })
      return Response.json({ code: 0, data: { conversation: record, revision: 1, turn_id: turnId } })
    }))
    await sync.flush()
    sync.close()
    expect(requests).toHaveLength(2)
    expect(requests[1]).toMatchObject({ operation_id: original.operationId, turn: { id: turnId, messages: original.turn.messages } })
    expect(requests[1]?.turn.context).toBeUndefined()
  })

  it('persists a rollback-compatible replay request before retrying with the same operation ID', async () => {
    const { pending, sync, workspace } = fixture()
    const original: NativeConversationMutation = {
      ...entry,
      turn: { ...entry.turn, tools: undefined, context: { v: 1, context: { version: 1, prunedBeforeTurnId: turnId } } },
    }
    pending[0] = original
    const requests: Array<{ operation_id: string; turn: NativeConversationTurn }> = []
    vi.stubGlobal('fetch', vi.fn(async (_path: string, init: RequestInit) => {
      const body = JSON.parse(String(init.body)) as typeof requests[number]
      requests.push(body)
      if (requests.length === 1) {
        return Response.json({ code: 400, reason: 'NATIVE_CONVERSATION_INVALID' }, { status: 400 })
      }
      if (requests.length === 2) {
        expect(pending[0]).toMatchObject({ operationId: original.operationId, turn: { id: turnId, context: undefined } })
        throw new DOMException('response lost', 'TimeoutError')
      }
      return Response.json({ code: 0, data: { conversation: record, revision: 1, turn_id: turnId } })
    }))
    try {
      await sync.flush()
      expect(workspace.acknowledgeConversationMutation).not.toHaveBeenCalled()
      await sync.flush()
      expect(requests).toHaveLength(3)
      expect(requests[1]).toEqual(requests[2])
      expect(requests[2]?.operation_id).toBe(original.operationId)
      expect(requests[2]?.turn.messages).toEqual(original.turn.messages)
      expect(requests[2]?.turn.context).toBeUndefined()
      expect(workspace.acknowledgeConversationMutation).toHaveBeenCalledOnce()
    } finally { sync.close() }
  })

  it('places a synced fork with its local source project without sending the project to the server', async () => {
    const { sync, workspace } = fixture()
    const branch = { ...record, id: '69c4f503-7125-4ba5-89b9-d854e8ba9f94', branch_from: sessionId }
    let payload: unknown
    vi.stubGlobal('fetch', vi.fn(async (_path: string, init: RequestInit) => {
      payload = JSON.parse(String(init.body))
      return Response.json({ code: 0, data: { conversation: branch, revision: 1, branched: true, turn_id: turnId } })
    }))
    try {
      await expect(sync.fork(sessionId, turnId)).resolves.toEqual(branch)
      expect(payload).toEqual({ operation_id: expect.any(String), turn_id: turnId })
      expect(workspace.updateConversationHeader).toHaveBeenCalledWith(branch, { inheritProjectFrom: sessionId })
    } finally { sync.close() }
  })

  it('continues other sessions when one request times out and preserves the original operation', async () => {
    const { pending, sync, workspace } = fixture()
    const second = { ...entry, sessionId: 'afa2cffe-a2b6-4c2f-8da5-bbe48c3df573',
      operationId: '1a4eb473-e9a0-4c71-9b0a-27b7b772fd5c' }
    const secondRecord = { ...record, id: second.sessionId }
    pending.push(second)
    const fetch = vi.fn(async (path: string, init: RequestInit) => {
      expect(init.signal).toBeInstanceOf(AbortSignal)
      if (path.includes(entry.sessionId)) throw new DOMException('deadline exceeded', 'TimeoutError')
      return Response.json({ code: 0, data: { conversation: secondRecord, revision: 1, turn_id: turnId } })
    })
    vi.stubGlobal('fetch', fetch)
    await sync.flush()
    sync.close()
    expect(fetch.mock.calls.map(([path]) => path)).toEqual([
      expect.stringContaining(entry.sessionId), expect.stringContaining(second.sessionId),
    ])
    expect(workspace.acknowledgeConversationMutation).toHaveBeenCalledWith(second, secondRecord, 1)
    expect(workspace.updatePendingConversationMutation).not.toHaveBeenCalled()
  })
})

describe('projectNativeCheckpoint', () => {
  it('projects only committed user and assistant text without credentials or execution data', () => {
    const committed = checkpoint({ pending: undefined })
    const result = projectNativeCheckpoint(committed, 'Agent 工作', [
      { version_id: 'local-file', state: 'local_unavailable', name: '本机报告.docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' },
      { version_id: 'synced-file', state: 'synced', resource_id: 'owned-resource', cloud_version_id: 'owned-version', name: '资料.txt', mime: 'text/plain', bytes: 16, sha256: 'a'.repeat(64) },
    ])
    expect(result.messages).toEqual([
      { id: 'message-1-2', turn_id: 'turn-0-2', role: 'user', text: '完成工作', created_at: new Date(2).toISOString() },
      { id: 'message-2-3', turn_id: 'turn-0-2', role: 'assistant', text: '已完成报告', model: 'gpt-5', created_at: new Date(3).toISOString() },
    ])
    expect(JSON.stringify(result)).not.toMatch(/PRIVATE|reasoning|toolCall|apiKey|keyId|usage|operationId/)
    expect(result.files[0]).toEqual(expect.objectContaining({ state: 'local_unavailable' }))
    expect(result.files[1]).toEqual(expect.objectContaining({ state: 'synced', resource_id: 'owned-resource' }))
  })

  it.each(['running', 'interrupted'] as const)(
    'refuses to publish a %s checkpoint', status => {
      expect(() => projectNativeCheckpoint(checkpoint({ status, pending: undefined }), 'title', [])).toThrow()
    },
  )

  it('refuses to publish a checkpoint while an upstream model request is pending', () => {
    expect(() => projectNativeCheckpoint(checkpoint(), 'title', [])).toThrow()
  })

  it('includes only older files with a cloud identity when migrating a browser conversation', () => {
    const file = (id: string): NativeFileVersion => ({
      id, resourceId: id, name: `${id}.txt`, mime: 'text/plain', bytes: 8, sha256: 'a'.repeat(64),
      source: 'generated', createdAt: new Date(1).toISOString(), inLibrary: false,
    })
    const migrated = projectPreviouslySyncedFiles([
      file('local-draft'),
      file('uploaded'),
      { ...file('older-cloud-file'), legacy: { resourceId: 'old-resource', versionId: 'old-version' } },
    ], [
      { versionId: 'local-draft', status: 'pending', operationId: 'pending' },
      { versionId: 'uploaded', status: 'synced', operationId: 'synced', cloud: {
        resourceId: 'confirmed-resource', versionId: 'confirmed-version', bytes: 8, sha256: 'a'.repeat(64),
      } },
    ])
    expect(migrated).toMatchObject([
      { version_id: 'uploaded', state: 'synced', name: 'uploaded.txt', cloud_version_id: 'confirmed-version' },
      { version_id: 'older-cloud-file', state: 'synced', name: 'older-cloud-file.txt', cloud_version_id: 'old-version' },
    ])
  })
})

describe('native conversation rounds', () => {
  const turnId = 'a98a415c-c5ec-447c-929d-9ebc12e14df9'
  const originalId = '2294478c-87ad-4b19-a485-07f59f829909'
  const fileId = 'e2cc177d-ec2f-448e-95b7-4c891b59686e'
  const pendingFile = { version_id: fileId, name: '交付.docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', state: 'pending' as const }
  const previous: NativeConversationTurn = {
    id: originalId, status: 'completed',
    messages: [{ id: 'message-1', turn_id: originalId, role: 'user', text: '旧问题', created_at: new Date(1).toISOString() }],
    context: { v: 1, context: { version: 1 } },
  }

  it('submits only the settled replacement, includes its true parent, and omits raw private state', () => {
    const local = checkpoint({ runId: turnId, pending: undefined, turnsByMessage: { 1: { runId: turnId, attachments: [{ versionId: fileId, name: pendingFile.name }] } } })
    const turn = completedConversationTurn(local, { promptIndex: 1, replaceRunId: originalId, deliveryVersionIds: [fileId] },
      [pendingFile], { revision: 4, head: originalId, contextVersion: 'native-v1' })
    expect(turn).toMatchObject({ id: turnId, replace_turn_id: originalId, parent_turn_id: undefined,
      output_version_ids: [fileId], attachment_version_ids: [fileId], context_version: 'native-v1',
      messages: [expect.objectContaining({ text: '完成工作' }), expect.objectContaining({ text: '已完成报告' })],
    })
    expect(JSON.stringify(turn)).not.toMatch(/PRIVATE|usage|thinking/)
    expect(completedConversationTurn({ ...local, status: 'interrupted' }, { promptIndex: 1 }, [], { revision: 0 })).toBeUndefined()
  })

  it('replays the selected version, updates its delivery, and restores ordered model context', () => {
    const local = checkpoint({ runId: turnId, pending: undefined, turnsByMessage: { 1: { runId: turnId } } })
    const turn = completedConversationTurn(local, { promptIndex: 1, replaceRunId: originalId, deliveryVersionIds: [fileId], replay: {
      v: 1, context: { version: 1, fromTurnId: turnId },
      messages: [{ role: 'user', timestamp: 2, content: '完成工作' }, { role: 'assistant', timestamp: 3, model: 'gpt-5', api: 'openai-responses',
        provider: 'openai', stopReason: 'stop', content: [{ type: 'text', text: '已完成报告' }] }],
    } }, [pendingFile], { revision: 4, head: originalId })!
    const ready = { ...pendingFile, state: 'synced' as const, cloud_version_id: 'cloud-version' }
    const changes = [
      { revision: 1, kind: 'turn' as const, turn: previous },
      { revision: 3, kind: 'turn' as const, turn },
      { revision: 4, kind: 'files' as const, turn_id: turnId, files: [ready] },
    ]
    expect(selectedConversationTurns(changes)).toEqual([{ ...turn, files: [ready] }])
    const resolve = (id?: string) => id === 'gpt-5' ? local.policy : undefined
    const replay = restoreConversationCheckpoint(changes, undefined, resolve)
    expect(replay).toMatchObject({ runId: turnId, policy: local.policy, contextNeedsRebase: false,
      context: { version: 1, fromTurnId: turnId }, turnsByMessage: { 0: { runId: turnId, deliveryVersionIds: [fileId] } },
    })
    expect(replay?.messages.map(message => message.role)).toEqual(['user', 'assistant'])
  })

  it('keeps a delivered answer before steering and restores each delivery with its answer without replay', () => {
    const laterFile = { ...pendingFile, version_id: '3778e233-f44a-42bb-9a3f-570a115cfe9e', name: '新版.docx' }
    const source = checkpoint().messages[2]!
    if (source.role !== 'assistant') throw new Error('Expected a fixture assistant message')
    const answer = (text: string) => ({ ...source, content: [{ type: 'text' as const, text }] })
    const delivery = (id: string, versionId: string): NativeCheckPoint['messages'] => [
      { ...source, stopReason: 'toolUse', content: [{ type: 'toolCall', id, name: 'deliver_files', arguments: { version_ids: [versionId] } }] },
      { role: 'toolResult', toolCallId: id, toolName: 'deliver_files', isError: false, timestamp: 3,
        content: [{ type: 'text', text: JSON.stringify({ delivered_version_ids: [versionId] }) }] },
    ]
    const local = checkpoint({ runId: turnId, pending: undefined, turnsByMessage: { 0: { runId: turnId, steeringMessageIndexes: [4, 5] } }, messages: [
      { role: 'user', content: '做个海报', timestamp: 2 },
      ...delivery('file-first', fileId),
      answer('第一版已交付'),
      { role: 'user', content: '加点颜色', timestamp: 4 },
      { role: 'user', content: '换复古风', timestamp: 5 },
      ...delivery('file-later', laterFile.version_id),
      answer('复古版已交付'),
    ] })
    const turn = completedConversationTurn(local, { promptIndex: 0, deliveryVersionIds: [fileId, laterFile.version_id] },
      [pendingFile, laterFile], { revision: 0 })!
    expect(turn.messages.map(({ text }) => text)).toEqual(['做个海报', '第一版已交付', '加点颜色', '换复古风', '复古版已交付'])
    expect(turn.tools).toMatchObject([
      { after_message_id: turn.messages[0]!.id, delivered_version_ids: [fileId] },
      { after_message_id: turn.messages[3]!.id, delivered_version_ids: [laterFile.version_id] },
    ])
    const changes = [{ revision: 1, kind: 'turn' as const, turn }]
    const restored = restoreConversationCheckpoint(changes)
    const summarize = (projected: ReturnType<typeof projectCheckpoint>['turns'][number]) => splitNativeTurn(projected).map(segment => ({
      prompt: segment.user.content, answer: nativeSegmentAnswer(segment.items).text,
      delivered: segment.items.flatMap(item => item.kind === 'tool' ? item.deliveredVersionIds ?? [] : []),
    }))
    const [localTurn] = projectCheckpoint(local).turns
    const [restoredTurn] = syncTurnPresentation(projectCheckpoint(restored!).turns, changes)
    expect(summarize(restoredTurn!)).toEqual(summarize(localTurn!))
    expect(summarize(restoredTurn!)).toEqual([
      { prompt: '做个海报', answer: '第一版已交付', delivered: [fileId] },
      { prompt: '加点颜色', answer: '', delivered: [] },
      { prompt: '换复古风', answer: '复古版已交付', delivered: [laterFile.version_id] },
    ])
  })

  it('restores safe tool details, original batch boundaries and output links without replay', () => {
    const answer = checkpoint().messages[2]!
    if (answer.role !== 'assistant') throw new Error('Expected a fixture assistant message')
    const privateFile = '3778e233-f44a-42bb-9a3f-570a115cfe9e'
    const search = (id: string, query: string) => ({ type: 'toolCall' as const, id, name: 'web_search', arguments: { query, hidden: 'PRIVATE_ARGUMENT' } })
    const call = (id: string, name: string, args: Record<string, unknown>) => ({ type: 'toolCall' as const, id, name, arguments: args })
    const reply = (content: typeof answer.content) => ({ ...answer, stopReason: 'toolUse' as const, content })
    const receipt = (toolCallId: string, toolName: string, details: Record<string, unknown>): NativeCheckPoint['messages'][number] => ({
      role: 'toolResult', toolCallId, toolName, isError: false, timestamp: 3, durationMs: 1360, details,
      content: [{ type: 'text', text: 'PRIVATE_RAW_RESULT' }],
    })
    const results = [{ title: '图表说明', url: 'https://example.com/chart', snippet: '这篇网页介绍图表。' }]
    const local = checkpoint({ runId: turnId, pending: undefined, turnsByMessage: { 0: { runId: turnId, completedAt: 3005 } }, messages: [
      { role: 'user', content: '查看并生成报告', timestamp: 2 },
      reply([search('one', '最近更新'), search('two', '图表设计'),
        { type: 'thinking', thinking: 'PRIVATE_REASONING', thinkingSignature: JSON.stringify({
          type: 'reasoning', summary: [{ type: 'summary_text', text: '内部过程摘要' }],
        }) },
        search('three', '历史更新')]),
      receipt('one', 'web_search', { results }), receipt('two', 'web_search', {}),
      receipt('three', 'web_search', {}),
      reply([search('four', '旧版记录')]), receipt('four', 'web_search', {}),
      reply([call('draft', 'write_text', { name: 'PRIVATE_DRAFT.txt', text: 'PRIVATE_DRAFT_BODY' })]),
      receipt('draft', 'write_text', { version_id: privateFile, name: 'PRIVATE_DRAFT.txt' }),
      reply([call('output', 'write_text', { name: pendingFile.name, text: 'REPORT_BYTES' })]),
      receipt('output', 'write_text', { version_id: fileId, name: pendingFile.name }),
      reply([call('deliver', 'deliver_files', { version_ids: [fileId] })]),
      receipt('deliver', 'deliver_files', { delivered_version_ids: [fileId] }),
      answer,
    ] })
    const saved = completedConversationTurn(local, { promptIndex: 0,
      privateToolActivityIds: ['tool-7-0'], deliveryVersionIds: [fileId] }, [pendingFile], { revision: 0 })!
    expect(saved.duration_ms).toBe(3003)
    expect(saved.tools?.slice(0, 4).map(tool => tool.batch_id)).toEqual([
      'tool-batch-1', 'tool-batch-1', 'tool-batch-1:1', 'tool-batch-5',
    ])
    expect(saved.tools?.[0]).toMatchObject({
      tool_name: 'web_search', input_summary: '最近更新', result_summary: '图表说明', sources: results, duration_ms: 1360,
    })
    expect(JSON.parse(saved.tools?.[0]?.parameters_summary ?? '{}')).toEqual({ query: '最近更新' })
    expect(saved.tools?.slice(4)).toMatchObject([
      { id: 'tool-7-0', name: '生成文本文件', tool_name: 'write_text' },
      { generated_version_id: fileId },
      { delivered_version_ids: [fileId] },
    ])
    expect(saved.tools?.[4]?.parameters_summary).toBeUndefined()
    expect(JSON.stringify(saved)).not.toMatch(/PRIVATE|REPORT_BYTES|内部过程摘要/)
    const wireTurn = JSON.parse(JSON.stringify(saved)) as NativeConversationTurn
    const changes = [{ revision: 1, kind: 'turn' as const, turn: wireTurn }]
    const restored = restoreConversationCheckpoint(changes)
    const [presented] = syncTurnPresentation(projectCheckpoint(restored!).turns, changes)
    expect(presented?.durationMs).toBe(3003)
    expect(presented?.references).toEqual(results)
    expect(presented?.items.map(item => item.kind)).toEqual([...Array(7).fill('tool'), 'assistant'])
    expect(presented?.items[0]).toMatchObject({
      batchId: 'tool-batch-1', toolName: 'web_search', input: '最近更新', result: '图表说明', sources: results,
      parameters: saved.tools?.[0]?.parameters_summary,
    })
    expect(presented?.items[4]).toMatchObject({ toolName: 'write_text', parameters: undefined })
    expect(presented?.items[5]).toMatchObject({ generatedVersionId: fileId })
    expect(presented?.items[6]).toMatchObject({ deliveredVersionIds: [fileId] })
  })

  it('restores tool labels and input from older conversation records', () => {
    const turn: NativeConversationTurn = { ...previous, tools: [{
      id: 'legacy-search', name: '联网搜索', state: 'done', input_summary: '历史查询',
    }] }
    const changes = [{ revision: 1, kind: 'turn' as const, turn }]
    const restored = restoreConversationCheckpoint(changes)!
    const [presented] = syncTurnPresentation(projectCheckpoint(restored).turns, changes)
    expect(presented?.items[0]).toMatchObject({ label: '联网搜索', input: '历史查询', toolName: undefined, parameters: undefined })
  })

  it('omits parameter summaries when the visible sync payload is full', () => {
    const source = checkpoint().messages[2]!
    if (source.role !== 'assistant') throw new Error('Expected a fixture assistant message')
    const body = '<'.repeat(40_000)
    const local = checkpoint({ runId: turnId, pending: undefined, turnsByMessage: { 0: { runId: turnId } }, messages: [
      { role: 'user', content: body, timestamp: 2 },
      { ...source, stopReason: 'toolUse', content: [{ type: 'toolCall', id: 'one', name: 'web_search', arguments: { query: '状态检查' } }] },
      { role: 'toolResult', toolCallId: 'one', toolName: 'web_search', isError: false, content: [], timestamp: 4 },
      { ...source, content: [{ type: 'text', text: body }] },
    ] })
    const saved = completedConversationTurn(local, { promptIndex: 0 }, [], { revision: 0 })!
    expect(nativeJSONBytes(saved)).toBeLessThanOrEqual(256 * 1024)
    expect(saved.tools?.[0]).toMatchObject({ tool_name: 'web_search', parameters_summary: undefined })
  })

  it('keeps file extensions and bounds payload size as measured by Go JSON encoding', () => {
    const name = safeFileName('长文件名好'.repeat(90) + '.xlsx')
    expect(name.endsWith('.xlsx')).toBe(true)
    expect(new TextEncoder().encode(name).length).toBeLessThanOrEqual(240)
    expect(nativeJSONBytes({ text: '<\u2028>' })).toEqual(new TextEncoder().encode('{"text":"\\u003c\\u2028\\u003e"}').length)
  })

  it('keeps oversized visible turns inside the serialized sync budget', () => {
    const source = checkpoint().messages[2]!
    if (source.role !== 'assistant') throw new Error('Expected a fixture assistant message')
    const body = '<"\u2028'.repeat(40_000)
    const local = checkpoint({ runId: turnId, pending: undefined, turnsByMessage: { 0: { runId: turnId, steeringMessageIndexes: [2] } }, messages: [
      { role: 'user', content: body, timestamp: 2 },
      { ...source, content: [{ type: 'text', text: body }] },
      { role: 'user', content: body, timestamp: 4 },
      { ...source, timestamp: 5, content: [{ type: 'text', text: body }] },
    ] })
    const saved = completedConversationTurn(local, { promptIndex: 0 }, [], { revision: 0 })!
    expect(nativeJSONBytes(saved)).toBeLessThanOrEqual(256 * 1024)
    expect(saved.messages.map(message => message.role)).toEqual(['user', 'assistant', 'user', 'assistant'])
    expect(saved.messages[0]!.text).toMatch(/^<".+…$/s)
  })

  it('aligns cloud tool sync to 128 items and preserves deliveries, failures, and the latest steps', () => {
    const source = checkpoint().messages[2]!
    if (source.role !== 'assistant') throw new Error('Expected a fixture assistant message')
    const fileId = 'f89b60f1-1c9d-4c8f-8e0a-111111111111'
    const calls: Array<{ type: 'toolCall'; id: string; name: string; arguments: Record<string, string> }> = []
    const results: Array<{ role: 'toolResult'; toolCallId: string; toolName: string; isError: boolean; content: Array<{ type: 'text'; text: string }>; details?: Record<string, unknown>; timestamp: number }> = []
    for (let index = 0; index < 140; index++) {
      const id = `call-${index}`
      const isDelivery = index === 1
      const isFailure = index === 5
      calls.push({ type: 'toolCall', id, name: isDelivery ? 'deliver_files' : 'web_search', arguments: { query: `q-${index}` } })
      results.push({
        role: 'toolResult',
        toolCallId: id,
        toolName: isDelivery ? 'deliver_files' : 'web_search',
        isError: isFailure,
        content: [{ type: 'text', text: isFailure ? '失败原因' : 'ok' }],
        ...(isDelivery ? { details: { delivered_version_ids: [fileId], files: [] } } : {}),
        timestamp: 10 + index,
      })
    }
    const local = checkpoint({
      runId: turnId,
      pending: undefined,
      turnsByMessage: { 0: { runId: turnId, deliveryVersionIds: [fileId] } },
      messages: [
        { role: 'user', content: '执行大批量调研与交付', timestamp: 2 },
        { ...source, stopReason: 'toolUse', content: calls },
        ...results,
      ],
    })
    const saved = completedConversationTurn(
      local,
      { promptIndex: 0, deliveryVersionIds: [fileId] },
      [{ version_id: fileId, name: 'report.md', bytes: 12, sha256: 'a'.repeat(64) }],
      { revision: 0 },
    )!
    expect(saved.tools).toHaveLength(128)
    const ids = saved.tools!.map(tool => tool.id)
    // 第 1 条交付步骤、第 5 条失败步骤、以及最后第 139 条最新步骤均须保留，且维持原顺序
    expect(ids).toContain('tool-1-1')
    expect(ids).toContain('tool-1-5')
    expect(ids).toContain('tool-1-139')
    expect(ids.indexOf('tool-1-1')).toBeLessThan(ids.indexOf('tool-1-5'))
    expect(ids.indexOf('tool-1-5')).toBeLessThan(ids.indexOf('tool-1-139'))
  })
})
