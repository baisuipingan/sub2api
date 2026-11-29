import type { Message } from '@earendil-works/pi-ai'
import {
  CHAT_ACTIVE_STATUSES, chatArtifacts, chatText,
  type ChatArtifact, type ChatCitation, type ChatConversation, type ChatConversationPage,
  type ChatHistory, type ChatMessage, type ChatRun,
} from '@/types/workbenchChat'
import type { NativeCheckPoint, NativeRunPolicy } from '../protocol'
import { createNativeCloudFiles, createWorkbenchAccountRequest } from './cloud'
import type { NativeWorkspace } from './index'
import type { NativeLegacyFileIdentity, NativeSession } from './types'

const conversations = '/workbench/chat/conversations'
const legacyUUID = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/

type LegacyArtifact = ChatArtifact & { sha256?: string; parent_version_id?: string }

export interface LegacyImportedFile extends NativeLegacyFileIdentity {
  name: string
  mime: string
  bytes?: number
  sha256?: string
  createdAt?: string
  source: 'upload' | 'generated'
  uses: { runId: string; role: 'input' | 'output' }[]
  localVersionId?: string
}

export interface LegacyImportedTurn {
  sourceRunId: string
  selectedRunId: string
  completedAlternatives: string[]
  citations: ChatCitation[]
}

interface LegacyImportRecord {
  files: LegacyImportedFile[]
  turns: LegacyImportedTurn[]
  importedAt: string
}

export interface LegacyImportResult {
  session: NativeSession
  checkpoint: NativeCheckPoint
  files: LegacyImportedFile[]
  turns: LegacyImportedTurn[]
  reused: boolean
}

export class LegacyMigrationBusyError extends Error {
  constructor() {
    super('旧版会话还有进行中的任务，请在旧版结束后再导入')
    this.name = 'LegacyMigrationBusyError'
  }
}

const time = (value: string) => Date.parse(value) || 0

function compareRuns(a: ChatRun, b: ChatRun) {
  return time(a.created_at) - time(b.created_at) || a.id.localeCompare(b.id)
}

const importedUsage = {
  input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
  cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
}

export function projectLegacyCompletedHistory(history: Pick<ChatHistory, 'messages' | 'runs'>, policy?: NativeRunPolicy): {
  checkpoint: NativeCheckPoint
  files: LegacyImportedFile[]
  turns: LegacyImportedTurn[]
} {
  if (history.runs.some(run => CHAT_ACTIVE_STATUSES.has(run.status))) throw new LegacyMigrationBusyError()

  const byRun = new Map<string, ChatMessage[]>()
  for (const message of [...history.messages].sort((a, b) => a.sequence - b.sequence)) {
    if (message.role !== 'user' && message.role !== 'assistant') continue
    const sequence = byRun.get(message.run_id) ?? []
    sequence.push(message)
    byRun.set(message.run_id, sequence)
  }
  const groups = new Map<string, ChatRun[]>()
  for (const run of [...history.runs].sort(compareRuns)) {
    const root = run.regeneration_of || run.id
    const group = groups.get(root) ?? []
    group.push(run)
    groups.set(root, group)
  }

  const files = new Map<string, LegacyImportedFile>()
  const turns: LegacyImportedTurn[] = []
  const messages: Message[] = []
  let finalRun: ChatRun | undefined

  function addFile(file: LegacyArtifact, runId: string, role: 'input' | 'output') {
    if (!legacyUUID.test(file.version_id) || !legacyUUID.test(file.id) || !file.name) return
    const current = files.get(file.version_id)
    const item: LegacyImportedFile = {
      resourceId: file.id, versionId: file.version_id, parentVersionId: file.parent_version_id || current?.parentVersionId,
      name: file.name, mime: file.mime || current?.mime || '', createdAt: file.created_at || current?.createdAt,
      source: file.source || current?.source || (role === 'input' ? 'upload' : 'generated'),
      bytes: Number.isSafeInteger(file.bytes) && file.bytes > 0 ? file.bytes : current?.bytes,
      sha256: file.sha256 || current?.sha256, uses: current?.uses ?? [],
    }
    if (!item.uses.some(use => use.runId === runId && use.role === role)) item.uses.push({ runId, role })
    files.set(file.version_id, item)
  }

  for (const [sourceRunId, group] of groups) {
    const complete = group.filter(run => run.status === 'completed' && byRun.get(run.id)?.some(message => message.role === 'assistant'))
    const chosen = [...group].reverse().find(run => run.selected)
    const selected = chosen ? complete.find(run => run.id === chosen.id) : complete.find(run => run.id === sourceRunId) || complete[complete.length - 1]
    if (!selected) continue
    const chosenMessages = byRun.get(selected.id) ?? []
    const sourceMessages = byRun.get(sourceRunId) ?? []
    const prompt = sourceMessages.filter(message => message.role === 'user')
    const userMessages = prompt.length ? prompt : chosenMessages.filter(message => message.role === 'user')
    if (!userMessages.length) continue

    for (const user of userMessages) {
      messages.push({ role: 'user', timestamp: time(user.created_at), content: chatText(user.content) })
    }
    for (const user of [...userMessages, ...chosenMessages.filter(message => message.role === 'user')]) {
      for (const file of chatArtifacts(user.content)) addFile(file, selected.id, 'input')
    }

    const citations: ChatCitation[] = []
    for (const answer of chosenMessages.filter(message => message.role === 'assistant')) {
      messages.push({ role: 'assistant', timestamp: time(answer.created_at), content: [{ type: 'text', text: chatText(answer.content) }],
        api: 'openai-responses', provider: 'openai', model: selected.model, stopReason: 'stop', usage: importedUsage })
      if (typeof answer.content !== 'string') citations.push(...(answer.content.citations ?? []))
      if (selected.artifacts === undefined) for (const file of chatArtifacts(answer.content)) addFile(file, selected.id, 'output')
    }
    for (const file of selected.artifacts ?? []) addFile(file, selected.id, 'output')
    turns.push({ sourceRunId, selectedRunId: selected.id, completedAlternatives: complete.filter(run => run.id !== selected.id).map(run => run.id), citations })
    finalRun = selected
  }

  if (!finalRun) throw new Error('这个旧版会话没有可导入的完整对话')
  const checkpoint: NativeCheckPoint = {
    version: 1,
    runId: finalRun.id,
    status: 'completed',
    policy: policy ?? { model: { id: finalRun.model, display_name: '历史对话' }, keyId: 0, reasoning: '', webSearch: false, office: false, maxModelCalls: 24, maxToolCalls: 64 },
    messages,
    modelCalls: 0,
    toolCalls: 0,
  }
  return { checkpoint, files: [...files.values()], turns }
}

