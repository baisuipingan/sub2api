import { describe, expect, it } from 'vitest'
import type { AssistantMessage, Message, ToolCall, ToolResultMessage } from '@earendil-works/pi-ai'
import { projectCheckpoint, projectToolActivity, restoreReplacedTurn } from './presentation'
import type { NativeCheckPoint } from './protocol'

const model: NativeCheckPoint['policy'] = {
  model: { id: 'fixture' }, reasoning: '', webSearch: true, office: true, maxModelCalls: 24, maxToolCalls: 64,
}
const attachment = { versionId: 'abcd', name: 'brief.docx' }
const generated = '3778e233-f44a-42bb-9a3f-570a115cfe9e'

function assistant(content: AssistantMessage['content'], overrides: Partial<AssistantMessage> = {}): AssistantMessage {
  return {
    role: 'assistant', content, api: 'openai-responses', provider: 'openai', model: 'fixture',
    timestamp: 1_020, durationMs: 80, stopReason: 'stop',
    usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
    ...overrides,
  }
}

function call(id: string, name: string, args: ToolCall['arguments']): ToolCall {
  return { type: 'toolCall', id, name, arguments: args }
}

function result(tool: ToolCall, details: ToolResultMessage['details'], timestamp = 1_100): ToolResultMessage {
  return { role: 'toolResult', toolCallId: tool.id, toolName: tool.name, content: [],
    details, durationMs: 37, isError: false, timestamp }
}

function checkpoint(messages: Message[], overrides: Partial<NativeCheckPoint> = {}): NativeCheckPoint {
  return { version: 1, status: 'completed', policy: model, runId: 'new-run', modelCalls: 1, toolCalls: 2, messages, ...overrides }
}

