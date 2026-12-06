import { describe, expect, it } from 'vitest'
import type { AssistantMessage, Message, Model, SystemMessage, ThinkingContent, ToolResultMessage, UserMessage } from '@earendil-works/pi-ai'
import { buildNativeReplayTurn, prepareNativeContext, restoreNativeReplayTurn, storeNativeAssistant } from './context'
import type { NativeCheckPoint } from './protocol'
import { streamNativeResponses } from './responses'
import { completedConversationTurn } from './workspace/conversationRecord'
import { restoreConversationCheckpoint, syncTurnPresentation } from './workspace/conversationSync'
import { projectCheckpoint } from './presentation'

const firstTurn = '10000000-0000-4000-8000-000000000001'
const secondTurn = '10000000-0000-4000-8000-000000000002'
const thirdTurn = '10000000-0000-4000-8000-000000000003'
const callID = 'call_search|fc_search'
const fileID = '10000000-0000-4000-8000-000000000014'
const imageID = '10000000-0000-4000-8000-000000000015'
const outputID = '10000000-0000-4000-8000-000000000016'
const system: SystemMessage = { role: 'system', content: 'Stable workbench instructions.', timestamp: 0 }
const user = (content: string, timestamp = 1): UserMessage => ({ role: 'user', content, timestamp })
const reply = (content: AssistantMessage['content'], stopReason: AssistantMessage['stopReason'] = 'stop', timestamp = 2): AssistantMessage => ({
  role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'gpt-workbench', content, timestamp, stopReason,
  usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
})
const receipt = (tool: string, text: string): ToolResultMessage => ({
  role: 'toolResult', toolCallId: callID, toolName: tool, isError: false, timestamp: 3,
  content: [{ type: 'text', text }], details: { tempBytes: 'local only' }, durationMs: 8.2,
})

function checkpoint(messages: Message[]): NativeCheckPoint {
  return {
    version: 1, runId: firstTurn, status: 'completed', modelCalls: 0, toolCalls: 0, messages,
    policy: { model: { id: 'gpt-workbench', max_input_tokens: 9_000, context_window: 12_000, default_max_output_tokens: 2_000 },
      reasoning: '', webSearch: true, office: true, maxModelCalls: 12, maxToolCalls: 12 },
    turnsByMessage: { 0: { runId: firstTurn } },
  }
}

