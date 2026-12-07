import { combineNativeSignals } from '../abort'
import { validateExtensionPath } from '../extensions/definitions'
import { applyTextPatch, parseTextPatch } from '../textPatch'
import { readTextLines, searchTextLines } from '../textRead'
import type { NativeDirectoryAction, NativeDirectoryApproval, NativeDirectoryGrant } from './directoryProtocol'
import { sha256 } from './files'

type Directory = FileSystemDirectoryHandle & {
  queryPermission(options: { mode: NativeDirectoryGrant['mode'] }): Promise<PermissionState>
  values(): AsyncIterableIterator<FileSystemHandle>
}
type DirectoryPicker = (options: { mode: NativeDirectoryGrant['mode'] }) => Promise<Directory>
type DirectoryFile = FileSystemFileHandle & {
  createWritable(options: { mode: 'exclusive' }): Promise<FileSystemWritableFileStream>
}
interface PatchReceipt { path: string; base: string; patchDigest: string; output: string; committed: boolean }
interface SessionDirectory {
  info: NativeDirectoryGrant
  handle: Directory
  scope: AbortController
  receipts: Map<string, PatchReceipt>
}

const directories = new Map<string, SessionDirectory>()
const deniedNames = new Set(['node_modules', 'secrets', 'credentials', 'id_rsa', 'id_ed25519'])
const maxFileBytes = 1024 * 1024
const maxPatchReceipts = 256
const encoder = new TextEncoder()
const directoryKey = (userId: number, sessionId: string) => `${userId}:${sessionId}`
const projectDirectoryKey = (userId: number, projectId: string) => `${userId}:project:${projectId}`
const directoryPicker = () => (window as Window & { showDirectoryPicker?: DirectoryPicker }).showDirectoryPicker

export const nativeDirectoryAvailable = () => typeof directoryPicker() === 'function'

export function currentNativeDirectory(userId: number, sessionId: string) {
  return directories.get(directoryKey(userId, sessionId))?.info
}

interface MountSource {
  id: string
  directory?: FileSystemDirectoryHandle
  directoryMode?: NativeDirectoryGrant['mode']
  directoryRevision?: string
}

export async function nativeProjectDirectoryPermission(project: MountSource): Promise<PermissionState | undefined> {
  const handle = project.directory as Directory | undefined
  if (!handle || !project.directoryRevision || typeof handle.queryPermission !== 'function') return
  try { return await handle.queryPermission({ mode: project.directoryMode ?? 'read' }) } catch { return 'denied' }
}

export async function prepareNativeProjectDirectory(userId: number, project: MountSource): Promise<NativeDirectoryGrant | undefined> {
  const key = projectDirectoryKey(userId, project.id)
  const current = directories.get(key)
  const handle = project.directory as Directory | undefined
  const mode = project.directoryMode ?? 'read'
  const revision = project.directoryRevision
  if (current && current.info.id !== revision) {
    current.scope.abort()
    directories.delete(key)
  }
  if (!handle || !revision || await nativeProjectDirectoryPermission(project) !== 'granted') return
  const known = directories.get(key)
  if (known?.info.id === revision) return known.info
  const info = { id: revision, name: handle.name, mode }
  directories.set(key, { info, handle, scope: new AbortController(), receipts: new Map() })
  return info
}

export function disconnectNativeDirectory(userId: number, sessionId?: string) {
  const prefix = `${userId}:`
  const known = sessionId ? [directoryKey(userId, sessionId)] : [...directories.keys()].filter(key => key.startsWith(prefix))
  for (const key of known) {
    directories.get(key)?.scope.abort()
    directories.delete(key)
  }
}

export async function chooseNativeDirectory(userId: number, sessionId: string, mode: NativeDirectoryGrant['mode'],
  assertAccount: () => void, signal: AbortSignal): Promise<NativeDirectoryGrant> {
  const picker = directoryPicker()
  if (!picker || !sessionId) throw new Error('当前环境无法授权本机目录。')
  signal.throwIfAborted()
  assertAccount()
  const handle = await picker.call(window, { mode })
  if (await handle.queryPermission({ mode }) !== 'granted') throw new Error('浏览器未授予目录权限。')
  signal.throwIfAborted()
  assertAccount()
  disconnectNativeDirectory(userId, sessionId)
  const info = { id: crypto.randomUUID(), name: handle.name, mode }
  directories.set(directoryKey(userId, sessionId), { info, handle, scope: new AbortController(), receipts: new Map() })
  return info
}

