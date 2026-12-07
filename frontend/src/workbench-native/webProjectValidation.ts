import type { AgentTool } from '@earendil-works/pi-agent-core'
import { arr, obj, opt, str } from '@earendil-works/pi-schema'
import wasmUrl from 'esbuild-wasm/esbuild.wasm?url'
import { combineNativeSignals } from './abort'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes, workbenchHTMLMime } from '@/utils/workbenchHTML'
import { safeFileName } from './workspace/files'
import type { NativeFileVersion, NativeSessionLease } from './workspace'

export const webProjectValidationToolName = 'validate_web_project'
export const webProjectBuildToolName = 'build_web_project'
const maxFiles = 16
const maxSourceBytes = 512 * 1024
const maxProjectBytes = 2 * 1024 * 1024
const webProjectEntryExtension = /\.(?:html?|[cm]?[jt]s|[jt]sx|css)$/i
const projectFields = {
  entry_version_id: str({ minLength: 1, maxLength: 128 }),
  entry_path: opt(str({ minLength: 1, maxLength: 240 })),
  files: opt(arr(obj({ version_id: str({ minLength: 1, maxLength: 128 }), path: str({ minLength: 1, maxLength: 240 }) }),
    { maxItems: maxFiles })),
}
const parameters = obj(projectFields)
const buildParameters = obj({ ...projectFields, output_name: str({ minLength: 1, maxLength: 240 }) })

type ProjectSelection = {
  entry_version_id: string
  entry_path?: string
  files?: Array<{ version_id: string; path: string }>
}

export type WebProjectSource = { path: string; bytes: ArrayBuffer }
export interface WebProjectDiagnostic {
  path: string
  line?: number
  column?: number
  level: 'error' | 'warning'
  check: 'structure' | 'build'
  message: string
}
export interface WebProjectReport {
  entry: string
  structure: 'passed' | 'failed' | 'not_applicable'
  build: 'passed' | 'failed' | 'not_applicable'
  runtime: 'not_run'
  files_checked: number
  diagnostics: WebProjectDiagnostic[]
  errors: number
  warnings: number
}

export interface WebProjectBundle {
  report: WebProjectReport
  output?: string
}

type BuildReport = WebProjectReport & Partial<{
  version_id: string
  name: string
  bytes: number
}>