describe('browser workbench replay context', () => {
  it('shortens an old read near the input budget while preserving its tool pair and the active output', () => {
    const old = { ...receipt('read_text', 'historical evidence '.repeat(950)), toolCallId: 'call_old|fc_old' }
    const fresh = { ...receipt('read_text', 'current evidence '.repeat(100)), toolCallId: 'call_fresh|fc_fresh' }
    const state = checkpoint([
      user('Old request'), reply([{ type: 'toolCall', id: old.toolCallId, name: 'read_text', arguments: {} }], 'toolUse'),
      old, reply([{ type: 'text', text: 'summary' }]), user('Continue', 5),
      reply([{ type: 'toolCall', id: fresh.toolCallId, name: 'read_text', arguments: {} }], 'toolUse', 6), fresh,
    ])
    state.runId = secondTurn
    state.turnsByMessage![4] = { runId: secondTurn }
    const prepared = prepareNativeContext(state, system, 4)
    expect(prepared.state).toMatchObject({ prunedBeforeTurnId: secondTurn, unsignedBefore: { turnId: secondTurn, offset: 0 } })
    expect(prepared.state.fromTurnId).toBeUndefined()
    expect(prepared.messages).toContainEqual(expect.objectContaining({ role: 'assistant', content: [
      expect.objectContaining({ type: 'toolCall', id: 'call_old' }),
    ] }))
    expect(prepared.messages).toContainEqual(expect.objectContaining({ role: 'toolResult', toolCallId: 'call_old',
      content: [{ type: 'text', text: expect.stringContaining('Earlier tool result shortened') }] }))
    expect(prepared.messages).toContain(fresh)
    expect(state.messages[2]).toBe(old)

    const replay = buildNativeReplayTurn({ ...state, context: prepared.state }, 4).replay
    state.context = restoreNativeReplayTurn(JSON.parse(JSON.stringify(replay))).context
    expect(state.context).toEqual(prepared.state)
    state.runId = thirdTurn
    state.turnsByMessage![7] = { runId: thirdTurn }
    state.messages.push(user('Follow up', 7))
    state.policy.model = { ...state.policy.model, max_input_tokens: 70_000, context_window: 80_000 }
    const continued = prepareNativeContext(state, system, 7)
    expect(continued.state).toEqual(prepared.state)
    expect(continued.messages.slice(0, prepared.messages.length)).toEqual(prepared.messages)
    expect(continued.messages.at(-1)).toEqual(user('Follow up', 7))
  })

  it('keeps an admitted request recoverable even if it would exceed the current prompt budget', () => {
    const activePrompt = user('active output '.repeat(3_000))
    const state = checkpoint([activePrompt])
    state.pending = { id: 'submitted', attempts: 0 }
    state.context = { version: 1 }
    const pending = prepareNativeContext(state, system, 0, true)
    expect(pending).toEqual({ messages: [system, activePrompt], state: expect.objectContaining({ version: 1, unsignedBefore: undefined }) })

    delete state.pending
    expect(() => prepareNativeContext(state, system, 0)).toThrow('超过模型上下文预算')
  })

  it('passes plaintext reasoning only to the active tool continuation', async () => {
    const reasoning = new WeakMap<ThinkingContent, ThinkingContent>()
    const item = { type: 'reasoning', id: 'rs_current', content: [{ type: 'reasoning_text', text: 'ephemeral' }] }
    const result = storeNativeAssistant(reply([
      { type: 'thinking', thinking: 'ephemeral', thinkingSignature: JSON.stringify(item) },
      { type: 'toolCall', id: callID, name: 'web_search', arguments: { query: 'current' } },
    ], 'toolUse'), reasoning)
    const state = checkpoint([user('earlier'), storeNativeAssistant(reply([
      { type: 'thinking', thinking: 'past', thinkingSignature: JSON.stringify(item) },
      { type: 'toolCall', id: 'old', name: 'web_search', arguments: {} },
      { type: 'text', text: 'prior result' },
    ])), { ...receipt('web_search', 'old receipt'), toolCallId: 'old' }, user('current'), result, receipt('web_search', 'current receipt')])

    expect(JSON.stringify(state)).not.toContain('ephemeral')
    const prepared = prepareNativeContext(state, system, 3, true, reasoning)
    const model: Model<'openai-responses'> = {
      id: 'gpt-workbench', name: 'Fixture', api: 'openai-responses', provider: 'openai', baseUrl: 'https://gateway.example.test/v1',
      reasoning: true, input: ['text'], contextWindow: 128_000, maxTokens: 8_192, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    }
    let body = ''
    await streamNativeResponses(model, { messages: prepared.messages }, { reasoning: 'max' }, async (_input, init) => {
      body = String(init?.body)
      return new Response(`data: ${JSON.stringify({ type: 'response.completed', response: { id: 'resp_done', status: 'completed', output: [] } })}\n\n`, {
        headers: { 'content-type': 'text/event-stream' },
      })
    }).result()
    expect(JSON.parse(body)).toMatchObject({ reasoning: { effort: 'max' }, input: expect.arrayContaining([
      item, expect.objectContaining({ type: 'function_call', call_id: 'call_search' }),
      expect.objectContaining({ type: 'function_call_output', call_id: 'call_search' }),
    ]) })
    expect(body).toContain('prior result')
    expect(body).not.toContain('old receipt')
    expect(() => prepareNativeContext(state, system, 3, false, new WeakMap())).toThrow('临时接续信息已丢失')
    state.pending = { id: 'operation', attempts: 0 }
    expect(JSON.stringify(prepareNativeContext(state, system, 3, false, new WeakMap()))).not.toContain('ephemeral')
  })

  it('round-trips tool receipts and provider framing across cloud JSON and keeps private reasoning out', () => {
    const textSignature = JSON.stringify({ v: 1, id: 'msg_final', phase: 'final_answer' })
    const reasoning = JSON.stringify({ type: 'reasoning', id: 'rs_123', encrypted_content: 'opaque', content: [{ text: 'private chain-of-thought' }] })
    const call = reply([{ type: 'thinking', thinking: 'private reasoning', thinkingSignature: reasoning },
      { type: 'toolCall', id: callID, name: 'web_search', arguments: { z: 1, query: 'question', a: 2 } }], 'toolUse')
    const state = checkpoint([user('question'), call, receipt('web_search', '{"results":[{"url":"https://example.com"}]}'),
      reply([{ type: 'text', text: 'answer', textSignature }], 'stop', 4), user('keep the original constraints', 5)])
    const wire = JSON.stringify(buildNativeReplayTurn(state, 0).replay)
    expect(wire).not.toMatch(/private reasoning|chain-of-thought|tempBytes/)
    const restored = restoreNativeReplayTurn(JSON.parse(wire))
    expect(restored.context).toMatchObject({ version: 1 })
    expect(restored.messages).toHaveLength(5)
    const toolCall = (restored.messages?.[1] as AssistantMessage).content[1]
    expect(toolCall).toMatchObject({ type: 'toolCall', id: callID, name: 'web_search' })
    expect(toolCall?.type === 'toolCall' && JSON.stringify(toolCall.arguments)).toBe('{"z":1,"query":"question","a":2}')
    expect(restored.messages?.[2]).toMatchObject({ role: 'toolResult', toolCallId: callID, durationMs: 8 })
    expect(restored.messages?.[3]).toMatchObject({ content: [{ textSignature }] })
    expect(restored.messages?.[4]).toEqual(user('keep the original constraints', 5))
    expect(wire).toContain('opaque')
    expect(buildNativeReplayTurn(checkpoint([user('question'), call]), 0).replay.messages).toBeUndefined()
  })

  it('serializes the same Responses prefix after storage reorders JSON object keys', async () => {
    const model: Model<'openai-responses'> = {
      id: 'gpt-workbench', name: 'Fixture', api: 'openai-responses', provider: 'openai', baseUrl: 'https://gateway.example.test/v1',
      reasoning: true, input: ['text'], contextWindow: 128_000, maxTokens: 8_192, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    }
    const state = checkpoint([user('question'), reply([
      { type: 'thinking', thinking: '', thinkingSignature: '{"type":"reasoning","id":"rs_retained","summary":[],"encrypted_content":"opaque"}' },
      { type: 'toolCall', id: callID, name: 'web_search', arguments: { z: 1, query: 'question', a: { offset: 2, limit: 3 } } },
    ], 'toolUse'), receipt('web_search', '{"results":[{"url":"https://example.com"}]}'), reply([
      { type: 'text', text: 'answer', textSignature: '{"v":1,"id":"msg_final","phase":"final_answer"}' },
    ])])
    const reorderObjects = (_key: string, value: unknown) => value && typeof value === 'object' && !Array.isArray(value)
      ? Object.fromEntries(Object.entries(value).sort(([left], [right]) => left.length - right.length || left.localeCompare(right))) : value
    const stored = JSON.parse(JSON.stringify(buildNativeReplayTurn(state, 0).replay, reorderObjects))
    const restored = restoreNativeReplayTurn(stored).messages
    expect(restored).toBeDefined()
    async function bodyFor(messages: Message[]) {
      let body = ''
      const result = await streamNativeResponses(model, { messages: [system, ...messages, user('please continue', 5)] }, {
        reasoning: 'low', sessionId: firstTurn,
      }, async (_input, init) => {
        body = String(init?.body)
        const response = { type: 'response.completed', response: { id: 'resp_done', status: 'completed', output: [] } }
        return new Response(`data: ${JSON.stringify(response)}\n\n`, { headers: { 'content-type': 'text/event-stream' } })
      }).result()
      expect(result.stopReason, result.errorMessage).toBe('stop')
      return body
    }
    const body = await bodyFor(restored!)
    expect(body).toBe(await bodyFor(state.messages))
    expect(JSON.parse(body)).toMatchObject({
      store: false, prompt_cache_key: firstTurn,
      input: expect.arrayContaining([
        expect.objectContaining({ type: 'function_call', call_id: 'call_search', arguments: '{"z":1,"query":"question","a":{"offset":2,"limit":3}}' }),
        expect.objectContaining({ type: 'function_call_output', call_id: 'call_search' }),
      ]),
    })
  })

  it('keeps only selected final file content eligible for cloud replay', () => {
    const state = checkpoint([user('write a report'), reply([
      { type: 'toolCall', id: callID, name: 'write_text', arguments: { name: 'report.md', text: 'draft bytes' } },
    ], 'toolUse'), receipt('write_text', JSON.stringify({ version_id: fileID })), reply([{ type: 'text', text: 'ready' }])])
    const draft = buildNativeReplayTurn(state, 0)
    expect(JSON.stringify(draft.replay)).not.toContain('draft bytes')
    const turn = completedConversationTurn(state, { promptIndex: 0, ...draft }, [], { revision: 0 })
    expect(turn?.tools).toMatchObject([{ name: '生成文本文件', state: 'done', preview: undefined }])
    expect(JSON.stringify(turn)).not.toContain('report.md')
    state.turnsByMessage![0]!.deliveryVersionIds = [fileID]
    expect(JSON.stringify(buildNativeReplayTurn(state, 0))).toContain('draft bytes')
    state.messages[0] = { role: 'user', content: [{ type: 'image', data: 'image bytes', mimeType: 'image/png' }], timestamp: 1 }
    expect(JSON.stringify(buildNativeReplayTurn(state, 0))).not.toContain('image bytes')

    const readDraft = checkpoint([user('read the original draft'), reply([
      { type: 'toolCall', id: callID, name: 'read_text', arguments: { version_id: fileID } },
    ], 'toolUse'), receipt('read_text', '{"text":"private draft excerpt"}'), reply([{ type: 'text', text: 'done' }])])
    expect(buildNativeReplayTurn(readDraft, 0).replay.messages).toBeUndefined()
    expect(buildNativeReplayTurn(readDraft, 0, new Set([fileID])).replay.messages).toBeDefined()
    readDraft.turnsByMessage![0]!.attachments = [{ versionId: fileID, name: 'attached.txt' }]
    expect(buildNativeReplayTurn(readDraft, 0).replay.messages).toBeDefined()
    const revoked = buildNativeReplayTurn(readDraft, 0, new Set([fileID]), new Set([fileID]))
    expect(revoked.replay.messages).toBeUndefined()
    expect(revoked.privateToolActivityIds).toEqual(['tool-1-0'])
  })

  it('replays matched shared calls within mixed batches and rebases after crossing browsers', async () => {
    const id = (name: string) => `call_${name}|fc_${name}`
    const result = (name: string, tool: string, text: string) =>
      ({ ...receipt(tool, text), toolCallId: id(name) })
    const state = checkpoint([
      user('Read the provided file. Keep the report concise.'),
      reply([{ type: 'toolCall', id: id('before'), name: 'web_search', arguments: { query: 'public source' } }], 'toolUse'),
      result('before', 'web_search', '{"results":[{"url":"https://example.com/public"}]}'),
      reply([
        { type: 'thinking', thinking: '', thinkingSignature: '{"type":"reasoning","id":"rs_private","encrypted_content":"PRIVATE_CIPHER"}' },
        { type: 'text', text: 'PRIVATE_COMMENTARY' },
        { type: 'toolCall', id: id('shared'), name: 'read_text', arguments: { version_id: fileID, unexpected: 'PRIVATE_ARGUMENT' } },
        { type: 'toolCall', id: id('private'), name: 'execute_code', arguments: { code: 'PRIVATE_CODE' } },
        { type: 'toolCall', id: id('missing'), name: 'read_text', arguments: { version_id: fileID } },
      ], 'toolUse'),
      result('private', 'execute_code', 'PRIVATE_RESULT'),
      result('shared', 'read_text', '{"text":"approved excerpt","unexpected":"PRIVATE_RECEIPT_METADATA"}'),
      user('Preserve the original constraint.', 5),
      reply([{ type: 'toolCall', id: id('derived'), name: 'web_search', arguments: { query: 'PRIVATE_DERIVED' } }], 'toolUse', 6),
      result('derived', 'web_search', '{"results":[]}'),
      reply([{ type: 'toolCall', id: id('orphan'), name: 'validate_web_project', arguments: { entry_path: 'PRIVATE_PATH' } }], 'toolUse', 7),
      reply([{ type: 'text', text: 'A partial response', textSignature: 'msg_old' }], 'length', 8),
    ])
    state.turnsByMessage![0]!.attachments = [{ versionId: fileID, name: 'brief.txt' }]
    const projected = buildNativeReplayTurn(state, 0)
    const wire = JSON.stringify(projected.replay)
    expect(wire).not.toMatch(/PRIVATE|call_private|call_missing|call_derived|call_orphan|fc_shared|rs_private|msg_old/)
    const context = restoreNativeReplayTurn(JSON.parse(wire))
    expect(context.projected).toBe(true)
    expect(context.messages?.map(message => message.role)).toEqual(['user', 'assistant', 'toolResult', 'assistant', 'toolResult', 'user', 'assistant'])
    expect(context.messages?.[3]).toMatchObject({ content: [{ name: 'read_text', id: 'call_shared', arguments: { version_id: fileID } }] })
    expect(context.messages?.[4]).toMatchObject({ toolCallId: 'call_shared', content: [{ type: 'text', text: '{"text":"approved excerpt"}' }] })
    expect(context.messages?.[6]).toMatchObject({ stopReason: 'length' })

    const cloud = completedConversationTurn(state, { promptIndex: 0, ...projected }, [], { revision: 0 })!
    expect(JSON.stringify(cloud)).not.toMatch(/PRIVATE/)
    const changes = [{ revision: 1, kind: 'turn' as const, turn: JSON.parse(JSON.stringify(cloud)) }]
    const restored = restoreConversationCheckpoint(changes)!
    expect(restored.contextNeedsRebase).toBe(true)
    const [synced] = syncTurnPresentation(projectCheckpoint(restored).turns, changes)
    expect(synced?.items.filter(item => item.kind === 'tool')).toHaveLength(6)
    expect(synced?.items.find(item => item.kind === 'tool' && item.toolName === 'execute_code')).toMatchObject({ preview: '' })
    const promptIndex = restored.messages.length
    restored.runId = secondTurn
    restored.messages.push(user('Continue from the approved source.', 9))
    restored.turnsByMessage![promptIndex] = { runId: secondTurn }
    const prepared = prepareNativeContext(restored, system, promptIndex)
    expect(prepared.state.unsignedBefore).toMatchObject({ turnId: secondTurn })
    const model: Model<'openai-responses'> = {
      id: 'gpt-workbench', name: 'Fixture', api: 'openai-responses', provider: 'openai', baseUrl: 'https://gateway.example.test/v1',
      reasoning: false, input: ['text'], contextWindow: 128_000, maxTokens: 8_192, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    }
    let body = ''
    await streamNativeResponses(model, { messages: prepared.messages }, {}, async (_input, init) => {
      body = String(init?.body)
      return new Response('data: {"type":"response.completed","response":{"id":"resp_done","status":"completed","output":[]}}\n\n',
        { headers: { 'content-type': 'text/event-stream' } })
    }).result()
    expect(body).not.toMatch(/PRIVATE|fc_shared|call_orphan/)
    const calls = JSON.parse(body).input.filter((entry: { type?: string }) => entry.type?.startsWith('function_'))
    expect(calls.map((entry: { call_id: string }) => entry.call_id)).toEqual(['call_before', 'call_before', 'call_shared', 'call_shared'])
  })

  it('keeps local-only filenames out of the synced file-list preview and replay', () => {
    const list = { files: [
      { version_id: fileID, name: 'shared.txt' },
      { version_id: imageID, name: 'private-draft.png' },
    ] }
    const state = checkpoint([user('list the files'), reply([
      { type: 'toolCall', id: callID, name: 'list_workspace_files', arguments: {} },
    ], 'toolUse'), { ...receipt('list_workspace_files', JSON.stringify(list)), details: list }, reply([{ type: 'text', text: 'done' }])])
    const partial = buildNativeReplayTurn(state, 0, new Set([fileID]))
    const hidden = completedConversationTurn(state, { promptIndex: 0, ...partial }, [], { revision: 0 })
    expect(partial.replay.messages).toBeUndefined()
    expect(hidden?.tools).toMatchObject([{ name: '查看对话文件', state: 'done', preview: undefined }])
    expect(JSON.stringify(hidden)).not.toContain('private-draft.png')

    const shared = buildNativeReplayTurn(state, 0, new Set([fileID, imageID]))
    const visible = completedConversationTurn(state, { promptIndex: 0, ...shared }, [], { revision: 0 })
    expect(shared.replay.messages).toBeDefined()
    expect(visible?.tools?.[0]?.preview).toContain('shared.txt')
  })

  it('keeps project inventory paths and queries local even if the project was empty or its files were delivered', () => {
    const listId = 'call_inventory|fc_inventory'
    const searchId = 'call_search|fc_search'
    const state = checkpoint([user('check project contents'), reply([
      { type: 'toolCall', id: listId, name: 'list_workspace_files', arguments: { path: 'project-private-path' } },
      { type: 'toolCall', id: searchId, name: 'search_text', arguments: { query: 'project-private-query' } },
    ], 'toolUse'), {
      ...receipt('list_workspace_files', JSON.stringify({ scope: 'project', files: [], path: 'project-private-path' })), toolCallId: listId,
    }, {
      ...receipt('search_text', JSON.stringify({ scope: 'project', matches: [], searched_version_ids: [fileID] })), toolCallId: searchId,
    }, reply([{ type: 'text', text: 'Checked the project.' }])])
    const projected = buildNativeReplayTurn(state, 0, new Set([fileID]))
    const synced = completedConversationTurn(state, { promptIndex: 0, ...projected }, [], { revision: 0 })
    expect(projected.privateToolActivityIds).toEqual(['tool-1-0', 'tool-1-1'])
    expect(JSON.stringify(synced)).not.toContain('project-private-')
    expect(JSON.stringify(synced)).toContain('Checked the project.')
  })

  it('keeps a search private if it inspected a local draft even when the draft did not match', () => {
    const found = { matches: [{ name: 'shared.txt', version_id: fileID, line: 1, text: 'text' }],
      searched_version_ids: [fileID, imageID] }
    const state = checkpoint([user('search files'), reply([
      { type: 'toolCall', id: callID, name: 'search_text', arguments: { query: 'private search query' } },
    ], 'toolUse'), { ...receipt('search_text', JSON.stringify(found)), details: found }, reply([{ type: 'text', text: 'done' }])])

    const hidden = buildNativeReplayTurn(state, 0, new Set([fileID]))
    expect(hidden.replay.messages).toBeUndefined()
    const hiddenTurn = completedConversationTurn(state, { promptIndex: 0, ...hidden }, [], { revision: 0 })
    expect(hiddenTurn?.tools).toMatchObject([{ tool_name: 'search_text', preview: undefined }])
    expect(JSON.stringify(hiddenTurn)).not.toMatch(/private search query|shared.txt/)
    const shared = buildNativeReplayTurn(state, 0, new Set([fileID, imageID]))
    expect(shared.replay.messages).toBeDefined()
    const visible = completedConversationTurn(state, { promptIndex: 0, ...shared }, [], { revision: 0 })
    expect(visible?.tools?.[0]?.preview).toContain('shared.txt:1')

    // A stopped workspace-wide search can reveal that other files existed
    // even when every scanned version was already shared.
    state.messages[2] = { ...receipt('search_text', JSON.stringify({ ...found, truncated: true })), details: found }
    expect(buildNativeReplayTurn(state, 0, new Set([fileID, imageID])).privateToolActivityIds).toEqual(['tool-1-0'])
  })

  it('synchronizes a patch activity summary only for shared sources and delivered results', () => {
    const change = { files: [{ name: 'result.html', status: 'updated', version_id: outputID, parent_version_id: fileID }] }
    const state = checkpoint([user('fix file'), reply([
      { type: 'toolCall', id: callID, name: 'apply_patch', arguments: { patch: 'unpublished source context' } },
    ], 'toolUse'), { ...receipt('apply_patch', JSON.stringify(change)), details: change }, reply([{ type: 'text', text: 'done' }])])
    state.turnsByMessage![0]!.deliveryVersionIds = [outputID]

    const hidden = buildNativeReplayTurn(state, 0)
    expect(hidden.privateToolActivityIds).toEqual(['tool-1-0'])
    const hiddenTurn = completedConversationTurn(state, { promptIndex: 0, ...hidden }, [], { revision: 0 })
    expect(JSON.stringify(hiddenTurn)).not.toContain('result.html')
    const shared = buildNativeReplayTurn(state, 0, new Set([fileID]))
    expect(shared.privateToolActivityIds).toEqual([])
    expect(shared.replay.messages).toBeUndefined()
    const visible = completedConversationTurn(state, { promptIndex: 0, ...shared }, [], { revision: 0 })
    expect(visible?.tools?.[0]?.preview).toContain('result.html')
    expect(JSON.stringify(visible)).not.toMatch(/unpublished source context|fileChanges|beforeId|afterId/)
  })

  it('requires a shared version for each nested presentation image reference', () => {
    const state = checkpoint([user('edit the presentation'), reply([
      { type: 'toolCall', id: callID, name: 'edit_pptx', arguments: {
        version_id: fileID, name: 'presentation.pptx', replace_images: [{ slide: 1, shape: 1, image_version_id: imageID }],
      } },
    ], 'toolUse'), receipt('edit_pptx', JSON.stringify({ version_id: outputID })), reply([{ type: 'text', text: 'done' }])])
    state.turnsByMessage![0]!.deliveryVersionIds = [outputID]
    expect(buildNativeReplayTurn(state, 0, new Set([fileID])).replay.messages).toBeUndefined()
    expect(buildNativeReplayTurn(state, 0, new Set([fileID, imageID])).replay.messages).toBeDefined()
  })

  it('compacts only at a whole turn, preserves history and appends to the same resulting prefix', () => {
    const older = 'Original contract requirement. ' + 'older content '.repeat(1_600)
    const firstReply = reply([{ type: 'text', text: 'preliminary agreement' }])
    const toolCall = reply([{ type: 'toolCall', id: callID, name: 'web_search', arguments: { query: 'rules' } }], 'toolUse')
    const secondReply = reply([{ type: 'text', text: 'confirmed rule in source' }])
    const current = user('continue under the original requirement', 8)
    const state = checkpoint([user(older), firstReply, user('lookup rules', 3), toolCall,
      receipt('web_search', '{"results":[{"url":"https://example.com/rules"}]}'), secondReply, current])
    state.runId = thirdTurn
    state.turnsByMessage = { 0: { runId: firstTurn }, 2: { runId: secondTurn }, 6: { runId: thirdTurn } }
    const prepared = prepareNativeContext(state, system, 6)
    expect(prepared.state).toMatchObject({ fromTurnId: secondTurn, unsignedBefore: { turnId: thirdTurn, offset: 1 } })
    expect(prepared.state.summary).toContain('Original contract requirement')
    expect(state.messages[0]).toEqual(user(older))
    expect(prepared.messages.slice(2).map(message => message.role)).toEqual(['user', 'assistant', 'toolResult', 'assistant', 'user'])
    expect(prepared.messages[3]).toMatchObject({ content: [{ id: 'call_search' }] })
    expect(prepared.messages[4]).toMatchObject({ toolCallId: 'call_search' })

    state.context = prepared.state
    state.messages.push(reply([{ type: 'text', text: 'next response' }]), user('follow up', 10))
    const continued = prepareNativeContext(state, system, 6)
    expect(continued.state).toEqual(prepared.state)
    expect(continued.messages.slice(0, prepared.messages.length)).toEqual(prepared.messages)
  })

  it('compacts earlier tool outputs within a long single turn while preserving the latest steps and valid state', () => {
    // 构造单个长轮次（无任何可切分的旧轮），累积超过预算的大段 web_read / execute_code 结果
    const step1Call = { type: 'toolCall' as const, id: 'call_read_1|fc_1', name: 'web_read', arguments: { url: 'https://a.test' } }
    const step1Result = { ...receipt('web_read', 'vendor pricing detail A '.repeat(1_200)), toolCallId: step1Call.id }
    const step2Call = { type: 'toolCall' as const, id: 'call_code_2|fc_2', name: 'execute_code', arguments: { code: 'return 1' } }
    const step2Result = { ...receipt('execute_code', 'script intermediate summary B '.repeat(1_200)), toolCallId: step2Call.id }
    const step3Call = { type: 'toolCall' as const, id: 'call_read_3|fc_3', name: 'web_read', arguments: { url: 'https://c.test' } }
    const step3Result = { ...receipt('web_read', 'latest evidence C '.repeat(80)), toolCallId: step3Call.id }
    const step4Call = { type: 'toolCall' as const, id: 'call_search_4|fc_4', name: 'web_search', arguments: { query: 'latest' } }
    const step4Result = { ...receipt('web_search', 'fresh search result D'), toolCallId: step4Call.id }

    const state = checkpoint([
      user('对比多家 AI 编程助手定价'),
      reply([step1Call], 'toolUse', 2), step1Result,
      reply([step2Call], 'toolUse', 3), step2Result,
      reply([step3Call], 'toolUse', 4), step3Result,
      reply([step4Call], 'toolUse', 5), step4Result,
    ])
    state.policy.model = { ...state.policy.model, max_input_tokens: 18_000, context_window: 32_000 }

    const prepared = prepareNativeContext(state, system, 0)
    // 不应抛出“本轮内容超过模型上下文预算”
    expect(prepared.state).toEqual({ version: 1 })
    // 较早的 step1 与 step2 已被轮中压缩，且 toolCallId 配对仍完整
    expect(prepared.messages).toContainEqual(expect.objectContaining({
      role: 'toolResult', toolCallId: step1Call.id,
      content: [{ type: 'text', text: expect.stringContaining('已自动压缩以释放上下文') }],
    }))
    expect(prepared.messages).toContainEqual(expect.objectContaining({
      role: 'toolResult', toolCallId: step2Call.id,
      content: [{ type: 'text', text: expect.stringContaining('已自动压缩以释放上下文') }],
    }))
    // 最近 2 步 step3、step4 保持原文不被压缩
    expect(prepared.messages).toContainEqual(expect.objectContaining({
      role: 'toolResult', toolCallId: step3Call.id,
      content: [{ type: 'text', text: expect.stringContaining('latest evidence C') }],
    }))
    expect(prepared.messages).toContainEqual(expect.objectContaining({
      role: 'toolResult', toolCallId: step4Call.id,
      content: [{ type: 'text', text: 'fresh search result D' }],
    }))
    // 原始 checkpoint.messages 不被就地篡改
    expect(state.messages[2]).toBe(step1Result)
  })
})
