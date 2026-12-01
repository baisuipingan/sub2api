const readCharacterLimit = 8_000
const readLineLimit = 200
const matchCharacterLimit = 600

interface TextLine {
  number: number
  start: number
  end: number
  next: number
}

interface TextLineRange {
  start_line: number
  end_line: number
  text: string
}

export interface TextLineRead extends TextLineRange {
  offset: number
  total_lines: number
  next_line?: number
  next_offset?: number
  truncated?: true
}

export interface TextSearchMatch extends TextLineRange {
  line: number
  column: number
  offset: number
  truncated?: true
}

interface TextSearchOptions {
  caseSensitive?: boolean
  contextLines?: number
  maxMatches?: number
}

function* lines(text: string): Generator<TextLine> {
  let start = 0
  let number = 1
  for (const ending of text.matchAll(/\r\n|[\r\n]/g)) {
    const end = ending.index
    const next = end + ending[0].length
    yield { number: number++, start, end, next }
    start = next
  }
  if (start < text.length) yield { number, start, end: text.length, next: text.length }
}

function characterBoundary(text: string, offset: number) {
  const unit = text.charCodeAt(offset)
  const previous = text.charCodeAt(offset - 1)
  return unit >= 0xdc00 && unit <= 0xdfff && previous >= 0xd800 && previous <= 0xdbff ? offset - 1 : offset
}

export function readTextLines(text: string, startLine: number, endLine?: number): TextLineRead {
  if (!Number.isSafeInteger(startLine) || startLine < 1 ||
      (endLine !== undefined && (!Number.isSafeInteger(endLine) || endLine < startLine))) {
    throw new Error('请提供有效的行范围，行号从 1 开始。')
  }
  const limit = Math.min(endLine ?? Infinity, startLine + readLineLimit - 1)
  let readStart = 0
  let readEnd = 0
  let lastLine = startLine - 1
  let total = 0
  let nextOffset: number | undefined
  let limitReached = false
  for (const line of lines(text)) {
    total = line.number
    if (line.number < startLine || line.number > limit || limitReached) continue
    if (line.number === startLine) readStart = line.start
    if (line.end - readStart > readCharacterLimit) {
      if (line.number === startLine) {
        readEnd = characterBoundary(text, readStart + readCharacterLimit)
        lastLine = line.number
        nextOffset = readEnd
      }
      limitReached = true
      continue
    }
    readEnd = line.end
    lastLine = line.number
  }
  const truncated = lastLine < Math.min(endLine ?? total, total) || nextOffset !== undefined
  return {
    start_line: startLine,
    end_line: Math.min(total, lastLine),
    offset: readStart,
    total_lines: total,
    text: text.slice(readStart, readEnd),
    ...(nextOffset !== undefined ? { next_offset: nextOffset } : lastLine < total ? { next_line: lastLine + 1 } : {}),
    ...(truncated ? { truncated: true as const } : {}),
  }
}

export function searchTextLines(text: string, query: string, options: TextSearchOptions = {}): { matches: TextSearchMatch[]; truncated: boolean } {
  if (!query || query.length > 200 || /[\r\n]/.test(query)) throw new Error('请输入 1 至 200 个字符的单行搜索内容。')
  const { caseSensitive = true, contextLines = 0, maxMatches = 20 } = options
  if (!Number.isInteger(contextLines) || contextLines < 0 || contextLines > 5 ||
      !Number.isInteger(maxMatches) || maxMatches < 1 || maxMatches > 50) {
    throw new Error('搜索上下文须为 0 至 5 行，结果数量须为 1 至 50 条。')
  }
  // Escape the entire query to match a fixed string. Unicode case folding
  // keeps offsets in the original text, even where lowercasing changes length.
  const insensitive = caseSensitive ? undefined : new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'iu')
  const matches: TextSearchMatch[] = []
  const preceding: TextLine[] = []
  for (const line of lines(text)) {
    const value = text.slice(line.start, line.end)
    const index = insensitive ? (insensitive.exec(value)?.index ?? -1) : value.indexOf(query)
    if (index >= 0) {
      if (matches.length === maxMatches) return { matches, truncated: true }
      matches.push({ line: line.number, column: index + 1, offset: line.start + index,
        ...matchExcerpt(text, line, index, preceding[0] ?? line, contextLines) })
    }
    if (contextLines) {
      preceding.push(line)
      if (preceding.length > contextLines) preceding.shift()
    }
  }
  return { matches, truncated: false }
}

function matchExcerpt(text: string, line: TextLine, index: number, first: TextLine, contextLines: number): TextLineRange & { truncated?: true } {
  let end = line.end
  let last = line.number
  if (contextLines && line.next < text.length) {
    const endings = /\r\n|[\r\n]/g
    endings.lastIndex = line.next
    let next = line.next
    for (let remaining = contextLines; remaining > 0 && next < text.length; remaining--) {
      const ending = endings.exec(text)
      end = ending?.index ?? text.length
      next = end + (ending?.[0].length ?? 0)
      last++
    }
  }
  if (end - first.start <= matchCharacterLimit) return { start_line: first.number, end_line: last, text: text.slice(first.start, end) }

  // Preserve the hit in minified or very long lines. The absolute offset
  // lets read_text retrieve a larger excerpt around the exact match.
  const excerptStart = characterBoundary(text, line.start + Math.max(0, index - 160))
  const excerptEnd = characterBoundary(text, Math.min(line.end, excerptStart + matchCharacterLimit))
  return { start_line: line.number, end_line: line.number, text: text.slice(excerptStart, excerptEnd), truncated: true }
}