function virtualPath(path: string) {
  if (path.length > 240 || path !== path.trim() || /[%?#:\\]/.test(path) ||
      path.split('/').some(part => !part || part === '.' || part === '..' || [...part].some(character => character.charCodeAt(0) < 32))) {
    throw new Error('请输入工作区相对路径，例如 src/main.ts。')
  }
  return path
}

export function createWebProjectValidationTool(lease: NativeSessionLease): AgentTool<typeof parameters, WebProjectReport> {
  return {
    name: webProjectValidationToolName,
    label: '验证网页项目',
    description: 'Validate an exact HTML, JS, TS, or CSS workspace entry. List only dependency files as version_id and relative virtual path pairs. The entry is specified separately. Use exact versions for local dependencies and assets. Checks HTML structure, compiles static scripts and styles, and returns diagnostics. No browser page runs and no files are written.',
    parameters,
    replay: 'safe',
    executionMode: 'sequential',
    async execute(_id, args, signal) {
      const lifetime = AbortSignal.timeout(30_000)
      const scope = signal ? combineNativeSignals([lifetime, signal]) : lifetime
      const { entry, sources } = await loadProjectSources(lease, args, scope)
      const { report } = await runValidation(entry, sources, scope)
      return projectResult(report)
    },
  }
}

export function createWebProjectBuildTool(
  lease: NativeSessionLease, runId: string, activeFileIds: string[],
): AgentTool<typeof buildParameters, BuildReport> {
  return {
    name: webProjectBuildToolName,
    label: '构建网页项目',
    description: 'Build one self-contained HTML deliverable from an HTML workspace version, one module entry with local JavaScript or TypeScript imports, stylesheets and local media. Use exact workspace versions from this project or conversation. List only dependencies in files with their actual relative paths. Output_name is a new .html file in the conversation. Keep project dependencies entirely local. Compiles without running the page, returns the output version ID when successful. Then use deliver_files with that ID. Source files are preserved.',
    parameters: buildParameters,
    replay: 'safe',
    executionMode: 'sequential',
    async execute(id, args, signal) {
      const operationId = `${runId}:web-project:${id}`
      const name = safeFileName(args.output_name)
      if (!isWorkbenchHTML(name)) throw new Error('请用 .html 文件名作为网页构建成果。')
      const cached = await lease.getReceipt<BuildReport>(operationId)
      if (cached?.version_id) {
        signal?.throwIfAborted()
        if (cached.name !== name || !(await availableProjectSources(lease)).has(cached.version_id)) {
          throw new Error('此构建成果的版本已变更或不在当前会话中。')
        }
        signal?.throwIfAborted()
        if (!activeFileIds.includes(cached.version_id)) activeFileIds.push(cached.version_id)
        return projectResult(cached)
      }
      const scope = combineNativeSignals([lease.signal, AbortSignal.timeout(30_000), ...(signal ? [signal] : [])])
      const { entry, sources } = await loadProjectSources(lease, args, scope, name)
      const { report, output } = await runValidation(entry, sources, scope, true)
      if (report.errors) return projectResult(report)
      if (!output) throw new Error('网页编译未生成文件。')
      const blob = new Blob([output], { type: workbenchHTMLMime })
      if (blob.size > maxWorkbenchHTMLPreviewBytes) throw new Error('构建后的网页超过 2 MiB。请缩小资源后重试。')
      scope.throwIfAborted()
      const receipt = await lease.commitFilePatch([{ kind: 'write', name, blob }], operationId, ([version]) => {
        if (!version) throw new Error('未能保存网页构建成果。')
        return { ...report, version_id: version.id, name: version.name, bytes: version.bytes }
      }, scope)
      if (!activeFileIds.includes(receipt.version_id)) activeFileIds.push(receipt.version_id)
      return projectResult(receipt)
    },
  }
}

function projectResult<Report extends WebProjectReport>(report: Report) {
  return { content: [{ type: 'text' as const, text: JSON.stringify(report) }], details: report, isError: report.errors > 0 }
}

async function loadProjectSources(lease: NativeSessionLease, args: ProjectSelection, signal: AbortSignal, outputName?: string) {
  const dependencies = args.files ?? []
  const available = await availableProjectSources(lease, outputName)
  const entry = available.get(args.entry_version_id)
  if (!entry) throw new Error('请选择位于当前工作区的入口文件版本。')
  const entryPath = virtualPath(args.entry_path ?? entry.path ?? entry.name)
  if (outputName ? !isWorkbenchHTML(entryPath) : !webProjectEntryExtension.test(entryPath)) {
    throw new Error(outputName ? '请选择 HTML 文件作为项目入口。' : '请选择 HTML、JavaScript、TypeScript 或 CSS 入口。')
  }
  const selection = new Map<string, string>([[entryPath, entry.id]])
  for (const item of dependencies) {
    const path = virtualPath(item.path)
    if (selection.has(path) && selection.get(path) !== item.version_id) throw new Error(`项目路径对应多个版本：${path}`)
    selection.set(path, item.version_id)
  }
  if (selection.size > maxFiles) throw new Error(`单次最多处理 ${maxFiles} 个文件版本。`)
  const sources: WebProjectSource[] = []
  let totalBytes = 0
  const limitMessage = '项目范围超过单文件 512 KiB 或合计 2 MiB。'
  for (const [path, versionId] of selection) {
    signal.throwIfAborted()
    const metadata = available.get(versionId)
    if (!metadata) throw new Error(`「${path}」未在当前工作区中。`)
    if (metadata.bytes > maxSourceBytes || totalBytes + metadata.bytes > maxProjectBytes) throw new Error(limitMessage)
    const file = await lease.readFile(metadata.id)
    totalBytes += file.size
    if (file.size > maxSourceBytes || totalBytes > maxProjectBytes) throw new Error(limitMessage)
    sources.push({ path, bytes: await file.arrayBuffer() })
  }
  return { entry: entryPath, sources }
}

async function availableProjectSources(lease: NativeSessionLease, outputName?: string): Promise<Map<string, NativeFileVersion & { path?: string }>> {
  const [localVersions, hidden, cloud, project] = await Promise.all([
    lease.listFiles(), lease.listHiddenFileIds(), lease.listConversationFiles(), lease.listProjectFiles?.(),
  ])
  const hiddenIds = new Set(hidden)
  const revokedIds = new Set(cloud.filter(file => file.state === 'revoked').flatMap(file => [file.version_id, file.cloud_version_id]))
  const available = localVersions.filter(file => !hiddenIds.has(file.id) && !revokedIds.has(file.id) &&
    !revokedIds.has(file.cloud?.versionId ?? ''))
  if (outputName && (available.some(file => file.name === outputName) ||
      cloud.some(file => file.state !== 'revoked' && !hiddenIds.has(file.version_id) && file.name === outputName))) {
    throw new Error(`「${outputName}」已存在，请选择新的构建文件名。`)
  }
  return new Map([...available, ...(project ?? []).filter(file => !revokedIds.has(file.id))].map(file => [file.id, file]))
}

let compilerBytes: ArrayBuffer | undefined

async function loadCompiler(signal: AbortSignal) {
  if (compilerBytes) return compilerBytes.slice(0)
  const response = await fetch(wasmUrl, { credentials: 'omit', redirect: 'error', signal })
  if (!response.ok) throw new Error('无法加载浏览器网页编译器。')
  const bytes = await response.arrayBuffer()
  signal.throwIfAborted()
  compilerBytes = bytes
  return bytes.slice(0)
}

function runValidation(entry: string, sources: WebProjectSource[], signal: AbortSignal, bundle = false): Promise<WebProjectBundle> {
  signal.throwIfAborted()
  const worker = new Worker(new URL('./web-project-validation.worker.ts', import.meta.url), { type: 'module' })
  return new Promise((resolve, reject) => {
    function cleanup() {
      signal.removeEventListener('abort', abort)
      worker.terminate()
    }
    function abort() { cleanup(); reject(signal.reason) }
    signal.addEventListener('abort', abort, { once: true })
    function fail() { cleanup(); reject(new Error('浏览器未能完成网页项目验证。')) }
    worker.onerror = fail
    worker.onmessageerror = fail
    worker.onmessage = ({ data }: MessageEvent<WebProjectBundle | { failed: true } | { load: true }>) => {
      if ('failed' in data) { fail(); return }
      if ('load' in data) {
        void loadCompiler(signal).then(bytes => {
          if (!signal.aborted) worker.postMessage({ bytes }, [bytes])
        }).catch(fail)
        return
      }
      cleanup()
      resolve(data)
    }
    try { worker.postMessage({ entry, sources, bundle }, sources.map(source => source.bytes)) }
    catch { fail() }
  })
}
