import { unzipSync } from 'fflate'
import { boundedText, isSkillResource, maximumSkillReferenceBytes, record, validateExtensionPath, validateNativePlugin, validateNativeSkill, validateProjectInstructions } from './definitions'
import type { NativePlugin, NativeSkill } from './definitions'

function parseScalar(source: string): string {
  const value = source.trim()
  if (value.startsWith('"')) {
    const parsed: unknown = JSON.parse(value)
    if (typeof parsed !== 'string') throw new Error('SKILL.md 的元数据应为文本。')
    return parsed
  }
  if (value.startsWith("'")) {
    if (!value.endsWith("'") || value.length < 2) throw new Error('SKILL.md 的引号不完整。')
    return value.slice(1, -1).replace(/''/g, "'")
  }
  return value.replace(/\s+#.*$/, '').trimEnd()
}

export function parseSkillMarkdown(markdown: string, resources: Record<string, string> = {}): NativeSkill {
  const source = boundedText(markdown, 32_768, 'SKILL.md').replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n')
  const lines = source.split('\n')
  const end = lines.findIndex((line, index) => index > 0 && line.trimEnd() === '---')
  if (lines[0]?.trimEnd() !== '---' || end < 2) throw new Error('SKILL.md 应包含由 --- 标记的名称和描述。')
  const fields: Record<string, string> = Object.create(null)
  for (let index = 1; index < end; index++) {
    const field = /^(name|description|disable-model-invocation):[ \t]*(.*)$/.exec(lines[index]!)
    if (!field) continue
    const [, key, value] = field
    if (Object.prototype.hasOwnProperty.call(fields, key!)) throw new Error('SKILL.md 的元数据重复。')
    const continuation = []
    while (index + 1 < end && /^[ \t]+\S/.test(lines[index + 1]!)) continuation.push(lines[++index]!.trim())
    fields[key!] = /^[>|][+-]?$/.test(value!)
      ? continuation.join(value!.startsWith('|') ? '\n' : ' ')
      : [parseScalar(value!), ...continuation].join(' ')
  }
  return validateNativeSkill({ ...fields, manualOnly: fields['disable-model-invocation'] === 'true',
    instructions: lines.slice(end + 1).join('\n').trim(), files: resources })
}

async function readSelectedText(file: File, limit: number): Promise<string> {
  if (file.size > limit) throw new Error(`「${file.name}」超过大小限制。`)
  return new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
}

async function selectedFiles(files: File[], accepts: (path: string) => boolean, limit: number) {
  if (!files.length || files.length > 1000) throw new Error('请选择包含指令的文件夹，最多支持 1,000 个文件。')
  const root = files[0]!.webkitRelativePath.split('/')[0] || ''
  const contents: Record<string, string> = Object.create(null)
  let total = 0
  for (const file of files) {
    const path = root ? file.webkitRelativePath.slice(root.length + 1) : file.name
    if (root && !file.webkitRelativePath.startsWith(`${root}/`)) throw new Error('请选择同一个工作区中的文件。')
    if (!accepts(path)) continue
    const key = validateExtensionPath(path)
    if (Object.prototype.hasOwnProperty.call(contents, key)) throw new Error('选择的文件里存在重复路径。')
    if (Object.keys(contents).length >= 120 || total + file.size > limit) throw new Error('导入文件数量或内容超过限制。')
    total += file.size
    contents[key] = await readSelectedText(file, 32_768)
  }
  return { root, contents }
}

const maximumSkillImportBytes = 768 * 1024
const textDecoder = new TextDecoder('utf-8', { fatal: true })

export interface NativeSkillImport {
  skills: NativePlugin[]
  packageName?: string
  hasUnloadedPackageResources?: boolean
}

interface SkillImportSource {
  paths: string[]
  read(path: string): Promise<string>
}

function skillFromMarkdown(markdown: string, resources: Record<string, string>, origin?: NativeSkill['source']): NativePlugin {
  const skill = parseSkillMarkdown(markdown, resources)
  return validateNativePlugin({ schema: 1, id: skill.name, version: 1, name: skill.name, description: skill.description,
    skills: [{ ...skill, ...(origin && { source: origin }) }], capabilities: [] })
}

async function skillFromSource(source: SkillImportSource, path: string, origin?: NativeSkill['source']) {
  const root = path.slice(0, -'SKILL.md'.length)
  const resources: Record<string, string> = Object.create(null)
  for (const entry of source.paths) {
    if (!entry.startsWith(root)) continue
    const relative = entry.slice(root.length)
    if (isSkillResource(relative)) resources[relative] = await source.read(entry)
  }
  return skillFromMarkdown(await source.read(path), resources, origin)
}

function packageSkillPath(raw: unknown) {
  const path = boundedText(raw, 240, 'Pi 包技能路径').replace(/^\.\//, '').replace(/\/$/, '')
  if (/[!*?[\]{}]/.test(path)) throw new Error('当前支持 Pi 包的明确技能路径。请展开路径模式，或单独导入技能文件夹。')
  return validateExtensionPath(path)
}

function containsPath(parent: string, child: string) {
  return parent === child || child.startsWith(parent + '/')
}

async function loadSkillImport(source: SkillImportSource): Promise<NativeSkillImport> {
  const markdowns = source.paths.filter(path => path === 'SKILL.md' || path.endsWith('/SKILL.md'))
  // GitHub source ZIPs add one directory level. Prefer the outermost package
  // with a manifest over package.json files in example or fixture directories.
  const manifests = source.paths.filter(path => (path === 'package.json' || path.endsWith('/package.json')) &&
    !path.split('/').some(part => part === 'node_modules' || part === '.git'))
    .sort((a, b) => a.split('/').length - b.split('/').length)
  const candidates = manifests.filter(path => {
    const root = path.slice(0, -'package.json'.length)
    return markdowns.some(markdown => markdown.startsWith(root))
  })
  const manifestPath = candidates[0]
  if (manifestPath) {
    const root = manifestPath.slice(0, -'package.json'.length)
    const manifest = record(JSON.parse(await source.read(manifestPath)))
    const pi = manifest.pi === undefined ? undefined : record(manifest.pi)
    const paths = pi?.skills ?? ['skills']
    if (pi?.skills !== undefined || markdowns.some(markdown => markdown.startsWith(root + 'skills/'))) {
      if (!Array.isArray(paths) || paths.length > 32) throw new Error('Pi 包技能清单无效。')
      const declared = paths.map(packageSkillPath)
      const packageName = boundedText(manifest.name, 120, 'Pi 包名称')
      const packageVersion = manifest.version === undefined ? undefined : boundedText(manifest.version, 80, 'Pi 包版本')
      const selected = markdowns.filter(markdown => {
        if (!markdown.startsWith(root)) return false
        const relative = markdown.slice(root.length)
        return declared.some(path => containsPath(path, relative))
      })
      if (!selected.length || selected.length > 16) throw new Error('Pi 包须声明 1 至 16 个可导入的 SKILL.md。')
      const skills: NativePlugin[] = []
      for (const path of selected.sort()) {
        skills.push(await skillFromSource(source, path, { packageName, packageVersion, path: path.slice(root.length) }))
      }
      if (new Set(skills.map(skill => skill.id)).size !== skills.length) throw new Error('Pi 包内存在同名技能。')
      return { skills, packageName, hasUnloadedPackageResources: Boolean(pi &&
        ['extensions', 'prompts', 'themes'].some(key => Array.isArray(pi[key]) && pi[key].length)) }
    }
  }
  if (markdowns.length !== 1) throw new Error('请选择一个 SKILL.md、技能文件夹，或包含技能清单的 Pi 包。')
  return { skills: [await skillFromSource(source, markdowns[0]!)] }
}

function recognizedSkillPath(path: string) {
  return path === 'SKILL.md' || path.endsWith('/SKILL.md') || path === 'package.json' || path.endsWith('/package.json') ||
    /(?:^|\/)(?:references|assets)\//i.test(path) && isSkillResource(path.replace(/^.*?(?=(?:references|assets)\/)/i, ''))
}

function skillSource(paths: Iterable<string>, read: (path: string) => Promise<string>): SkillImportSource {
  const selected = [...paths]
  if (selected.length > 512) throw new Error('技能导入包含的资料过多。')
  let bytes = 0
  return { paths: selected, async read(path) {
    const value = await read(path)
    bytes += new TextEncoder().encode(value).length
    if (bytes > maximumSkillImportBytes) throw new Error('导入内容超过大小限制。')
    return value
  } }
}

async function skillSourceFromFiles(files: File[]): Promise<SkillImportSource> {
  if (!files.length || files.length > 1000) throw new Error('请选择包含指令的文件夹，最多支持 1,000 个文件。')
  const root = files[0]!.webkitRelativePath.split('/')[0] || ''
  const selected = new Map<string, File>()
  for (const file of files) {
    if (root && !file.webkitRelativePath.startsWith(root + '/')) throw new Error('请选择同一个文件夹中的文件。')
    const path = root ? file.webkitRelativePath.slice(root.length + 1) : file.name
    if (!recognizedSkillPath(path) || path.split('/').some(part => part === 'node_modules' || part === '.git')) continue
    const key = validateExtensionPath(path)
    if (selected.has(key)) throw new Error('选择的文件里存在重复路径。')
    selected.set(key, file)
  }
  return skillSource(selected.keys(), path => readSelectedText(selected.get(path)!, maximumSkillReferenceBytes))
}

function archiveDirectorySize(bytes: Uint8Array) {
  const trailer = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  for (let offset = bytes.length - 22; offset >= Math.max(0, bytes.length - 65_557); offset--) {
    if (trailer.getUint32(offset, true) !== 0x06054b50 || offset + 22 + trailer.getUint16(offset + 20, true) !== bytes.length) continue
    const entries = trailer.getUint16(offset + 10, true)
    if (trailer.getUint16(offset + 4, true) === 0 && trailer.getUint16(offset + 6, true) === 0 &&
        trailer.getUint32(offset + 12, true) + trailer.getUint32(offset + 16, true) === offset &&
        trailer.getUint16(offset + 8, true) === entries && entries <= 1000) return entries
    break
  }
  throw new Error('技能压缩包格式或文件数量无效。')
}

async function skillSourceFromArchive(file: File): Promise<SkillImportSource> {
  if (file.size < 22 || file.size > 8 * 1024 * 1024) throw new Error('技能压缩包大小无效。')
  const bytes = new Uint8Array(await file.arrayBuffer())
  const entryCount = archiveDirectorySize(bytes)
  const paths = new Set<string>()
  let expanded = 0
  const entries = unzipSync(bytes, { filter: ({ name, originalSize, size }) => {
    const path = validateExtensionPath(name.endsWith('/') ? name.slice(0, -1) : name)
    if (paths.has(name) || paths.size >= entryCount || !Number.isSafeInteger(size) || size < 0 || size > bytes.length) {
      throw new Error('技能压缩包超过解包限制。')
    }
    paths.add(name)
    if (!recognizedSkillPath(path) || name.endsWith('/') ||
        path.split('/').some(part => part === 'node_modules' || part === '.git')) return false
    if (!Number.isSafeInteger(originalSize) || originalSize < 0 || originalSize > maximumSkillReferenceBytes ||
        (expanded += originalSize) > maximumSkillImportBytes) throw new Error('技能压缩包超过解包限制。')
    return true
  } })
  if (paths.size !== entryCount) throw new Error('技能压缩包目录不完整。')
  return skillSource(Object.keys(entries), async path => textDecoder.decode(entries[path]!))
}

export async function importNativeSkillFiles(files: File[]): Promise<NativeSkillImport> {
  const source = files.length === 1 && files[0]!.name.toLowerCase().endsWith('.zip')
    ? await skillSourceFromArchive(files[0]!) : await skillSourceFromFiles(files)
  return loadSkillImport(source)
}

export async function importNativePlugin(file: File): Promise<NativePlugin> {
  if (!file.name.toLowerCase().endsWith('.json')) throw new Error('请选择 JSON 插件清单。')
  const manifest = record(JSON.parse(await readSelectedText(file, 192 * 1024)))
  if (!Array.isArray(manifest.skills)) throw new Error('插件清单应声明技能。')
  const skills = manifest.skills.map(input => {
    const skill = record(input)
    const resources: Record<string, string> = Object.create(null)
    for (const [key, value] of Object.entries(record(skill.resources ?? {}))) {
      resources[key] = boundedText(value, maximumSkillReferenceBytes, '技能资源', true)
    }
    return parseSkillMarkdown(boundedText(skill.markdown, 32_768, 'SKILL.md'), resources)
  })
  return validateNativePlugin({ ...manifest, skills })
}

export async function importProjectGuidance(files: File[]): Promise<{ name: string; instructions: Record<string, string> }> {
  const { root, contents } = await selectedFiles(files, path => /(?:^|\/)AGENTS\.md$/.test(path), 96 * 1024)
  if (!Object.keys(contents).length) throw new Error('工作区中没有 AGENTS.md。')
  return { name: boundedText(root || '工作区', 120, '工作区名称'), instructions: validateProjectInstructions(contents) }
}
