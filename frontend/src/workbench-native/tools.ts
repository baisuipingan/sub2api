import type { AgentTool, AgentToolResult } from '@earendil-works/pi-agent-core'
import { arr, bool, int, lit, obj, opt, str, union } from '@earendil-works/pi-schema'
import type { NativeFilePatch, NativeFileVersion, NativeProjectFileChange, NativeSessionLease } from './workspace'
import { safeFileName, validateNativeFileDelivery } from './workspace/files'
import { normalizeNativeProjectPath } from './workspace/project'
import type { NativeImageProgressEvent, NativeRunInput } from './protocol'
import { buildImageGenToolDescription, executeWorkbenchImageGeneration } from './imageGenTool'
import { BrowserOfficeClient } from './office/client'
import { describeOfficeAction, officeAttachmentIDs, OFFICE_FILE_BYTES } from './office/protocol'
import { browserOfficeTools } from './office/tools'
import { buildApiUrl } from '@/api/url'
import { downloadNativeCloudFile } from './workspace/cloud'
import { remoteDeliveryVersion } from './workspace/deliveries'
import { isWorkbenchHTML, workbenchHTMLMime } from '@/utils/workbenchHTML'
import { isWorkbenchProjectTextFile, isWorkbenchTextFile as isTextFile } from '@/utils/workbenchTextFiles'
import { applyTextPatch, parseTextPatch } from './textPatch'
import { readTextLines, searchTextLines, type TextSearchMatch } from './textRead'
import { combineNativeSignals } from './abort'
import { WorkspaceReadError } from './workspaceReadErrors'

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

// 同一批联网搜索最多同时发出的请求数：既让一批搜索并行，又避免瞬间打满搜索供应商或用户 RPM 限额。
const WEB_SEARCH_CONCURRENCY = 4

// 简易并发闸：超出上限的任务排队，排队期间收到中止信号会立刻退出，不占用名额。
function createConcurrencyGate(limit: number) {
  let active = 0
  const waiting: Array<() => void> = []
  const release = () => {
    const next = waiting.shift()
    if (next) next()
    else active--
  }
  return async function run<T>(signal: AbortSignal | undefined, task: () => Promise<T>): Promise<T> {
    signal?.throwIfAborted()
    if (active < limit) active++
    else {
      await new Promise<void>((resolve, reject) => {
        const slot = () => { signal?.removeEventListener('abort', onAbort); resolve() }
        const onAbort = () => {
          const index = waiting.indexOf(slot)
          if (index >= 0) waiting.splice(index, 1)
          reject(signal?.reason)
        }
        waiting.push(slot)
        signal?.addEventListener('abort', onAbort, { once: true })
      })
    }
    try { return await task() } finally { release() }
  }
}

