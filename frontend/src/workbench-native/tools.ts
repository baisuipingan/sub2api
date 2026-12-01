import type { AgentTool, AgentToolResult } from '@earendil-works/pi-agent-core'
import { arr, bool, int, obj, opt, str } from '@earendil-works/pi-schema'
import type { NativeFilePatch, NativeFileVersion, NativeSessionLease } from './workspace'
import { safeFileName, validateNativeFileDelivery } from './workspace/files'
import type { NativeRunInput } from './protocol'
import { BrowserOfficeClient } from './office/client'
import { describeOfficeAction, officeAttachmentIDs, OFFICE_FILE_BYTES } from './office/protocol'
import { browserOfficeTools } from './office/tools'
import { buildApiUrl } from '@/api/url'
import { downloadNativeCloudFile } from './workspace/cloud'
import { remoteDeliveryVersion } from './workspace/deliveries'
import { isWorkbenchHTML, workbenchHTMLMime } from '@/utils/workbenchHTML'
import { applyTextPatch, parseTextPatch } from './textPatch'
import { readTextLines, searchTextLines, type TextSearchMatch } from './textRead'
import { combineNativeSignals } from './abort'

type ToolResult = AgentToolResult<Record<string, unknown>>
type WorkbenchFetch = (path: string, init: RequestInit) => Promise<Response>
const maxTextFileBytes = 8 * 1024 * 1024
const maxSearchFiles = 32
const maxTextOperationBytes = 24 * 1024 * 1024

export function toolValue(value: Record<string, unknown>): ToolResult {
  return { content: [{ type: 'text', text: JSON.stringify(value).slice(0, 24_000) }], details: value }
}

function assistantOperation(runId: string, toolCallId: string) {
  return `${runId}:${toolCallId}`
}

type RemoteOperationKind = 'search' | 'read'
interface RemoteOperationIdentity { id: string; kind: RemoteOperationKind }

async function externalID(lease: NativeSessionLease, operation: string, kind: RemoteOperationKind) {
  const existing = await lease.getRemoteRequest<unknown>(operation)
  if (typeof existing === 'string') return existing
  if (existing && typeof existing === 'object' && typeof (existing as RemoteOperationIdentity).id === 'string') {
    return (existing as RemoteOperationIdentity).id
  }
  const id = crypto.randomUUID()
  await lease.saveRemoteRequest(operation, { id, kind } satisfies RemoteOperationIdentity)
  return id
}

