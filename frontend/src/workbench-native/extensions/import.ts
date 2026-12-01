import { unzipSync } from 'fflate'
import { boundedText, isSkillResource, record, validateExtensionPath, validateNativePlugin, validateNativeSkill, validateProjectInstructions } from './definitions'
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
    const field = /^(name|description):[ \t]*(.*)$/.exec(lines[index]!)
    if (!field) continue
    const [, key, value] = field
    if (Object.prototype.hasOwnProperty.call(fields, key!)) throw new Error('SKILL.md 的元数据重复。')
    const continuation = []
    while (index + 1 < end && /^[ \t]+\S/.test(lines[index + 1]!)) continuation.push(lines[++index]!.trim())
    fields[key!] = /^[>|][+-]?$/.test(value!)
      ? continuation.join(value!.startsWith('|') ? '\n' : ' ')
      : [parseScalar(value!), ...continuation].join(' ')
  }
  return validateNativeSkill({ ...fields, instructions: lines.slice(end + 1).join('\n').trim(), files: resources })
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

export async function importNativeSkillFiles(files: File[]): Promise<NativePlugin> {
  if (files.length === 1 && files[0]!.name.toLowerCase().endsWith('.zip')) return importNativeSkillArchive(files[0]!)
  const { contents } = await selectedFiles(files, path => path === 'SKILL.md' || isSkillResource(path), 192 * 1024)
  return skillFromFiles(contents)
}

function skillFromFiles(contents: Record<string, string>): NativePlugin {
  const { 'SKILL.md': markdown, ...resources } = contents
  if (markdown === undefined) throw new Error('请选择 SKILL.md 或包含它的技能目录。')
  const skill = parseSkillMarkdown(markdown, resources)
  return validateNativePlugin({ schema: 1, id: skill.name, version: 1, name: skill.name, description: skill.description, skills: [skill], capabilities: [] })
}

async function importNativeSkillArchive(file: File): Promise<NativePlugin> {
  const limit = 192 * 1024
  if (file.size < 22 || file.size > limit) throw new Error('技能压缩包大小无效。')
  const bytes = new Uint8Array(await file.arrayBuffer())
  const trailer = new DataView(bytes.buffer)
  let centralEnd = -1
  for (let offset = bytes.length - 22; offset >= Math.max(0, bytes.length - 65_557); offset--) {
    if (trailer.getUint32(offset, true) === 0x06054b50 && offset + 22 + trailer.getUint16(offset + 20, true) === bytes.length) {
      centralEnd = offset
      break
    }
  }
  if (centralEnd < 0 || trailer.getUint16(centralEnd + 4, true) !== 0 || trailer.getUint16(centralEnd + 6, true) !== 0 ||
      trailer.getUint32(centralEnd + 12, true) + trailer.getUint32(centralEnd + 16, true) !== centralEnd ||
      trailer.getUint16(centralEnd + 8, true) !== trailer.getUint16(centralEnd + 10, true) ||
      trailer.getUint16(centralEnd + 10, true) > 128) throw new Error('技能压缩包格式或文件数量无效。')
  const paths = new Set<string>()
  let expanded = 0
  const entries = unzipSync(bytes, { filter: ({ name, originalSize, size }) => {
    const path = validateExtensionPath(name.endsWith('/') ? name.slice(0, -1) : name)
    if (paths.has(name) || paths.size >= 128 || !Number.isSafeInteger(originalSize) || originalSize < 0 || originalSize > 32_768 ||
        !Number.isSafeInteger(size) || size < 0 || size > bytes.length || (expanded += originalSize) > limit) throw new Error('技能压缩包超过解包限制。')
    paths.add(name)
    return !name.endsWith('/') && (path === 'SKILL.md' || path.endsWith('/SKILL.md') || /(?:^|\/)(?:references|assets)\//.test(path))
  } })
  const roots = Object.keys(entries).filter(path => path === 'SKILL.md' || path.endsWith('/SKILL.md'))
  const markdown = roots[0]
  if (!markdown || roots.length !== 1) throw new Error('技能压缩包应包含一个 SKILL.md。')
  const root = markdown.slice(0, -'SKILL.md'.length)
  const decoder = new TextDecoder('utf-8', { fatal: true })
  const contents: Record<string, string> = Object.create(null)
  expanded = 0
  for (const [path, data] of Object.entries(entries)) {
    expanded += data.length
    if (expanded > limit || data.length > 32_768) throw new Error('技能压缩包超过解包限制。')
    if (!path.startsWith(root)) continue
    const relative = path.slice(root.length)
    if (relative === 'SKILL.md' || isSkillResource(relative)) contents[relative] = decoder.decode(data)
  }
  return skillFromFiles(contents)
}

export async function importNativePlugin(file: File): Promise<NativePlugin> {
  if (!file.name.toLowerCase().endsWith('.json')) throw new Error('请选择 JSON 插件清单。')
  const manifest = record(JSON.parse(await readSelectedText(file, 192 * 1024)))
  if (!Array.isArray(manifest.skills)) throw new Error('插件清单应声明技能。')
  const skills = manifest.skills.map(input => {
    const skill = record(input)
    const resources: Record<string, string> = Object.create(null)
    for (const [key, value] of Object.entries(record(skill.resources ?? {}))) {
      resources[key] = boundedText(value, 8_192, '技能资源', true)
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