describe('browser activity projection', () => {
  it('projects tool and assistant blocks in transcript order with only safe detail', () => {
    const search = call('one', 'web_search', { query: 'browser\nreference', api_key: 'secret' })
    const write = call('two', 'write_text', { name: 'draft.md', text: 'private document body' })
    const source = { url: 'https://browser.example/res', title: 'Reference', snippet: 'Short\nexcerpt' }
    const snapshot = checkpoint([
      { role: 'user', timestamp: 1_000, content: [{ type: 'text', text: 'find info' }, { type: 'image', data: 'private image bytes', mimeType: 'image/png' }] },
      assistant([{ type: 'text', text: 'Starting' }, search, write], { stopReason: 'toolUse' }),
      result(write, { name: 'draft.md', version_id: generated, internal: 'private receipt' }),
      result(search, { results: [source, { ...source, title: 'Duplicate' }, { url: 'javascript:alert(1)', title: 'Invalid' },
        { url: 'https://user:secret@browser.example', title: 'Credentials' }] }),
      assistant([{ type: 'text', text: 'Finished' }], { timestamp: 1_105 }),
    ], { turnsByMessage: { 0: { runId: 'new-run', attachments: [attachment], completedAt: 1_200 } },
      pending: { id: 'private operation', body: 'private upstream request', attempts: 0 } })
    const projected = projectCheckpoint(snapshot)
    const [turn] = projected.turns

    expect(turn).toMatchObject({
      runId: 'new-run', attachments: [attachment], durationMs: 200,
      items: [
        { kind: 'assistant', message: { content: [{ text: 'Starting' }] } },
        { kind: 'tool', id: 'tool-1-1', state: 'done', preview: 'browser reference · Duplicate', durationMs: 37 },
        { kind: 'tool', id: 'tool-1-2', state: 'done', generatedVersionId: generated, result: 'draft.md' },
        { kind: 'assistant', message: { content: [{ text: 'Finished' }] } },
      ],
      references: [{ url: source.url, title: 'Duplicate', snippet: 'Short excerpt' }],
    })
    expect(JSON.stringify(projected)).not.toMatch(/private|secret|javascript:/)
  })

  it('shows explicit Responses reasoning summaries while omitting raw thinking and diagnostics', () => {
    const explicit = JSON.stringify({ type: 'reasoning', summary: [{ type: 'summary_text', text: 'Public model summary' }],
      content: [{ type: 'reasoning_text', text: 'private raw reason' }], encrypted_content: 'private encrypted data' })
    const rawOnly = JSON.stringify({ type: 'reasoning', summary: [], content: [{ type: 'reasoning_text', text: 'private fallback' }] })
    const projected = projectCheckpoint(checkpoint([
      { role: 'user', content: 'Question', timestamp: 0 },
      assistant([{ type: 'thinking', thinking: 'private generic field', thinkingSignature: explicit },
        { type: 'thinking', thinking: 'private fallback', thinkingSignature: rawOnly },
        { type: 'thinking', thinking: 'private redacted', thinkingSignature: explicit, redacted: true },
        { type: 'text', text: 'Response' }]),
    ]))
    expect(projected.turns[0]?.durationMs).toBeUndefined()
    expect(projected.turns[0]?.items).toMatchObject([
      { kind: 'reasoning', summary: 'Public model summary' }, { kind: 'assistant' },
    ])
    expect(JSON.stringify(projected)).not.toMatch(/private|thinkingSignature|encrypted_content|diagnostics/)
  })

  it('keeps a completed tool beside its own turn across later messages', () => {
    const read = call('one', 'read_text', { version_id: attachment.versionId })
    const projected = projectCheckpoint(checkpoint([
      { role: 'user', content: 'First', timestamp: 1000 },
      assistant([read], { stopReason: 'toolUse' }),
      result(read, { text: 'private file text' }),
      { role: 'user', content: 'Second', timestamp: 1200 },
    ], { status: 'running' }), [{ id: attachment.versionId, name: attachment.name }])
    expect(projected.turns[0]?.items[0]).toMatchObject({ input: attachment.name, state: 'done', result: '读取 17 个字符' })
    expect(projected.turns[1]).toMatchObject({ attachments: [], items: [] })
    expect(projected.turns[1]?.durationMs).toBeUndefined()
    expect(JSON.stringify(projected)).not.toContain('private file text')
  })

  it('uses pending state only on the active turn and leaves interrupted tools stopped', () => {
    const read = call('one', 'web_read', { url: 'https://browser.example/page' })
    const messages: Message[] = [{ role: 'user', content: 'Read', timestamp: 1_000 }, assistant([read], { stopReason: 'toolUse' })]
    expect(projectCheckpoint(checkpoint(messages, { status: 'running' })).turns[0]?.items[0]).toMatchObject({ state: 'pending' })
    expect(projectCheckpoint(checkpoint(messages, { status: 'interrupted' })).turns[0]?.items[0]).toMatchObject({ state: 'stopped' })
    expect(projectToolActivity('tool', read, new Map(), 'running').sources).toEqual([])
  })

  it('restores the previous turn while retaining the cancelled replacement’s operations for cleanup', () => {
    const user: Message = { role: 'user', content: 'Earlier', timestamp: 500 }
    const previousReply = assistant([{ type: 'text', text: 'Original answer' }])
    const state = checkpoint([user, { role: 'user', content: 'Replacement', timestamp: 2_000 }], {
      pending: { id: 'new-operation', body: 'request', attempts: 0 }, status: 'interrupted',
      modelOperationIds: ['old-operation', 'new-operation'],
      turnsByMessage: { 0: { runId: 'earlier' }, 1: { runId: 'new-run', attachments: [] } },
      replacedTurn: {
        messageIndex: 1, runId: 'old-run', policy: model, messages: [user, previousReply],
        metadata: { runId: 'old-run', attachments: [attachment] }, modelCalls: 2, toolCalls: 0,
      },
    })
    const restored = restoreReplacedTurn(state)
    expect(restored).toMatchObject({ status: 'completed', runId: 'old-run', messages: [user, user, previousReply],
      modelOperationIds: ['old-operation', 'new-operation'], modelCalls: 2,
      turnsByMessage: { 0: { runId: 'earlier' }, 1: { runId: 'old-run', attachments: [attachment] } } })
    expect(restored?.pending).toBeUndefined()
    expect(restored?.replacedTurn).toBeUndefined()
    expect(projectCheckpoint(state)).not.toHaveProperty('replacedTurn')
  })
})