export function localTools(
  lease: NativeSessionLease, input: NativeRunInput, runId: string, activeFileIds: string[],
  office: BrowserOfficeClient, request: WorkbenchFetch,
  deliverFiles?: (versionIds: string[]) => Promise<void>,
  retainedDeliveryIds?: () => readonly string[],
  onSearchReceiptUnavailable?: (message: string) => void,
): AgentTool[] {
  const allowedFile = async (id: string, signal?: AbortSignal) => {
    const remote = (await lease.listConversationFiles()).find(file => file.version_id === id)
    if (remote?.state === 'revoked') throw new Error('此文件已从工作台删除。')
    if (activeFileIds.includes(id)) return lease.readFile(id)
    if (!remote) throw new Error('这个文件未添加到当前会话。')
    const version = remoteDeliveryVersion(remote)
    const access = await request(buildApiUrl(`/workbench/chat/resources/${encodeURIComponent(remote.cloud_version_id!)}/access`), { signal })
    if (!access.ok) throw new Error(`无法打开云端文件（${access.status}）。`)
    const grant = await access.json() as { data?: { url?: string } }
    if (!grant.data?.url) throw new Error('云端文件下载地址有误。')
    const downloaded = await downloadNativeCloudFile({
      versionId: remote.cloud_version_id!, name: version.name, mime: version.mime, bytes: version.bytes, sha256: version.sha256,
    }, grant.data.url, signal)
    await lease.hydrateRemoteFile(version, downloaded)
    if (!activeFileIds.includes(id)) activeFileIds.push(id)
    return downloaded
  }
  // A flat document workspace can retain several historical versions. Path
  // lookups resolve the current document, and version IDs can still read history.
  async function textWorkspace() {
    const local = await lease.listFiles()
    const cloud = await lease.listConversationFiles()
    const hidden = new Set(await lease.listHiddenFileIds())
    const revoked = new Set(cloud.filter(file => file.state === 'revoked').map(file => file.version_id))
    const cloudToLocalIds = new Map(cloud.flatMap(file => file.cloud_version_id ? [[file.cloud_version_id, file.version_id] as const] : []))
    const files = new Map(cloud.filter(file => file.state !== 'revoked').map(file => [file.version_id, {
      id: file.version_id, name: file.name, mime: file.mime, bytes: file.bytes,
      parent: file.parent_local_version_id ?? (file.parent_version_id ? cloudToLocalIds.get(file.parent_version_id) : undefined),
      canRead: file.state === 'synced',
    }]))
    for (const file of local) {
      if (revoked.has(file.id) || (file.cloud && revoked.has(file.cloud.versionId))) continue
      const remote = files.get(file.id)
      files.set(file.id, { id: file.id, name: file.name, mime: file.mime, bytes: file.bytes,
        parent: file.parentVersionId ?? remote?.parent, canRead: true })
    }
    const visible = [...files.values()].filter(file => !hidden.has(file.id))
    const previousIds = new Set<string>()
    for (const file of visible) {
      for (let id = file.parent; id && !previousIds.has(id); id = files.get(id)?.parent) previousIds.add(id)
    }
    const current = visible.filter(file => !previousIds.has(file.id))
    return { files, visible, current, cloud }
  }
  const openText = async (id: string, signal?: AbortSignal) => {
    if ((await lease.listHiddenFileIds()).includes(id)) throw new Error('此文件已从当前工作区移除。')
    const file = await allowedFile(id, signal)
    if (!isTextFile(file.name) || file.size > maxTextFileBytes) {
      throw new Error('请选择 8 MiB 以内的 TXT、Markdown、CSV、JSON 或 HTML 文件。')
    }
    return file
  }
  const listSchema = obj({})
  const readSchema = obj({
    version_id: str(),
    offset: opt(int({ minimum: 0, description: 'Zero-based character offset for long lines. Omit when reading by line number.' })),
    start_line: opt(int({ minimum: 1, description: 'First line, inclusive. Omit this and end_line to read from the start.' })),
    end_line: opt(int({ minimum: 1, description: 'Last line, inclusive. Omit to let the tool bound the result.' })),
  })
  const writeSchema = obj({ name: str(), text: str() })
  const searchSchema = obj({ query: str({ minLength: 1, maxLength: 200 }), version_id: opt(str()),
    case_sensitive: opt(bool()), context_lines: opt(int({ minimum: 0, maximum: 5 })), max_matches: opt(int({ minimum: 1, maximum: 50 })) })
  const patchSchema = obj({ patch: str({ minLength: 1, maxLength: 200_000 }), version_ids: opt(arr(str(), { maxItems: 32 })) })
  const listFiles: AgentTool<typeof listSchema> = {
    name: 'list_workspace_files', label: '查看对话文件', description: 'List current workspace files and their exact names and version IDs. Older versions are marked historical.',
    parameters: listSchema, replay: 'safe',
    async execute() {
      const { current, visible } = await textWorkspace()
      const currentIds = new Set(current.map(file => file.id))
      const files = [...current, ...visible.filter(file => !currentIds.has(file.id))].map(file => ({
        version_id: file.id, name: file.name, mime: file.mime, bytes: file.bytes ?? 0,
        availability: activeFileIds.includes(file.id) ? 'local' : file.canRead ? 'cloud' : 'unavailable',
        ...(currentIds.has(file.id) ? {} : { historical: true }),
      }))
      let count = 0
      let length = 0
      for (const file of files) {
        length += JSON.stringify(file).length + 1
        if (length > 23_000) break
        count++
      }
      return toolValue({ files: files.slice(0, count), ...(count < visible.length ? { truncated: true } : {}) })
    },
  }
  const readText: AgentTool<typeof readSchema> = {
    name: 'read_text', label: '读取文件', description: 'Read specific 1-based inclusive lines using start_line/end_line, or read by zero-based offset when a long line requires it. Use the exact version_id from search_text or list_workspace_files.',
    parameters: readSchema, replay: 'safe',
    async execute(_id, args, signal) {
      const lineRange = args.start_line !== undefined || args.end_line !== undefined
      // Zero is the default character offset. Accept it alongside a line range
      // when the model explicitly supplies defaults for optional parameters.
      if (lineRange && args.offset) throw new Error('行号和非零字符偏移请二选一。')
      const file = await openText(args.version_id, signal)
      const text = await file.text()
      signal?.throwIfAborted()
      if (lineRange) return toolValue({ ...boundedTextRead(readTextLines(text, args.start_line ?? 1, args.end_line)) })
      const offset = args.offset ?? 0
      const end = boundedTextEnd(text, offset, Math.min(offset + 8_000, text.length))
      return toolValue({ text: text.slice(offset, end), ...(end < text.length ? { next_offset: end } : {}) })
    },
  }
  const searchText: AgentTool<typeof searchSchema> = {
    name: 'search_text', label: '搜索文件', description: 'Search current text workspace files for a fixed string, like rg -n -F. Returns file names, version IDs, line and column numbers, offsets and short excerpts. Specify version_id to search just that version.',
    parameters: searchSchema, replay: 'safe',
    async execute(_id, args, signal) {
      const { current, visible } = await textWorkspace()
      const candidates = (args.version_id ? visible.filter(file => file.id === args.version_id) : current).filter(file => isTextFile(file.name))
      if (args.version_id && !candidates.length) throw new Error('请选择当前会话中的可用文本文件。')
      const maxMatches = args.max_matches ?? 20
      const matches: Array<TextSearchMatch & { version_id: string; name: string }> = []
      const searchedVersionIds: string[] = []
      let skippedFiles = 0
      let scannedBytes = 0
      let truncated = candidates.length > maxSearchFiles
      // Validate the literal even when the workspace has no text files.
      const options = { caseSensitive: args.case_sensitive, contextLines: args.context_lines }
      searchTextLines('', args.query, options)
      for (const candidate of candidates.slice(0, maxSearchFiles)) {
        signal?.throwIfAborted()
        if (matches.length >= maxMatches) { truncated = true; break }
        searchedVersionIds.push(candidate.id)
        if (!candidate.canRead || (candidate.bytes ?? 0) > maxTextFileBytes || scannedBytes + (candidate.bytes ?? 0) > maxTextOperationBytes) {
          skippedFiles++
          continue
        }
        try {
          const file = await openText(candidate.id, signal)
          scannedBytes += file.size
          if (scannedBytes > maxTextOperationBytes) { skippedFiles++; truncated = true; break }
          const found = searchTextLines(await file.text(), args.query, { ...options, maxMatches: maxMatches - matches.length })
          signal?.throwIfAborted()
          matches.push(...found.matches.map(match => ({ ...match, version_id: candidate.id, name: candidate.name })))
          truncated ||= found.truncated
        } catch (error) {
          signal?.throwIfAborted()
          if (args.version_id) throw error
          skippedFiles++
        }
      }
      const result = { matches, searched_version_ids: searchedVersionIds, skipped_files: skippedFiles, truncated }
      while (JSON.stringify(result).length > 23_000) { matches.pop(); result.truncated = true }
      return toolValue(result)
    },
  }
  const applyPatch: AgentTool<typeof patchSchema> = {
    name: 'apply_patch', label: '应用文件补丁',
    description: `Apply a Codex-format patch to current conversation text files. Input is the raw patch, starting with *** Begin Patch and ending with *** End Patch. Use *** Add File: name with + lines for new files. For *** Update File: name use @@ followed by context lines prefixed with a space, - for old lines, and + for new lines. Optionally put *** Move to: new-name immediately below the update header to rename a file. *** Delete File: name removes it from the editable workspace; previously delivered files remain available. Use exact file names from the file list. Pass version_ids for exact base versions when available. One patch can edit multiple files, and any conflict rejects the full patch. Re-read the changed lines with the returned version IDs before delivering the final versions.`,
    parameters: patchSchema, executionMode: 'sequential', replay: 'safe',
    async execute(id, args, signal) {
      const operation = assistantOperation(runId, id)
      const cached = await lease.getReceipt<ToolResult>(operation)
      if (cached) {
        const files = cached.details.files as PatchReceiptFile[]
        for (const file of files) if (file.version_id && !activeFileIds.includes(file.version_id)) activeFileIds.push(file.version_id)
        return cached
      }
      const patch = parseTextPatch(args.patch)
      const { current, files, cloud } = await textWorkspace()
      const selected = new Set(args.version_ids)
      const used = new Set<string>()
      const claimedNames = new Set<string>()
      const staged: NativeFilePatch[] = []
      const receipts: PatchReceiptFile[] = []
      let totalBytes = 0
      for (const change of patch) {
        signal?.throwIfAborted()
        const source = patchFileName(change.path)
        const target = change.kind === 'update' && change.movePath ? patchFileName(change.movePath) : source
        const names = new Set([source, target])
        if ([...names].some(name => claimedNames.has(name))) throw new Error(`请将「${source}」的修改放在同一个操作中。`)
        for (const name of names) claimedNames.add(name)
        if (change.kind === 'add' || target !== source) {
          if (current.some(file => file.name === target)) throw new Error(`「${target}」已经存在，请使用修改操作或换一个文件名。`)
        }
        let content: string
        let parent: NativeFileVersion | undefined
        if (change.kind === 'add') {
          content = change.text
        } else {
          const candidates = current.filter(file => file.name === source && (!selected.size || selected.has(file.id)))
          if (candidates.length !== 1) throw new Error(`无法唯一定位「${source}」的当前版本，请先列出工作区文件并指定 version_ids。`)
          const base = candidates[0]!
          used.add(base.id)
          if (totalBytes + (base.bytes ?? 0) > maxTextOperationBytes) throw new Error('补丁涉及的文件总量超过 24 MiB，请拆分操作。')
          const file = await openText(base.id, signal)
          totalBytes += file.size
          if (totalBytes > maxTextOperationBytes) throw new Error('补丁涉及的文件总量超过 24 MiB，请拆分操作。')
          parent = (await lease.listFiles()).find(file => file.id === base.id)
          if (!parent) throw new Error('找不到当前工作区的文件版本。')
          if (change.kind === 'delete') {
            const ancestry = [base.id]
            for (const version of ancestry) {
              const previous = files.get(version)?.parent
              if (previous && !ancestry.includes(previous)) ancestry.push(previous)
            }
            const retained = new Set([...cloud.map(file => file.version_id), ...(retainedDeliveryIds?.() ?? [])])
            staged.push({ kind: 'delete', parent, hiddenVersionIds: ancestry, retainedVersionIds: ancestry.filter(id => retained.has(id)) })
            receipts.push({ name: source, status: 'deleted', parent_version_id: parent.id })
            continue
          }
          const bytes = await file.arrayBuffer()
          let original: string
          try { original = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes) }
          catch { throw new Error(`「${source}」不是有效的 UTF-8 文本。`) }
          content = applyTextPatch(original, change)
          if (content === original && target === source) throw new Error(`「${source}」的补丁没有改变文件内容。`)
        }
        const blob = new Blob([content], { type: isWorkbenchHTML(target) ? workbenchHTMLMime : 'text/plain' })
        if (blob.size > maxTextFileBytes) throw new Error(`「${target}」修改后的大小超过 8 MiB。`)
        totalBytes += blob.size
        if (totalBytes > maxTextOperationBytes) throw new Error('补丁涉及的文件总量超过 24 MiB，请拆分操作。')
        staged.push({ kind: 'write', name: target, blob, parent })
        receipts.push({ name: target, status: !parent ? 'added' : target === source ? 'updated' : 'moved',
          parent_version_id: parent?.id, previous_name: target !== source ? source : undefined })
      }
      if ([...selected].some(version => !used.has(version))) throw new Error('补丁包含未匹配的基础版本，请重新读取文件后再试。')
      const result = await lease.commitFilePatch(staged, operation, versions => {
        const details = { files: receipts.map((file, index) => {
          const version = versions[index]
          return version ? { ...file, version_id: version.id, bytes: version.bytes } : file
        }) }
        return { details, content: [{ type: 'text' as const, text: JSON.stringify(details) }] }
      }, signal)
      for (const file of result.details.files as PatchReceiptFile[]) if (file.version_id) activeFileIds.push(file.version_id)
      return result
    },
  }
  const writeText: AgentTool<typeof writeSchema> = {
    name: 'write_text', label: '生成文件',
    description: 'Create a new TXT, Markdown, CSV, JSON, or HTML artifact from complete text. For edits, use search_text, read_text and apply_patch. For a self-contained Snake HTML add an application/json script with id hahacode-playable and {"version":1,"engine":"snake"} to enable in-workbench play. Keep the standalone HTML functional when downloaded.',
    parameters: writeSchema, executionMode: 'sequential', replay: 'safe',
    async execute(id, args, signal) {
      const operation = assistantOperation(runId, id)
      const cached = await lease.getReceipt<ToolResult>(operation)
      if (cached) return cached
      const name = safeFileName(args.name)
      if (!isTextFile(name) || args.text.length > 200_000) throw new Error('生成文件的类型或大小不受支持。')
      if ((await textWorkspace()).current.some(file => file.name === name)) throw new Error(`「${name}」已存在，请用 apply_patch 修改或使用新的文件名。`)
      signal?.throwIfAborted()
      const version = await lease.commitFile({
        name, blob: new Blob([args.text], { type: isWorkbenchHTML(name) ? workbenchHTMLMime : 'text/plain' }), source: 'generated',
        operation: { id: operation, receipt: v => toolValue({ version_id: v.id, name: v.name, bytes: v.bytes }) },
      })
      activeFileIds.push(version.id)
      return toolValue({ version_id: version.id, name: version.name, bytes: version.bytes })
    },
  }
  const tools: AgentTool[] = [listFiles, searchText, readText, applyPatch, writeText]
  if (deliverFiles) {
    const parameters = obj({ version_ids: arr(str(), { minItems: 1, maxItems: 16 }) })
    const deliver: AgentTool<typeof parameters> = {
      name: 'deliver_files', label: '交付最终文件',
      description: 'Choose the finished file versions to deliver with your final answer. Pass the exact version IDs returned by workspace tools. Leave drafts and intermediate files in the workspace.',
      parameters, executionMode: 'sequential', replay: 'safe',
      async execute(_id, args, signal) {
        signal?.throwIfAborted()
        const byID = new Map((await lease.listFiles()).map(file => [file.id, file]))
        const revoked = new Set((await lease.listConversationFiles()).filter(file => file.state === 'revoked').map(file => file.version_id))
        const hidden = new Set(await lease.listHiddenFileIds())
        const files = []
        for (const id of new Set(args.version_ids)) {
          const file = byID.get(id)
          if (!file || !activeFileIds.includes(id) || hidden.has(id) || revoked.has(id) || (file.cloud && revoked.has(file.cloud.versionId))) {
            throw new Error('请选择已添加到当前会话的可用文件版本。')
          }
          if (!file.cloud) await validateNativeFileDelivery(await lease.readFile(file.id))
          signal?.throwIfAborted()
          files.push({ version_id: file.id, name: file.name })
        }
        const ids = files.map(file => file.version_id)
        await deliverFiles(ids)
        return toolValue({ delivered_version_ids: ids, files })
      },
    }
    tools.push(deliver)
  }
  if (input.policy.webSearch) {
    const schema = obj({ query: str() })
    const search: AgentTool<typeof schema> = {
      name: 'web_search', label: '联网搜索', description: 'Search public online sources and return titles, links and snippets.',
      parameters: schema, replay: 'safe', executionMode: 'sequential',
      async execute(toolCallId, args, signal) {
        const operation = assistantOperation(runId, toolCallId)
        const cached = await lease.getReceipt<ToolResult>(operation)
        if (cached) return cached
        const existing = await lease.getRemoteRequest(operation)
        try {
          const result = await searchPublicWeb(request, args.query, await externalID(lease, operation, 'search'),
            input.policy.searchPrice, signal, existing !== undefined)
          await lease.saveReceipt(operation, result)
          return result
        } catch (error) {
          if (error instanceof SearchReceiptUnavailable) onSearchReceiptUnavailable?.(error.message)
          throw error
        }
      },
    }
    tools.push(search)
    const readSchema = obj({ url: str() })
    const readPage: AgentTool<typeof readSchema> = {
      name: 'web_read', label: '读取网页', description: "Read one public web page using the site's restricted read-only service. It does not execute page scripts.",
      parameters: readSchema, replay: 'safe',
      async execute(toolCallId, args, signal) {
        const operation = assistantOperation(runId, toolCallId)
        const cached = await lease.getReceipt<ToolResult>(operation)
        if (cached) return cached
        const result = await readPublicPage(request, args.url, await externalID(lease, operation, 'read'), signal)
        await lease.saveReceipt(operation, result)
        return result
      },
    }
    tools.push(readPage)
  }
  if (input.policy.office) {
    for (const tool of browserOfficeTools) {
      const action = describeOfficeAction(tool.name)
      tools.push({
        ...tool, label: tool.name, replay: 'safe',
        executionMode: 'sequential',
        async execute(id, raw, signal) {
          const args = raw as Record<string, unknown>
          const operation = assistantOperation(runId, id)
          const cached = await lease.getReceipt<ToolResult>(operation)
          if (cached) {
            const version = cached.details.version_id
            if (typeof version === 'string' && !activeFileIds.includes(version)) activeFileIds.push(version)
            return cached
          }
          const sourceId = action.source && typeof args.version_id === 'string' ? args.version_id : undefined
          const source = sourceId ? await allowedFile(sourceId, signal) : undefined
          const attachmentVersions = officeAttachmentIDs({ action: tool.name, args })
          const attachmentFiles = await Promise.all(attachmentVersions.map(id => allowedFile(id, signal)))
          const totalBytes = (source?.size ?? 0) + attachmentFiles.reduce((total, file) => total + file.size, 0)
          if (totalBytes > OFFICE_FILE_BYTES) throw new Error('单次办公操作最多处理 24 MiB 文件，请拆分后再试。')
          const attachments = Object.fromEntries(await Promise.all(attachmentVersions.map(async (version, index) => {
            const file = attachmentFiles[index]
            return [version, { name: file.name, bytes: await file.arrayBuffer() }] as const
          })))
          const { status, summary, file } = await office.run({
            action: tool.name, args, attachments,
            source: source && { name: source.name, bytes: await source.arrayBuffer() },
          }, signal)
          if (!file) {
            const result = { ...toolValue({ status, ...summary }), isError: status === 'failed' }
            await lease.saveReceipt(operation, result)
            return result
          }
          const parent = tool.name.startsWith('edit_') ? (await lease.listFiles()).find(version => version.id === sourceId) : undefined
          const value = (version: { id: string; name: string; bytes: number }) =>
            toolValue({ ...summary, status, version_id: version.id, name: version.name, bytes: version.bytes })
          signal?.throwIfAborted()
          const version = await lease.commitFile({
            name: file.name,
            blob: new Blob([file.bytes], { type: officeMime(file.name) }),
            resourceId: parent?.resourceId, parentVersionId: parent?.id,
            source: 'generated', operation: { id: operation, receipt: value },
          })
          activeFileIds.push(version.id)
          return value(version)
        },
      })
    }
  }
  return tools
}

