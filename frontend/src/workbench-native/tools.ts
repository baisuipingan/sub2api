import type { AgentTool, AgentToolResult } from '@earendil-works/pi-agent-core'
import { arr, int, obj, opt, str } from '@earendil-works/pi-schema'
import type { NativeSessionLease } from './workspace'
import type { NativeRunInput } from './protocol'
import { BrowserOfficeClient } from './office/client'
import { describeOfficeAction, officeAttachmentIDs, OFFICE_FILE_BYTES } from './office/protocol'
import { browserOfficeTools } from './office/tools'
import { buildApiUrl } from '@/api/url'
import { downloadNativeCloudFile } from './workspace/cloud'
import { remoteDeliveryVersion } from './workspace/deliveries'
import { isWorkbenchHTML, workbenchHTMLMime } from '@/utils/workbenchHTML'

type ToolResult = AgentToolResult<Record<string, unknown>>
type WorkbenchFetch = (path: string, init: RequestInit) => Promise<Response>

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
  const listSchema = obj({})
  const readSchema = obj({ version_id: str(), offset: opt(int({ minimum: 0 })) })
  const writeSchema = obj({ name: str(), text: str() })
  const listFiles: AgentTool<typeof listSchema> = {
    name: 'list_workspace_files', label: '查看对话文件', description: 'List files attached to or generated in the current conversation.',
    parameters: listSchema, replay: 'safe',
    async execute() {
      const files = new Map((await lease.listFiles()).map(({ id, name, mime, bytes }) => [id, { version_id: id, name, mime, bytes, availability: 'local' }]))
      for (const file of await lease.listConversationFiles()) {
        if (file.state === 'revoked') {
          files.delete(file.version_id)
          continue
        }
        if (!files.has(file.version_id)) files.set(file.version_id, { version_id: file.version_id, name: file.name, mime: file.mime,
          bytes: file.bytes ?? 0, availability: file.state === 'synced' ? 'cloud' : 'unavailable' })
      }
      return toolValue({ files: [...files.values()] })
    },
  }
  const readText: AgentTool<typeof readSchema> = {
    name: 'read_text', label: '读取文件', description: 'Read one section of a TXT, Markdown, CSV, JSON, or HTML file attached to this conversation.',
    parameters: readSchema, replay: 'safe',
    async execute(_id, args, signal) {
      const file = await allowedFile(args.version_id, signal)
      if (!isTextFile(file.name) || file.size > 8 * 1024 * 1024) {
        throw new Error('请选择 8 MiB 以内的 TXT、Markdown、CSV、JSON 或 HTML 文件。')
      }
      const text = await file.text()
      const offset = args.offset ?? 0
      const end = Math.min(offset + 8_000, text.length)
      return toolValue({ text: text.slice(offset, end), ...(end < text.length ? { next_offset: end } : {}) })
    },
  }
  const writeText: AgentTool<typeof writeSchema> = {
    name: 'write_text', label: '生成文件',
    description: 'Save a new TXT, Markdown, CSV, JSON, or HTML artifact in the current browser workspace. Use .html for a self-contained webpage or interactive demo with inline CSS and JavaScript, then deliver that file. The in-app preview shows markup and styles. The original HTML preserves JavaScript for use after download.',
    parameters: writeSchema, executionMode: 'sequential', replay: 'safe',
    async execute(id, args, signal) {
      const operation = assistantOperation(runId, id)
      const cached = await lease.getReceipt<ToolResult>(operation)
      if (cached) return cached
      if (!isTextFile(args.name) || args.text.length > 200_000) throw new Error('生成文件的类型或大小不受支持。')
      signal?.throwIfAborted()
      const version = await lease.commitFile({
        name: args.name, blob: new Blob([args.text], { type: isWorkbenchHTML(args.name) ? workbenchHTMLMime : 'text/plain' }), source: 'generated',
        operation: { id: operation, receipt: v => toolValue({ version_id: v.id, name: v.name, bytes: v.bytes }) },
      })
      activeFileIds.push(version.id)
      return toolValue({ version_id: version.id, name: version.name, bytes: version.bytes })
    },
  }
  const tools: AgentTool[] = [listFiles, readText, writeText]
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
        const files = [...new Set(args.version_ids)].map(id => {
          const file = byID.get(id)
          if (!file || !activeFileIds.includes(id) || revoked.has(id)) throw new Error('请选择已添加到当前会话的可用文件版本。')
          return { version_id: file.id, name: file.name }
        })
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
      parameters: schema, replay: 'safe',
      async execute(toolCallId, args, signal) {
        const operation = assistantOperation(runId, toolCallId)
        const cached = await lease.getReceipt<ToolResult>(operation)
        if (cached) return cached
        const result = await searchPublicWeb(request, args.query, await externalID(lease, operation, 'search'), input.policy.searchPrice, signal)
        await lease.saveReceipt(operation, result)
        return result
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

async function searchPublicWeb(request: WorkbenchFetch, query: string, operationId: string, price?: number, signal?: AbortSignal): Promise<ToolResult> {
  const endpoint = buildApiUrl('/workbench/search')
  const headers = { 'Content-Type': 'application/json' }
  const reply = await request(endpoint, {
    method: 'POST', headers, signal,
    body: JSON.stringify({ query, operation_id: operationId, expected_price_usd: price, limit: 5 }),
  })
  let result = await readSearch(reply)
  for (let attempt = 0; result.status === 'running' && attempt < 15; attempt++) {
    await new Promise(resolve => setTimeout(resolve, 1_000))
    signal?.throwIfAborted()
    result = await readSearch(await request(`${endpoint}/${operationId}`, { signal }))
  }
  if (result.status !== 'succeeded') throw new Error(result.error_code ? `搜索未完成（${result.error_code}）。` : '搜索还在进行，请稍后继续。')
  return toolValue({ results: result.results ?? [] })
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