function accessibleName(name: string): boolean {
  return !name.startsWith('.') && !deniedNames.has(name.toLowerCase()) &&
    !/\p{Bidi_Control}/u.test(name) && !/\.(?:pem|key|pfx|p12|kdbx)$/i.test(name)
}

function directoryPath(path: string, allowRoot = false): string[] {
  if (allowRoot && !path) return []
  const parts = validateExtensionPath(path).split('/')
  if (!parts.every(accessibleName)) throw new Error('该相对路径不在工作台的本机文件访问范围内。')
  return parts
}

async function openDirectory(root: Directory, segments: string[], check: () => Promise<void>) {
  let directory = root
  for (const segment of segments) {
    await check()
    directory = await directory.getDirectoryHandle(segment) as Directory
  }
  return directory
}

async function openFile(root: Directory, path: string, check: () => Promise<void>) {
  const components = directoryPath(path)
  const name = components.pop()!
  const directory = await openDirectory(root, components, check)
  await check()
  return directory.getFileHandle(name) as Promise<DirectoryFile>
}

async function readFile(handle: DirectoryFile) {
  const file = await handle.getFile()
  if (file.size > maxFileBytes) throw new Error('本机文本文件不能大于 1 MiB。')
  const bytes = await file.arrayBuffer()
  const text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes)
  if (text.includes('\0')) throw new Error('请选择 UTF-8 文本文件。')
  return { text, bytes }
}

async function listFiles(root: Directory, path: string, check: () => Promise<void>) {
  const directory = await openDirectory(root, directoryPath(path, true), check)
  await check()
  const entries = []
  let scanned = 0
  for await (const item of directory.values()) {
    if (++scanned > 512 || entries.length === 80) break
    if (!accessibleName(item.name)) continue
    const relative = path ? `${path}/${item.name}` : item.name
    try { directoryPath(relative) } catch { continue }
    entries.push({ path: relative, kind: item.kind })
  }
  await check()
  return { entries: entries.sort((left, right) => left.path.localeCompare(right.path)), truncated: scanned > 512 || entries.length === 80 }
}

async function searchFiles(root: Directory, action: Extract<NativeDirectoryAction, { kind: 'search' }>, check: () => Promise<void>) {
  const queue = [{ path: action.path ?? '', depth: 0 }]
  const matches = []
  const maximum = Math.min(20, action.max_matches ?? 12)
  let scanned = 0
  let bytes = 0
  let skipped = 0
  let truncated = false
  while (queue.length && scanned < 32 && bytes < 4 * maxFileBytes && matches.length < maximum) {
    const { path, depth } = queue.shift()!
    const listed = await listFiles(root, path, check)
    truncated ||= listed.truncated
    for (const item of listed.entries) {
      if (item.kind === 'directory') {
        if (depth < 2 && queue.length < 12) queue.push({ path: item.path, depth: depth + 1 })
        else truncated = true
        continue
      }
      if (scanned === 32 || bytes >= 4 * maxFileBytes || matches.length === maximum) { truncated = true; break }
      scanned++
      const handle = await openFile(root, item.path, check)
      const file = await readFile(handle).catch(() => undefined)
      if (!file || bytes + file.bytes.byteLength > 4 * maxFileBytes) { skipped++; continue }
      bytes += file.bytes.byteLength
      const found = searchTextLines(file.text, action.query, { caseSensitive: action.case_sensitive, maxMatches: maximum - matches.length })
      matches.push(...found.matches.map(match => ({ ...match, path: item.path })))
      truncated ||= found.truncated
    }
  }
  await check()
  return { matches, skipped, truncated: truncated || queue.length > 0 }
}

async function readGuidance(root: Directory, path: string, check: () => Promise<void>) {
  const segments = directoryPath(path, true)
  const candidates = ['', ...segments.slice(0, -1).map((_, index) => segments.slice(0, index + 1).join('/'))]
  const instructions = []
  for (const directory of candidates.slice(0, 6)) {
    const source = directory ? `${directory}/AGENTS.md` : 'AGENTS.md'
    try {
      const file = await readFile(await openFile(root, source, check))
      instructions.push({ path: source, text: file.text.slice(0, 2500) })
    } catch (error) {
      if (!(error instanceof DOMException) || error.name !== 'NotFoundError') throw error
    }
  }
  await check()
  return { instructions }
}