function isTextFile(name: string) {
  return /\.(txt|md|csv|json)$/i.test(name) || isWorkbenchHTML(name)
}

interface PatchReceiptFile {
  name: string
  status: 'added' | 'updated' | 'moved' | 'deleted'
  version_id?: string
  parent_version_id?: string
  previous_name?: string
  bytes?: number
}

function patchFileName(path: string) {
  const name = path.startsWith('./') ? path.slice(2) : path
  if (name.includes(':') || safeFileName(name) !== name || !isTextFile(name)) throw new Error('补丁需要使用当前工作区中的有效文本文件名。')
  return name
}

function boundedTextEnd(text: string, start: number, end: number) {
  // JSON escaping can make model-visible output larger than the source text.
  while (JSON.stringify(text.slice(start, end)).length > 22_000) end -= Math.ceil((end - start) / 4)
  if (end > start && /[\uD800-\uDBFF]/.test(text.charAt(end - 1)) && /[\uDC00-\uDFFF]/.test(text.charAt(end))) end--
  return end
}

function boundedTextRead(result: ReturnType<typeof readTextLines>) {
  const end = boundedTextEnd(result.text, 0, result.text.length)
  if (end === result.text.length) return result
  const partial = result.text.slice(0, end)
  return { ...result, text: partial, end_line: result.start_line + (partial.match(/\r\n|[\r\n]/g)?.length ?? 0),
    next_line: undefined, next_offset: result.offset + end, truncated: true }
}

