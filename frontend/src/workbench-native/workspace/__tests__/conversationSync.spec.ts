import { describe, expect, it } from 'vitest'
import type { NativeCheckPoint } from '../../protocol'
import { nativeSegmentAnswer, projectCheckpoint, splitNativeTurn } from '../../presentation'
import { completedConversationTurn, nativeJSONBytes, type NativeConversationTurn } from '../conversationRecord'
import { projectNativeCheckpoint, projectPreviouslySyncedFiles, restoreConversationCheckpoint, selectedConversationTurns, syncTurnPresentation } from '../conversationSync'
import { safeFileName } from '../files'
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

  it('keeps file extensions and bounds payload size as measured by Go JSON encoding', () => {
    const name = safeFileName('长文件名好'.repeat(90) + '.xlsx')
    expect(name.endsWith('.xlsx')).toBe(true)
    expect(new TextEncoder().encode(name).length).toBeLessThanOrEqual(240)
    expect(nativeJSONBytes({ text: '<\u2028>' })).toEqual(new TextEncoder().encode('{"text":"\\u003c\\u2028\\u003e"}').length)
  })
})