type RemoteOperationKind = 'search' | 'read' | 'image'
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
  onImageProgress?: (event: NativeImageProgressEvent) => void,
): AgentTool[] {
  const project = Boolean(lease.projectId && lease.listProjectFiles && lease.commitProjectFiles)
  const fileScope = opt(union([lit('project'), lit('conversation')]))
  function isProjectScope(scope?: 'project' | 'conversation') {
    if (scope === 'project' && !project) throw new Error('当前对话未加入项目。')
    return project && scope !== 'conversation'
  }
  const allowedFile = async (id: string, signal?: AbortSignal, projectVersion = false) => {
    const remote = (await lease.listConversationFiles()).find(file => file.version_id === id)
    if (remote?.state === 'revoked') throw new WorkspaceReadError('VERSION_UNAVAILABLE', '此文件已从工作台删除。')
    if (activeFileIds.includes(id) || projectVersion) return lease.readFile(id)
    if (!remote) throw new WorkspaceReadError('VERSION_UNAVAILABLE', '这个文件未添加到当前会话或项目，请重新列出文件。')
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
  async function textWorkspace(projectScope: boolean) {
    if (projectScope) {
      const local = await lease.listProjectFiles?.() ?? []
      const current = local.map(file => ({ id: file.id, name: file.path, mime: file.mime, bytes: file.bytes,
        parent: file.parentVersionId, canRead: true }))
      return { files: new Map(current.map(file => [file.id, file])), visible: current, current, cloud: [], local }
    }
    // Each conversation can retain older versions alongside its current files.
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
    return { files, visible, current, cloud, local }
  }
  const openText = async (id: string, signal?: AbortSignal, listedProjectVersion = false) => {
    const projectVersion = listedProjectVersion || (await lease.listProjectFiles?.())?.some(file => file.id === id) === true
    if (!projectVersion && (await lease.listHiddenFileIds()).includes(id)) throw new WorkspaceReadError('VERSION_UNAVAILABLE', '此文件已从当前工作区移除。')
    const file = await allowedFile(id, signal, projectVersion)
    if (file.size > maxTextFileBytes) throw new WorkspaceReadError('FILE_TOO_LARGE')
    if (!(projectVersion ? isWorkbenchProjectTextFile(file.name) : isTextFile(file.name))) {
      const lower = file.name.toLowerCase()
      const officeHint = lower.endsWith('.docx') ? '该格式不能作为文本读取，请改用 read_docx 读取 Word 文档。'
        : lower.endsWith('.xlsx') ? '该格式不能作为文本读取，请改用 read_xlsx 读取 Excel 工作簿。'
        : lower.endsWith('.pptx') ? '该格式不能作为文本读取，请改用 read_pptx 读取演示文稿。'
        : undefined
      throw new WorkspaceReadError('UNSUPPORTED_TEXT', officeHint)
    }
    return { file, projectVersion }
  }
  const listSchema = obj({ scope: fileScope, path: opt(str({ maxLength: 768 })), offset: opt(int({ minimum: 0 })) })
  const readSchema = obj({
    version_id: str(),
    offset: opt(int({ minimum: 0, description: 'Zero-based character offset for long lines. Omit when reading by line number.' })),
    start_line: opt(int({ minimum: 1, description: 'First line, inclusive. Omit this and end_line to read from the start.' })),
    end_line: opt(int({ minimum: 1, description: 'Last line, inclusive. Omit to let the tool bound the result.' })),
  })
  const batchReadSchema = obj({ files: arr(obj({
    version_id: str({ minLength: 1, maxLength: 128 }),
    start_line: opt(int({ minimum: 1 })), end_line: opt(int({ minimum: 1 })),
  }), { minItems: 1, maxItems: 4 }) })
  const writeSchema = obj({ name: str(), text: str(), scope: fileScope })
  const searchSchema = obj({ query: str({ minLength: 1, maxLength: 200 }), version_id: opt(str()),
    case_sensitive: opt(bool()), context_lines: opt(int({ minimum: 0, maximum: 5 })), max_matches: opt(int({ minimum: 1, maximum: 50 })), scope: fileScope })
  const patchSchema = obj({ patch: str({ minLength: 1, maxLength: 200_000 }), version_ids: opt(arr(str(), { maxItems: 32 })), scope: fileScope })
  const listFiles: AgentTool<typeof listSchema> = {
    name: 'list_workspace_files', label: project ? '查看工作区文件' : '查看对话文件',
    description: project
      ? 'List files with relative paths and exact version IDs. Omit path for the project root, or use a folder prefix. Only pass entries with text_readable=true to read_text. Use next_offset to continue a truncated listing. Set scope to conversation to see attachments, drafts and generated deliverables in this chat.'
      : 'List current conversation files and their exact names and version IDs. Older versions are marked historical. Use next_offset to continue a truncated listing.',
    parameters: listSchema, replay: 'safe',
    async execute(_id, { scope, path, offset = 0 } = {}) {
      const projectScope = isProjectScope(scope)
      const relative = path?.replace(/^\.\//, '').replace(/\/$/, '')
      const prefix = projectScope && relative && relative !== '.' ? normalizeNativeProjectPath(relative) : ''
      const { current, visible } = await textWorkspace(projectScope)
      const currentIds = new Set(current.map(file => file.id))
      const matching = [...current, ...visible.filter(file => !currentIds.has(file.id))]
        .filter(file => !prefix || file.name === prefix || file.name.startsWith(prefix + '/'))
      const files = matching.slice(offset).map(file => ({
        version_id: file.id, name: file.name, mime: file.mime, bytes: file.bytes ?? 0,
        availability: projectScope || activeFileIds.includes(file.id) ? 'local' : file.canRead ? 'cloud' : 'unavailable',
        ...(projectScope && { text_readable: isWorkbenchProjectTextFile(file.name) && (file.bytes ?? 0) <= maxTextFileBytes }),
        ...(currentIds.has(file.id) ? {} : { historical: true }),
      }))
      let count = 0
      let length = 0
      for (const file of files) {
        length += JSON.stringify(file).length + 1
        if (length > 23_000) break
        count++
      }
      return toolValue({ files: files.slice(0, count), ...(projectScope && { scope: 'project', total_files: matching.length }),
        ...(prefix && { path: prefix, path_exists: matching.length > 0 }),
        ...(count < files.length && { truncated: true, next_offset: offset + count }) })
    },
  }
  const readText: AgentTool<typeof readSchema> = {
    name: 'read_text', label: '读取文件', description: 'Read specific 1-based inclusive lines using start_line/end_line, or read by zero-based offset when a long line requires it. Use the exact version_id from search_text or list_workspace_files, and skip entries marked text_readable=false.',
    parameters: readSchema, replay: 'safe',
    async execute(_id, args, signal) {
      const lineRange = args.start_line !== undefined || args.end_line !== undefined
      // Zero is the default character offset. Accept it alongside a line range
      // when the model explicitly supplies defaults for optional parameters.
      try {
        if ((lineRange && args.offset) || (args.end_line !== undefined && args.end_line < (args.start_line ?? 1))) {
          throw new WorkspaceReadError('INVALID_TOOL_ARGUMENTS', '请使用有效的行号范围，或单独使用字符偏移。行号和非零字符偏移请二选一。')
        }
        const { file, projectVersion } = await openText(args.version_id, signal)
        const text = projectVersion ? await readProjectText(file) : await file.text()
        signal?.throwIfAborted()
        if (lineRange) return toolValue({ ...boundedTextRead(readTextLines(text, args.start_line ?? 1, args.end_line)) })
        const offset = args.offset ?? 0
        const end = boundedTextEnd(text, offset, Math.min(offset + 8_000, text.length))
        return toolValue({ text: text.slice(offset, end), ...(end < text.length ? { next_offset: end } : {}) })
      } catch (error) {
        if (!project || !(error instanceof WorkspaceReadError)) throw error
        return failedWorkspaceRead(error)
      }
    },
  }
  const readFiles: AgentTool<typeof batchReadSchema> = {
    name: 'parallel_read_files', label: '并行核对文件',
    description: 'Read up to four short plain-text/code/HTML/Markdown/CSV/JSON excerpts from exact workspace versions in one call. Do NOT pass Office (.docx/.xlsx/.pptx), PDF, or image files (use read_docx, read_xlsx, or read_pptx instead). Each excerpt is at most 40 lines.',
    parameters: batchReadSchema, replay: 'safe', executionMode: 'sequential',
    async execute(id, { files }, signal) {
      if (files.length < 1 || files.length > 4) throw new Error('请选择 1 至 4 个文件片段。')
      const deadline = AbortSignal.timeout(15_000)
      const readSignal = signal ? combineNativeSignals([signal, deadline]) : deadline
      const [conversation, projectFiles] = await Promise.all([textWorkspace(false), lease.listProjectFiles?.()])
      const byId = new Map(conversation.visible.map(file => [file.id, file]))
      const projectIds = new Set(projectFiles?.map(file => file.id))
      for (const file of projectFiles ?? []) byId.set(file.id, { ...file, name: file.path, canRead: true, parent: file.parentVersionId })
      let totalBytes = 0
      for (const { version_id } of files) {
        const candidate = byId.get(version_id)
        if (candidate?.canRead && (projectIds.has(version_id) ? isWorkbenchProjectTextFile(candidate.name) : isTextFile(candidate.name)) && (candidate.bytes ?? 0) <= maxTextFileBytes) {
          totalBytes += candidate.bytes ?? 0
        }
      }
      if (totalBytes > maxTextOperationBytes) throw new Error('本批读取的文件总量超过 24 MiB，请拆分操作。')
      const results = await Promise.all(files.map(async (item, index) => {
        const identity = { id: `${id}:${index}`, version_id: item.version_id }
        try {
          readSignal.throwIfAborted()
          const { file, projectVersion } = await openText(item.version_id, readSignal, projectIds.has(item.version_id))
          const start = item.start_line ?? 1
          const excerpt = readTextLines(projectVersion ? await readProjectText(file) : await file.text(), start, Math.min(start + 39, item.end_line ?? start + 39))
          readSignal.throwIfAborted()
          const end = boundedTextEnd(excerpt.text, 0, Math.min(excerpt.text.length, 2400), 4400)
          const text = excerpt.text.slice(0, end)
          return { ...identity, ...excerpt, name: byId.get(item.version_id)?.name ?? file.name, text, status: 'completed', ...(end < excerpt.text.length && {
            end_line: start + (text.match(/\r\n|[\r\n]/g)?.length ?? 0),
            next_line: undefined,
            next_offset: excerpt.offset + end,
            truncated: true,
          }) }
        } catch (error) {
          readSignal.throwIfAborted()
          return { ...identity, text: error instanceof Error ? error.message.slice(0, 240) : '读取失败', status: 'failed',
            ...(error instanceof WorkspaceReadError && { workspace_error_code: error.code }) }
        }
      }))
      return { ...toolValue({ results }), ...(results.every(result => result.status === 'failed') && { isError: true }) }
    },
  }
  const searchText: AgentTool<typeof searchSchema> = {
    name: 'search_text', label: '搜索文件', description: 'Search current text workspace files for a fixed string, like rg -n -F. Returns paths, version IDs, line and column numbers, offsets and short excerpts. Specify version_id to search just that version. In a project, set scope to conversation to search chat attachments or drafts.',
    parameters: searchSchema, replay: 'safe',
    async execute(_id, args, signal) {
      let projectScope = isProjectScope(args.scope)
      let workspace = await textWorkspace(projectScope)
      if (args.version_id && projectScope && !args.scope && !workspace.visible.some(file => file.id === args.version_id)) {
        projectScope = false
        workspace = await textWorkspace(false)
      }
      const { current, visible } = workspace
      const candidates = (args.version_id ? visible.filter(file => file.id === args.version_id) : current)
        .filter(file => (projectScope ? isWorkbenchProjectTextFile : isTextFile)(file.name))
      if (args.version_id && !candidates.length) {
        const error = new WorkspaceReadError(visible.some(file => file.id === args.version_id) ? 'UNSUPPORTED_TEXT' : 'VERSION_UNAVAILABLE')
        if (project) return failedWorkspaceRead(error)
        throw error
      }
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
          const { file, projectVersion } = await openText(candidate.id, signal, projectScope)
          scannedBytes += file.size
          if (scannedBytes > maxTextOperationBytes) { skippedFiles++; truncated = true; break }
          const found = searchTextLines(projectVersion ? await readProjectText(file) : await file.text(), args.query, { ...options, maxMatches: maxMatches - matches.length })
          signal?.throwIfAborted()
          matches.push(...found.matches.map(match => ({ ...match, version_id: candidate.id, name: candidate.name })))
          truncated ||= found.truncated
        } catch (error) {
          signal?.throwIfAborted()
          if (args.version_id) {
            if (project && error instanceof WorkspaceReadError) return failedWorkspaceRead(error)
            throw error
          }
          skippedFiles++
        }
      }
      const result = { matches, searched_version_ids: searchedVersionIds, skipped_files: skippedFiles, truncated,
        ...(projectScope && { scope: 'project' }) }
      while (JSON.stringify(result).length > 23_000) { matches.pop(); result.truncated = true }
      return toolValue(result)
    },
  }
  const applyPatch: AgentTool<typeof patchSchema> = {
    name: 'apply_patch', label: '应用文件补丁',
    description: `Apply a Codex-format patch to workspace text files. Input is the raw patch, starting with *** Begin Patch and ending with *** End Patch. Use *** Add File: name with + lines for new files. For *** Update File: name use @@ followed by context lines prefixed with a space, - for old lines, and + for new lines. Optionally put *** Move to: new-name immediately below the update header to rename a file. *** Delete File: name removes it from the editable workspace; previously delivered files remain available. Use exact paths from the file list. One patch can edit multiple files, and any conflict rejects the full patch. Re-read the changed lines with the returned version IDs. ${project ? 'Target the project by default. Pass exact base version_ids for all existing project files being edited. Set scope to conversation for chat files and drafts.' : 'Pass version_ids for exact base versions when available.'}`,
    parameters: patchSchema, executionMode: 'sequential', replay: 'safe',
    async execute(id, args, signal) {
      const operation = assistantOperation(runId, id)
      const projectScope = isProjectScope(args.scope)
      const cached = await lease.getReceipt<ToolResult>(operation)
      if (cached) {
        const files = cached.details.files as PatchReceiptFile[]
        if (!projectScope) for (const file of files) if (file.version_id && !activeFileIds.includes(file.version_id)) activeFileIds.push(file.version_id)
        return cached
      }
      const patch = parseTextPatch(args.patch)
      const { current, files, cloud, local } = await textWorkspace(projectScope)
      const fileName = (path: string) => patchFileName(path, projectScope)
      const selected = new Set(args.version_ids)
      const used = new Set<string>()
      const claimedNames = new Set<string>()
      const staged: NativeFilePatch[] = []
      const projectEdits: NativeProjectFileChange[] = []
      const receipts: PatchReceiptFile[] = []
      let totalBytes = 0
      for (const change of patch) {
        signal?.throwIfAborted()
        const source = fileName(change.path)
        const target = change.kind === 'update' && change.movePath ? fileName(change.movePath) : source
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
          const candidates = current.filter(file => file.name === source && ((!projectScope && !selected.size) || selected.has(file.id)))
          if (candidates.length !== 1) throw new Error(`无法唯一定位「${source}」的当前版本，请先列出工作区文件并指定 version_ids。`)
          const base = candidates[0]!
          used.add(base.id)
          if (totalBytes + (base.bytes ?? 0) > maxTextOperationBytes) throw new Error('补丁涉及的文件总量超过 24 MiB，请拆分操作。')
          const { file } = await openText(base.id, signal, projectScope)
          totalBytes += file.size
          if (totalBytes > maxTextOperationBytes) throw new Error('补丁涉及的文件总量超过 24 MiB，请拆分操作。')
          parent = local.find(file => file.id === base.id)
          if (!parent) throw new Error('找不到当前工作区的文件版本。')
          if (change.kind === 'delete') {
            if (projectScope) projectEdits.push({ kind: 'delete', path: source, baseVersionId: parent.id })
            else {
              const ancestry = [base.id]
              for (const version of ancestry) {
                const previous = files.get(version)?.parent
                if (previous && !ancestry.includes(previous)) ancestry.push(previous)
              }
              const retained = new Set([...cloud.map(file => file.version_id), ...(retainedDeliveryIds?.() ?? [])])
              staged.push({ kind: 'delete', parent, hiddenVersionIds: ancestry, retainedVersionIds: ancestry.filter(id => retained.has(id)) })
            }
            receipts.push({ name: source, status: 'deleted', parent_version_id: parent.id })
            continue
          }
          const original = await readProjectText(file)
          content = applyTextPatch(original, change)
          if (content === original && target === source) throw new Error(`「${source}」的补丁没有改变文件内容。`)
        }
        const blob = new Blob([content], { type: isWorkbenchHTML(target) ? workbenchHTMLMime : 'text/plain' })
        if (blob.size > maxTextFileBytes) throw new Error(`「${target}」修改后的大小超过 8 MiB。`)
        totalBytes += blob.size
        if (totalBytes > maxTextOperationBytes) throw new Error('补丁涉及的文件总量超过 24 MiB，请拆分操作。')
        if (projectScope) projectEdits.push({ kind: 'write', path: target, blob, baseVersionId: parent?.id,
          ...(target !== source && { previousPath: source }) })
        else staged.push({ kind: 'write', name: target, blob, parent })
        receipts.push({ name: target, status: !parent ? 'added' : target === source ? 'updated' : 'moved',
          parent_version_id: parent?.id, previous_name: target !== source ? source : undefined })
      }
      if ([...selected].some(version => !used.has(version))) throw new Error('补丁包含未匹配的基础版本，请重新读取文件后再试。')
      const makeReceipt = (versions: readonly (NativeFileVersion | undefined)[]): ToolResult => {
        const details = { files: receipts.map((file, index) => {
          const version = versions[index]
          return version ? { ...file, version_id: version.id, bytes: version.bytes } : file
        }) }
        return { details, content: [{ type: 'text' as const, text: JSON.stringify(details) }] }
      }
      const result = projectScope && lease.commitProjectFiles
        ? await lease.commitProjectFiles(projectEdits, operation, makeReceipt, signal)
        : await lease.commitFilePatch(staged, operation, makeReceipt, signal)
      if (!projectScope) for (const file of result.details.files as PatchReceiptFile[]) if (file.version_id) activeFileIds.push(file.version_id)
      return result
    },
  }
  const writeText: AgentTool<typeof writeSchema> = {
    name: 'write_text', label: '生成文件',
    description: 'Create a new text, HTML, CSS, JavaScript or TypeScript file from complete text. For edits, use search_text, read_text and apply_patch. ' + (project
      ? 'Use a project-relative path to save it to the shared browser project. Use scope conversation for disposable drafts and working files. '
      : '') + 'Make standalone HTML self-contained with inline styles and scripts. Validate the final version before delivery and use test_html_interaction when available to verify its behavior.',
    parameters: writeSchema, executionMode: 'sequential', replay: 'safe',
    async execute(id, args, signal) {
      const operation = assistantOperation(runId, id)
      const cached = await lease.getReceipt<ToolResult>(operation)
      if (cached) return cached
      const projectScope = isProjectScope(args.scope)
      const name = projectScope ? normalizeNativeProjectPath(args.name) : safeFileName(args.name)
      if (!(projectScope ? isWorkbenchProjectTextFile(name) : isTextFile(name)) || args.text.length > 200_000) throw new Error('生成文件的类型或大小不受支持。')
      if ((await textWorkspace(projectScope)).current.some(file => file.name === name)) throw new Error(`「${name}」已存在，请用 apply_patch 修改或使用新的文件名。`)
      signal?.throwIfAborted()
      const blob = new Blob([args.text], { type: isWorkbenchHTML(name) ? workbenchHTMLMime : 'text/plain' })
      if (projectScope && lease.commitProjectFiles) {
        return lease.commitProjectFiles([{ kind: 'write', path: name, blob }], operation, ([version]) => {
          if (!version) throw new Error('工作区未能保存项目文件。')
          return toolValue({ version_id: version.id, name, bytes: version.bytes })
        }, signal)
      }
      const version = await lease.commitFile({
        name, blob, source: 'generated',
        operation: { id: operation, receipt: v => toolValue({ version_id: v.id, name: v.name, bytes: v.bytes }) },
      })
      activeFileIds.push(version.id)
      return toolValue({ version_id: version.id, name: version.name, bytes: version.bytes })
    },
  }
  const tools: AgentTool[] = [listFiles, searchText, readText, readFiles, applyPatch, writeText]
  if (deliverFiles) {
    const parameters = obj({ version_ids: arr(str(), { minItems: 1, maxItems: 16 }) })
    const deliver: AgentTool<typeof parameters> = {
      name: 'deliver_files', label: '交付最终文件',
      description: 'Deliver the exact finished version IDs returned by workspace tools. Delivery checks file format and availability. First read back important content or inspect the generation receipt. Report checks you could not run, and leave drafts in the workspace.',
      parameters, executionMode: 'sequential', replay: 'safe',
      async execute(_id, args, signal) {
        signal?.throwIfAborted()
        const [conversationFiles, projectFiles] = await Promise.all([lease.listFiles(), lease.listProjectFiles?.()])
        const byID = new Map([...conversationFiles, ...(projectFiles ?? [])].map(file => [file.id, file]))
        const projectIds = new Set(projectFiles?.map(file => file.id))
        const revoked = new Set((await lease.listConversationFiles()).filter(file => file.state === 'revoked').map(file => file.version_id))
        const hidden = new Set(await lease.listHiddenFileIds())
        const files = []
        for (const id of new Set(args.version_ids)) {
          const file = byID.get(id)
          if (!file || !(activeFileIds.includes(id) || projectIds.has(id)) || hidden.has(id) || revoked.has(id) || (file.cloud && revoked.has(file.cloud.versionId))) {
            throw new Error('请选择当前工作区的可用文件版本。')
          }
          if (!file.cloud) await validateNativeFileDelivery(await lease.readFile(file.id))
          signal?.throwIfAborted()
          files.push({ version_id: file.id, name: file.name })
        }
        const ids = files.map(file => file.version_id)
        for (const id of ids) if (projectIds.has(id) && !activeFileIds.includes(id)) {
          await lease.attachFile(id)
          activeFileIds.push(id)
        }
        await deliverFiles(ids)
        return toolValue({ delivered_version_ids: ids, files })
      },
    }
    tools.push(deliver)
  }
  if (input.policy.webSearch) {
    const schema = obj({ query: str() })
    const searchGate = createConcurrencyGate(WEB_SEARCH_CONCURRENCY)
    const search: AgentTool<typeof schema> = {
      // 不再声明 sequential：批次里只要有一个 sequential 工具，整批都会被退化成串行。
      // 每次搜索按 toolCallId 派生独立 operation_id，后端幂等预扣，天然可并行。
      name: 'web_search', label: '联网搜索', description: 'Search public online sources and return titles, links and snippets.',
      parameters: schema, replay: 'safe',
      async execute(toolCallId, args, signal) {
        const operation = assistantOperation(runId, toolCallId)
        const cached = await lease.getReceipt<ToolResult>(operation)
        if (cached) return cached
        const existing = await lease.getRemoteRequest(operation)
        try {
          const result = await searchGate(signal, async () => searchPublicWeb(request, args.query,
            await externalID(lease, operation, 'search'), input.policy.searchPrice, signal, existing !== undefined))
          await lease.saveReceipt(operation, result)
          return result
        } catch (error) {
          if (error instanceof SearchReceiptUnavailable) onSearchReceiptUnavailable?.(error.message)
          throw error
        }
      },
    }
    tools.push(search)
  }
  if (input.policy.webSearch && (!input.localOnly || input.policy.webRead)) {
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
  if (input.policy.imageGen?.enabled && input.policy.imageGen.models.length > 0) {
    const imageGenPolicy = input.policy.imageGen
    const maxImagesPerRun = 6
    let generatedImagesInRun = 0
    const modelIds = imageGenPolicy.models.map(item => item.id)
    const anyComplexity = imageGenPolicy.models.some(item => item.supports_complexity)
    const anyGif = imageGenPolicy.models.some(item => item.supports_gif)
    const imageSchema = obj({
      prompt: str({ description: 'Detailed visual prompt in natural language describing subject, composition, lighting, colors, and style.' }),
      model: opt(str({ description: `Optional image model override. Allowed IDs: ${modelIds.join(', ')}. Default: ${imageGenPolicy.defaultModel}.` })),
      size: opt(str({ description: 'Aspect ratio or pixel size: auto, square (1024x1024), landscape (1536x1024), or portrait (1024x1536).' })),
      quality: opt(str({ description: 'Rendering quality: auto, low, medium, high (or xhigh on supported models).' })),
      ...(anyComplexity ? { complexity: opt(str({ description: 'Detail complexity on supported models: low, medium, or high.' })) } : {}),
      output_format: opt(str({
        description: anyGif
          ? 'Output image format: png, webp, jpeg, or gif. MUST pass "gif" AND choose a [gif]-capable model (e.g. gpt-image-2.6-sunburst or gpt-image-2.6-flare) when user asks for an animated image / GIF.'
          : 'Output image format: png, webp, or jpeg.',
      })),
      ...(anyGif ? {
        frame_count: opt(int({ minimum: 2, maximum: 16, description: 'Number of animation frames for output_format="gif" on [gif]-capable models (2-16, default 9).' })),
        frame_duration_ms: opt(int({ minimum: 20, maximum: 2000, description: 'Milliseconds per frame for output_format="gif" on [gif]-capable models (20-2000, default 200).' })),
      } : {}),
      transparent_background: opt(bool({ description: 'Set true for transparent PNG background cutouts, stickers, or overlays.' })),
      reference_version_ids: opt(arr(str(), { maxItems: 5, description: 'Up to 5 workspace/uploaded/generated image version IDs to edit or reference.' })),
      filename: opt(str({ description: 'Target output filename in workspace, e.g. hero-banner.png or animation.gif.' })),
    })
    const imageGenTool: AgentTool<typeof imageSchema> = {
      name: 'generate_image',
      label: '生成图像',
      description: buildImageGenToolDescription(imageGenPolicy),
      parameters: imageSchema,
      replay: 'safe',
      async execute(toolCallId, rawArgs, signal) {
        const operation = assistantOperation(runId, toolCallId)
        const cached = await lease.getReceipt<ToolResult>(operation)
        if (cached) {
          const version = cached.details?.version_id
          if (typeof version === 'string' && !activeFileIds.includes(version)) activeFileIds.push(version)
          return cached
        }
        if (generatedImagesInRun >= maxImagesPerRun) {
          throw new Error(`单轮最多连续生成 ${maxImagesPerRun} 张图像，请先向用户确认后再继续生成。`)
        }
        generatedImagesInRun++
        try {
          return await executeWorkbenchImageGeneration({
            callId: toolCallId,
            turnId: runId,
            operationId: await externalID(lease, operation, 'image'),
            args: rawArgs as {
              prompt: string
              model?: string
              size?: string
              quality?: string
              complexity?: string
              output_format?: string
              frame_count?: number
              frame_duration_ms?: number
              transparent_background?: boolean
              reference_version_ids?: string[]
              filename?: string
            },
            policy: imageGenPolicy,
            lease,
            allowedFile,
            activeFileIds,
            request,
            signal,
            onProgress: onImageProgress,
          })
        } catch (error) {
          generatedImagesInRun = Math.max(0, generatedImagesInRun - 1)
          throw error
        }
      },
    }
    tools.push(imageGenTool)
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

interface PatchReceiptFile {
  name: string
  status: 'added' | 'updated' | 'moved' | 'deleted'
  version_id?: string
  parent_version_id?: string
  previous_name?: string
  bytes?: number
}

function patchFileName(path: string, project: boolean) {
  const name = path.startsWith('./') ? path.slice(2) : path
  if (name.includes(':') || !(project ? isWorkbenchProjectTextFile(name) : isTextFile(name)) ||
      (project ? normalizeNativeProjectPath(name) !== name : safeFileName(name) !== name)) {
    throw new Error('补丁需要使用当前工作区中的有效文本文件路径。')
  }
  return name
}

function failedWorkspaceRead(error: WorkspaceReadError): ToolResult {
  return { content: [{ type: 'text', text: error.message }], details: { workspace_error_code: error.code }, isError: true }
}

async function readProjectText(file: File): Promise<string> {
  const bytes = await file.arrayBuffer()
  try {
    const text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(new Uint8Array(bytes))
    if (text.includes('\0')) throw new Error()
    return text
  } catch {
    throw new WorkspaceReadError('INVALID_UTF8')
  }
}

function boundedTextEnd(text: string, start: number, end: number, maximumJSONLength = 22_000) {
  // JSON escaping can make model-visible output larger than the source text.
  while (JSON.stringify(text.slice(start, end)).length > maximumJSONLength) end -= Math.ceil((end - start) / 4)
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
        // 被限流（408/429/5xx）时没有拿到结果，间隔一下再重试，避免 404→重提交的紧循环
        if (!result) await new Promise(resolve => setTimeout(resolve, 700))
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
  if (result.status !== 'succeeded') throw new Error(searchFailureMessage(result.error_code))
  return toolValue({ results: result.results ?? [] })
}

// 把后端的原因码翻译成人话：同一段文字既显示给用户，也会作为工具结果返回给模型，帮它换思路而不是重复重试。
const searchFailureHints: Record<string, string> = {
  SEARCH_NO_RESULTS: '搜索没有返回结果。请换用更宽泛的自然语言关键词，不要使用 site: 等高级语法或过多引号。',
  SEARCH_TIMEOUT: '搜索供应商响应超时，可以稍后换个关键词重试。',
  SEARCH_PROVIDER_RATE_LIMITED: '搜索供应商限制了请求频率，请稍后再试。',
  SEARCH_PROVIDER_UNAVAILABLE: '搜索供应商暂不可用，请稍后重试。',
  SEARCH_PROVIDER_QUOTA_EXCEEDED: '搜索供应商的额度或计费不可用，请联系管理员。',
  SEARCH_PROVIDER_AUTH_FAILED: '搜索供应商拒绝了认证，请联系管理员检查配置。',
  SEARCH_UPSTREAM_ERROR: '搜索供应商未能完成请求。',
}
const readFailureHints: Record<string, string> = {
  WEB_READ_ACCESS_DENIED: '目标网站拒绝访问。不要重试同一网站的同类链接，改用搜索结果里的其他公开来源。',
  WEB_READ_NOT_FOUND: '网页不存在或已下线。不要猜测链接，只读取搜索结果或用户给出的原始链接。',
  WEB_READ_UNSUPPORTED_CONTENT: '该链接未返回可读取的网页或纯文本（可能是 PDF、图片或下载文件）。',
  WEB_READ_RATE_LIMITED: '目标网站或当前账号的网页读取频率已达上限，请稍后再试。',
  WEB_READ_TIMEOUT: '网页读取超时。',
  WEB_READ_TOO_LARGE: '网页内容超过读取上限。',
  WEB_READ_URL_INVALID: '网页地址无效，请使用完整的 HTTP 或 HTTPS 链接。',
  WEB_READ_UNAVAILABLE: '工作台网页读取暂不可用。',
  WEB_READ_FAILED: '网页无法访问或返回了暂不支持的内容。',
}
function searchFailureMessage(code?: string) {
  if (!code) return '搜索未完成。'
  return `${searchFailureHints[code] ?? '搜索未完成。'}（${code}）`
}
function readFailureMessage(code: string) {
  return `${readFailureHints[code] ?? '网页读取未完成。'}（${code}）`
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
  if (result.status !== 'succeeded') throw new Error(result.error_code ? readFailureMessage(result.error_code) : '网页读取还在进行，请稍后继续。')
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