function officeMime(name: string) {
  const extension = name.toLowerCase()
  if (extension.endsWith('.docx')) return 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
  if (extension.endsWith('.xlsx')) return 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
  if (extension.endsWith('.pptx')) return 'application/vnd.openxmlformats-officedocument.presentationml.presentation'
  return 'application/zip'
}

interface SearchResult {
  status: string
  results?: { title: string; url: string; snippet: string }[]
  error_code?: string
}

export async function searchPublicWeb(request: WorkbenchFetch, query: string, operationId: string, price?: number, signal?: AbortSignal,
  admitted = false): Promise<ToolResult> {
  const endpoint = buildApiUrl('/workbench/search')
  const receiptPath = `${endpoint}/${operationId}`
  const deadline = AbortSignal.timeout(25_000)
  const operationSignal = signal ? combineNativeSignals([signal, deadline]) : deadline
  const transient = (error: unknown) => error instanceof TypeError || error instanceof SyntaxError ||
    (error instanceof DOMException && (error.name === 'TimeoutError' || error.name === 'NetworkError'))
  let result: SearchResult | undefined
  let replaySubmitted = false
  const submitSameOperation = async () => {
    const timeout = combineNativeSignals([operationSignal, AbortSignal.timeout(3_000)])
    const reply = await request(endpoint, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, signal: timeout,
      body: JSON.stringify({ query, operation_id: operationId, expected_price_usd: price, limit: 5 }),
    })
    if (!reply.ok && (reply.status === 408 || reply.status === 429 || reply.status >= 500)) {
      await reply.body?.cancel()
      return
    }
    result = await readSearch(reply)
    replaySubmitted = true
  }
  if (!admitted) {
    try { await submitSameOperation() }
    catch (error) {
      signal?.throwIfAborted()
      if (!transient(error)) throw error
    }
  }
  while ((!result || result.status === 'running') && !operationSignal.aborted) {
    if (result) await new Promise(resolve => setTimeout(resolve, 700))
    if (operationSignal.aborted) break
    try {
      const reply = await request(receiptPath, { signal: combineNativeSignals([operationSignal, AbortSignal.timeout(3_000)]) })
      if (reply.status === 404) {
        await reply.body?.cancel()
        if (!replaySubmitted) await submitSameOperation()
        continue
      }
      if (reply.ok || (reply.status !== 408 && reply.status !== 429 && reply.status < 500)) {
        result = await readSearch(reply)
        continue
      }
      await reply.body?.cancel()
    } catch (error) {
      signal?.throwIfAborted()
      if (!transient(error)) throw error
    }
    await new Promise(resolve => setTimeout(resolve, 700))
  }
  signal?.throwIfAborted()
  if (!result || result.status === 'running') throw new SearchReceiptUnavailable()
  if (result.status !== 'succeeded') throw new Error(result.error_code ? `搜索未完成（${result.error_code}）。` : '搜索未完成。')
  return toolValue({ results: result.results ?? [] })
}