export function createLegacyWorkbenchMigration(userId: string | number) {
  const { request, assertAccount } = createWorkbenchAccountRequest(userId)
  const cloud = createNativeCloudFiles(userId)

  async function history(conversationId: string, signal: AbortSignal): Promise<Pick<ChatHistory, 'messages' | 'runs'>> {
    const messages = new Map<string, ChatMessage>()
    const runs = new Map<string, ChatRun>()
    let before: number | undefined
    while (true) {
      const path = `${conversations}/${encodeURIComponent(conversationId)}/messages${before === undefined ? '' : `?before_seq=${before}`}`
      const page = await request<ChatHistory>(path, { signal })
      for (const message of page.messages) if (message.conversation_id === conversationId && !messages.has(message.id)) messages.set(message.id, message)
      for (const run of page.runs) if (run.conversation_id === conversationId && !runs.has(run.id)) runs.set(run.id, run)
      if (!page.has_more) break
      const next = page.next_before
      if (!next || !Number.isSafeInteger(next) || next < 1 || (before !== undefined && next >= before)) throw new Error('旧版历史分页有误')
      before = next
    }
    return { messages: [...messages.values()], runs: [...runs.values()] }
  }

  return {
    list(cursor?: string, signal?: AbortSignal): Promise<ChatConversationPage> {
      const query = new URLSearchParams({ limit: '40' })
      if (cursor) query.set('cursor', cursor)
      return request(`${conversations}?${query}`, { signal })
    },

    async import(workspace: NativeWorkspace, conversation: ChatConversation, policy?: NativeRunPolicy, signal?: AbortSignal): Promise<LegacyImportResult> {
      if (workspace.userId !== String(userId)) throw new Error('旧版会话和本机工作区属于不同账号')
      if (!legacyUUID.test(conversation.id)) throw new Error('旧版会话标识有误')
      assertAccount()
      const source: NativeSession = {
        id: conversation.id, title: conversation.title, createdAt: conversation.created_at, updatedAt: conversation.updated_at,
      }
      const committed = await workspace.importLegacySession<LegacyImportRecord>(source, async lease => {
        const projected = projectLegacyCompletedHistory(await history(conversation.id, lease.signal), policy)
        for (const file of projected.files) {
          assertAccount()
          const local = await lease.attachLegacyFile(file.versionId)
          if (local) {
            if (local.legacy?.resourceId !== file.resourceId || (file.sha256 && local.sha256 !== file.sha256)) {
              throw new Error('旧版文件与本机副本不一致')
            }
            file.localVersionId = local.id
            continue
          }

          let blob: File
          try {
            blob = await cloud.download(file, lease.signal)
          } catch {
            lease.signal.throwIfAborted()
            assertAccount()
            // The legacy file may have been removed or its bucket may exclude browser CORS.
            // Keep its safe, user-scoped identity so the archived thread can still explain the reference.
            continue
          }
          file.localVersionId = (await lease.commitFile({
            name: file.name, blob, source: file.source,
            legacy: { resourceId: file.resourceId, versionId: file.versionId, parentVersionId: file.parentVersionId },
          })).id
        }
        assertAccount()
        projected.checkpoint.activeFileIds = projected.files.flatMap(file => file.localVersionId ? [file.localVersionId] : [])
        return {
          checkpoint: projected.checkpoint,
          record: { files: projected.files, turns: projected.turns, importedAt: new Date().toISOString() },
        }
      }, signal)
      assertAccount()
      const checkpoint = await workspace.loadCheckpoint<NativeCheckPoint>(source.id)
      if (!checkpoint) throw new Error('导入会话的检查点已删除')
      return { session: committed.session, checkpoint, files: committed.record.files, turns: committed.record.turns, reused: committed.reused }
    },
  }
}