async function patchFile(directory: SessionDirectory, action: Extract<NativeDirectoryAction, { kind: 'patch' }>, operationId: string,
  check: () => Promise<void>, approve: (approval: NativeDirectoryApproval) => Promise<boolean>) {
  const patch = parseTextPatch(action.patch)
  const change = patch[0]
  if (patch.length !== 1 || change?.kind !== 'update' || change.movePath || change.path !== action.path || !/^[a-f0-9]{64}$/.test(action.base_sha256)) {
    throw new Error('本机补丁须修改一个现有文件，并提供与路径匹配的文件版本。')
  }
  const handle = await openFile(directory.handle, action.path, check)
  const hash = async () => sha256((await readFile(handle)).bytes)
  const file = await readFile(handle)
  const base = await sha256(file.bytes)
  const patchDigest = await sha256(encoder.encode(action.patch).buffer)
  const prior = directory.receipts.get(operationId)
  if (prior && (prior.path !== action.path || prior.base !== action.base_sha256 || prior.patchDigest !== patchDigest)) {
    throw new Error('本机修改已绑定其他路径或版本。')
  }
  if (prior && base === prior.output) {
    await check()
    prior.committed = true
    return { path: action.path, sha256: prior.output }
  }
  if (prior?.committed || base !== action.base_sha256) throw new Error('本机文件已发生变化，请重新读取当前版本。')
  const updated = encoder.encode(applyTextPatch(file.text, change))
  if (updated.byteLength > maxFileBytes) throw new Error('修改后文件超过 1 MiB。')
  const output = await sha256(updated.buffer)
  if (base === output) throw new Error('补丁没有改变文件内容。')
  if (!prior && directory.receipts.size >= maxPatchReceipts) throw new Error('此目录的修改记录达到上限，请重新授权目录。')
  await check()
  const allowed = await approve({ id: operationId, directory: directory.info.name, path: action.path, baseSha256: base, patch: action.patch })
  await check()
  if (!allowed) throw new Error('用户拒绝了本机文件修改。')
  const receipt = { path: action.path, base, patchDigest, output, committed: false }
  directory.receipts.set(operationId, receipt)
  if (await hash() !== base) throw new Error('等待确认时文件已发生变化，请重新读取。')
  await check()
  const writer = await handle.createWritable({ mode: 'exclusive' })
  try {
    await check()
    await writer.write(updated)
    const current = await openFile(directory.handle, action.path, check)
    if (!await current.isSameEntry(handle) || await hash() !== base) throw new Error('保存前文件已发生变化，请重新读取。')
    await check()
    await writer.close()
    receipt.committed = true
  } catch (error) {
    await writer.abort().catch(() => {})
    throw error
  }
  if (await hash() !== output) throw new Error('文件已写回，随后内容发生变化，请重新读取。')
  await check()
  return { path: action.path, sha256: output }
}

export async function runNativeDirectoryAction(userId: number, sessionId: string, grantId: string, operationId: string,
  action: NativeDirectoryAction, dependencies: { signal: AbortSignal; assertAccount: () => void;
    projectId?: string; assertMounted?: () => Promise<void>;
    approve: (approval: NativeDirectoryApproval, signal: AbortSignal) => Promise<boolean> }) {
  const key = dependencies.projectId ? projectDirectoryKey(userId, dependencies.projectId) : directoryKey(userId, sessionId)
  const directory = directories.get(key)
  if (!directory || directory.info.id !== grantId) throw new Error('本机目录授权已失效，请重新选择目录。')
  const signal = combineNativeSignals([dependencies.signal, directory.scope.signal])
  const mode = action.kind === 'patch' ? 'readwrite' : 'read'
  const checkScope = () => {
    signal.throwIfAborted()
    dependencies.assertAccount()
  }
  const check = async () => {
    checkScope()
    if ((mode === 'readwrite' && directory.info.mode !== 'readwrite') || await directory.handle.queryPermission({ mode }) !== 'granted') {
      throw new Error('当前目录缺少此次操作所需的浏览器权限。')
    }
    checkScope()
  }
  const checkMount = async () => {
    await check()
    await dependencies.assertMounted?.()
    checkScope()
  }
  await checkMount()
  let result: object
  switch (action.kind) {
    case 'list': result = await listFiles(directory.handle, action.path ?? '', check); break
    case 'search': result = await searchFiles(directory.handle, action, check); break
    case 'guidance': result = await readGuidance(directory.handle, action.path ?? '', check); break
    case 'read': {
      const file = await readFile(await openFile(directory.handle, action.path, check))
      const digest = await sha256(file.bytes)
      result = { path: action.path, sha256: digest, ...readTextLines(file.text, action.start_line ?? 1, action.end_line) }
      break
    }
    case 'patch': return patchFile(directory, action, operationId, checkMount, request => dependencies.approve(request, signal))
  }
  await checkMount()
  return result
}