class SearchReceiptUnavailable extends Error {
  constructor() {
    super('搜索仍在进行或回执暂不可用。继续任务时会查询原搜索结果。')
  }
}

async function readPublicPage(request: WorkbenchFetch, url: string, operationId: string, signal?: AbortSignal): Promise<ToolResult> {
  const endpoint = buildApiUrl('/workbench/read')
  const headers = { 'Content-Type': 'application/json' }
  const reply = await request(endpoint, {
    method: 'POST', headers, signal,
    body: JSON.stringify({ operation_id: operationId, url }),
  })
  let result = await readPageReceipt(reply)
  for (let attempt = 0; result.status === 'running' && attempt < 30; attempt++) {
    await new Promise(resolve => setTimeout(resolve, 1_000))
    signal?.throwIfAborted()
    result = await readPageReceipt(await request(`${endpoint}/${operationId}`, { signal }))
  }
  if (result.status !== 'succeeded') throw new Error(result.error_code ? `网页读取未完成（${result.error_code}）。` : '网页读取还在进行，请稍后继续。')
  return toolValue({ url: result.url, text: result.text })
}

async function readPageReceipt(response: Response): Promise<{ status: string; url?: string; text?: string; error_code?: string }> {
  const body: { data?: { status: string; url?: string; text?: string; error_code?: string }; message?: string } = await response.json()
  if (!response.ok || !body.data) throw new Error(body.message || `网页读取失败（${response.status}）。`)
  return body.data
}

async function readSearch(response: Response): Promise<SearchResult> {
  const body: { data?: SearchResult; reason?: string } = await response.json()
  if (!response.ok || !body.data) throw new Error(body.reason === 'WORKBENCH_SEARCH_PRICE_CHANGED'
    ? '搜索价格已更新，请刷新工作台后继续。'
    : `搜索服务未完成请求（${response.status}）。`)
  return body.data
}
