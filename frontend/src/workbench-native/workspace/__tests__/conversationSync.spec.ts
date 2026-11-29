import { describe, expect, it } from 'vitest'
import type { NativeCheckPoint } from '../../protocol'
import { projectNativeCheckpoint } from '../conversationSync'

function checkpoint(overrides: Partial<NativeCheckPoint> = {}): NativeCheckPoint {
  return {
    version: 1, runId: 'run-id', status: 'completed',
    policy: { model: { id: 'gpt-5', display_name: 'GPT-5' }, keyId: 5, reasoning: 'high', webSearch: true, office: true, maxModelCalls: 24, maxToolCalls: 64 },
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
})
