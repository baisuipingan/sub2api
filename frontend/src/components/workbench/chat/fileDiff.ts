import { isWorkbenchHTML } from '@/utils/workbenchHTML'

const maxDiffBytes = 256 * 1024
const maxDiffLines = 4000
const maxDiffCells = 1_000_000
const maxVisibleLines = 600
const contextLines = 3

export interface FileDiffLine {
  kind: 'context' | 'added' | 'removed'
  before?: number
  after?: number
  text: string
  ending?: 'CRLF' | 'CR' | '无换行符'
}

export interface FileDiffResult {
  added: number
  removed: number
  hunks: FileDiffLine[][]
  truncated: boolean
}

export function isFileDiffText(name: string) {
  return /\.(txt|md|json|csv)$/i.test(name) || isWorkbenchHTML(name)
}

export function assertFileDiffSize(file: { bytes: number }) {
  if (file.bytes > maxDiffBytes) throw new Error('差异预览支持 256 KiB 以内的文本版本。')
}

export async function compareFileVersions(before: File | undefined, after: File | undefined): Promise<FileDiffResult> {
  if (before) assertFileDiffSize({ bytes: before.size })
  if (after) assertFileDiffSize({ bytes: after.size })
  const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true })
  const bytes = await Promise.all([before?.arrayBuffer(), after?.arrayBuffer()])
  let previous: string
  let current: string
  try {
    previous = decoder.decode(bytes[0])
    current = decoder.decode(bytes[1])
  } catch {
    throw new Error('差异预览需要两个有效的 UTF-8 文本版本。')
  }
  return buildFileDiff(previous, current)
}

export function buildFileDiff(previous: string, current: string): FileDiffResult {
  if (previous === current) return { added: 0, removed: 0, hunks: [], truncated: false }
  const before = previous.match(/[^\r\n]*(?:\r\n|\r|\n)|[^\r\n]+$/g) ?? []
  const after = current.match(/[^\r\n]*(?:\r\n|\r|\n)|[^\r\n]+$/g) ?? []
  if (before.length > maxDiffLines || after.length > maxDiffLines) throw new Error('差异预览支持 4000 行以内的文本版本。')

  let start = 0
  let oldEnd = before.length
  let newEnd = after.length
  while (start < oldEnd && start < newEnd && before[start] === after[start]) start++
  while (oldEnd > start && newEnd > start && before[oldEnd - 1] === after[newEnd - 1]) {
    oldEnd--
    newEnd--
  }
  const width = newEnd - start + 1
  const cells = (oldEnd - start + 1) * width
  if (cells > maxDiffCells) throw new Error('这一版改动的范围太大，请下载文件后比较。')
  const matches = new Uint16Array(cells)
  const index = (oldLine: number, newLine: number) => (oldLine - start) * width + newLine - start
  for (let oldLine = oldEnd - 1; oldLine >= start; oldLine--) {
    for (let newLine = newEnd - 1; newLine >= start; newLine--) {
      matches[index(oldLine, newLine)] = before[oldLine] === after[newLine]
        ? matches[index(oldLine + 1, newLine + 1)]! + 1
        : Math.max(matches[index(oldLine + 1, newLine)]!, matches[index(oldLine, newLine + 1)]!)
    }
  }

  const result: FileDiffResult = { added: 0, removed: 0, hunks: [], truncated: false }
  const lines: FileDiffLine[] = []
  const windows: { start: number; end: number }[] = []
  function append(kind: FileDiffLine['kind'], raw: string, before?: number, after?: number) {
    if (kind !== 'context') {
      if (kind === 'added') result.added++
      else result.removed++
      const start = Math.max(0, lines.length - contextLines)
      const end = lines.length + 1 + contextLines
      const last = windows.at(-1)
      if (last && start <= last.end) last.end = end
      else windows.push({ start, end })
    }
    const ending = kind === 'context' || raw.endsWith('\n') && !raw.endsWith('\r\n')
      ? undefined : raw.endsWith('\r\n') ? 'CRLF' : raw.endsWith('\r') ? 'CR' : '无换行符'
    lines.push({ kind, before, after, text: raw.replace(/(?:\r\n|\r|\n)$/, ''), ending })
  }

  for (let line = Math.max(0, start - contextLines); line < start; line++) append('context', before[line]!, line + 1, line + 1)
  let oldLine = start
  let newLine = start
  while (oldLine < oldEnd || newLine < newEnd) {
    if (oldLine < oldEnd && newLine < newEnd && before[oldLine] === after[newLine]) {
      append('context', before[oldLine]!, ++oldLine, ++newLine)
    } else if (newLine === newEnd || (oldLine < oldEnd && matches[index(oldLine + 1, newLine)]! >= matches[index(oldLine, newLine + 1)]!)) {
      append('removed', before[oldLine]!, ++oldLine)
    } else {
      append('added', after[newLine]!, undefined, ++newLine)
    }
  }
  for (let context = 0; context < contextLines && oldLine < before.length; context++) {
    append('context', before[oldLine]!, ++oldLine, ++newLine)
  }
  let remaining = maxVisibleLines
  for (const window of windows) {
    const end = Math.min(window.end, lines.length, window.start + remaining)
    if (end > window.start) result.hunks.push(lines.slice(window.start, end))
    remaining -= end - window.start
    if (end < Math.min(window.end, lines.length)) {
      result.truncated = true
      break
    }
  }
  return result
}
