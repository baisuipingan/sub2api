// The patch format and application order follow Codex apply-patch (Apache-2.0).
// https://github.com/openai/codex/tree/rust-v0.172.0/codex-rs/apply-patch/src

export type TextPatchOperation =
  | { kind: 'add'; path: string; text: string }
  | { kind: 'delete'; path: string }
  | { kind: 'update'; path: string; movePath?: string; hunks: TextPatchHunk[] }

type Update = Extract<TextPatchOperation, { kind: 'update' }>

interface TextPatchHunk {
  context?: string
  lines: { marker: ' ' | '+' | '-'; text: string }[]
  endOfFile?: boolean
}

const maxPatchLength = 200_000
const maxPatchFiles = 32
const maxPatchHunks = 128
const maxSourceLines = 250_000
const beginPatch = '*** Begin Patch'
const endPatch = '*** End Patch'
const fileHeader = /^\*\*\* (Add|Delete|Update) File: (.+)$/
const moveHeader = /^\*\*\* Move to: (.+)$/

export function parseTextPatch(input: string): TextPatchOperation[] {
  if (input.length > maxPatchLength) throw new Error('补丁超过 200,000 个字符，请分批修改。')
  const lines = input.trim().split(/\r?\n/)
  if (lines[0]?.trim() !== beginPatch || lines[lines.length - 1]?.trim() !== endPatch) {
    throw new Error('补丁必须以 *** Begin Patch 开始，以 *** End Patch 结束。')
  }
  const operations: TextPatchOperation[] = []
  let current: TextPatchOperation | undefined
  let additions: string[] = []
  let hunkCount = 0

  function invalid(index: number, message: string): never {
    throw new Error(`补丁第 ${index + 1} 行：${message}`)
  }

  function validateOperation(index: number) {
    if (current?.kind === 'add') {
      current.text = additions.join('')
      additions = []
    }
    if (current?.kind === 'update' && ((!current.movePath && !current.hunks.length) || current.hunks.some(hunk => !hunk.lines.length))) {
      invalid(index, '修改操作缺少补丁内容。')
    }
  }

  for (let index = 1; index < lines.length - 1; index++) {
    const line = lines[index]!
    const header = current?.kind === 'update' ? line.trimEnd() : line.trim()
    const match = fileHeader.exec(header)
    if (match) {
      validateOperation(index)
      if (operations.length >= maxPatchFiles) invalid(index, `单份补丁最多处理 ${maxPatchFiles} 个文件。`)
      const path = match[2]!
      current = match[1] === 'Update' ? { kind: 'update', path, hunks: [] }
        : match[1] === 'Add' ? { kind: 'add', path, text: '' } : { kind: 'delete', path }
      operations.push(current)
      continue
    }
    if (current?.kind === 'add' && line.startsWith('+')) {
      additions.push(line.slice(1) + '\n')
      continue
    }
    if (current?.kind !== 'update') invalid(index, '需要文件操作头，新增文件的内容行以 + 开始。')

    const move = moveHeader.exec(header)
    if (move && !current.movePath && !current.hunks.length) {
      current.movePath = move[1]!
      continue
    }
    let hunk = current.hunks[current.hunks.length - 1]
    const marker = line[0] ?? ' '
    if (header === '@@' || header.startsWith('@@ ') || (!hunk && (marker === ' ' || marker === '+' || marker === '-'))) {
      if (hunk && !hunk.lines.length) invalid(index, '修改区块缺少内容。')
      if (++hunkCount > maxPatchHunks) invalid(index, `单份补丁最多包含 ${maxPatchHunks} 个修改区块。`)
      hunk = { context: header.startsWith('@@ ') ? header.slice(3) : undefined, lines: [] }
      current.hunks.push(hunk)
      if (header.startsWith('@@')) continue
    }
    if (header === '*** End of File' && hunk?.lines.length && !hunk.endOfFile) {
      hunk.endOfFile = true
      continue
    }
    if (hunk?.endOfFile && !header) continue
    if (!hunk || hunk.endOfFile || (marker !== ' ' && marker !== '+' && marker !== '-')) {
      invalid(index, '修改行必须以空格、+ 或 - 开始，也可用 @@ 开始新修改区块。')
    }
    hunk.lines.push({ marker, text: line.slice(1) })
  }
  validateOperation(lines.length - 1)
  if (!operations.length) throw new Error('补丁缺少文件操作。')
  return operations
}

interface SourceLine { text: string; ending: string }

function sourceLines(source: string): SourceLine[] {
  const result: SourceLine[] = []
  let start = 0
  for (const ending of source.matchAll(/\r\n|\n|\r/g)) {
    if (result.length >= maxSourceLines) throw new Error(`文本超过 ${maxSourceLines} 行，请缩小编辑范围。`)
    result.push({ text: source.slice(start, ending.index), ending: ending[0] })
    start = ending.index! + ending[0].length
  }
  if (start < source.length) {
    if (result.length >= maxSourceLines) throw new Error(`文本超过 ${maxSourceLines} 行，请缩小编辑范围。`)
    result.push({ text: source.slice(start), ending: '' })
  }
  return result
}

function normalizePunctuation(value: string) {
  return value.trim()
    .replace(/[‐-―−]/g, '-')
    .replace(/[‘-‛]/g, "'")
    .replace(/[“-‟]/g, '"')
    .replace(/[\u00a0\u2002-\u200a\u202f\u205f\u3000]/g, ' ')
}

const matchingVariants = [(line: string) => line, (line: string) => line.trimEnd(), (line: string) => line.trim(), normalizePunctuation]

function findLines(source: string[], variants: (string[] | undefined)[], expected: string[], start: number,
  location: 'unique' | 'anchor' | 'end' = 'unique'): number | undefined {
  if (!expected.length) return source.length
  const lastStart = source.length - expected.length
  if (start > lastStart) return
  for (const [index, normalize] of matchingVariants.entries()) {
    const pattern = expected.map(normalize)
    if (location === 'end') {
      if (pattern.every((part, offset) => part === normalize(source[lastStart + offset]!))) return lastStart
      continue
    }
    const candidates = variants[index] ??= source.map(normalize)

    // A prefix table keeps long repetitive files from making a hunk search quadratic.
    const prefix = new Uint32Array(pattern.length)
    for (let index = 1, matched = 0; index < pattern.length; index++) {
      while (matched && pattern[index] !== pattern[matched]) matched = prefix[matched - 1]!
      if (pattern[index] === pattern[matched]) matched++
      prefix[index] = matched
    }
    let first: number | undefined
    for (let index = start, matched = 0; index < candidates.length; index++) {
      const candidate = candidates[index]!
      while (matched && candidate !== pattern[matched]) matched = prefix[matched - 1]!
      if (candidate === pattern[matched]) matched++
      if (matched !== pattern.length) continue
      if (location === 'anchor') return index - pattern.length + 1
      if (first !== undefined) throw new Error('补丁上下文匹配了多处，请加入更多相邻原文。')
      first = index - pattern.length + 1
      matched = prefix[matched - 1]!
    }
    if (first !== undefined) return first
  }
}

export function applyTextPatch(source: string, update: Update): string {
  if (!update.hunks.length) return source
  const bom = source.startsWith('\uFEFF') ? '\uFEFF' : ''
  const lines = sourceLines(source.slice(bom.length))
  const original = lines.map(line => line.text)
  const variants: (string[] | undefined)[] = [original]
  const preferredEnding = lines[0]?.ending || '\n'
  const result = [bom]
  const appendAtEnd: string[] = []
  let searchStart = 0
  let nextOutputLine = 0

  function appendSourceLine(index: number) {
    const line = lines[index]!
    result.push(line.text, line.ending || preferredEnding)
  }

  for (const hunk of update.hunks) {
    if (hunk.context !== undefined) {
      const anchor = findLines(original, variants, [hunk.context], searchStart, 'anchor')
      if (anchor === undefined) throw new Error('补丁里的 @@ 定位行与文件不匹配。请重新读取相关内容。')
      searchStart = anchor + 1
    }
    let changes = hunk.lines
    let expected = changes.filter(line => line.marker !== '+').map(line => line.text)
    if (!expected.length) {
      for (const change of changes) appendAtEnd.push(change.text, preferredEnding)
      continue
    }
    let start = findLines(original, variants, expected, searchStart, hunk.endOfFile ? 'end' : 'unique')
    if (start === undefined && expected.length > 1 && changes[changes.length - 1]?.marker === ' ' && expected[expected.length - 1] === '') {
      // Codex tolerates a blank context line used to represent the final newline.
      changes = changes.slice(0, -1)
      expected = expected.slice(0, -1)
      start = findLines(original, variants, expected, searchStart, 'end')
    }
    if (start === undefined) throw new Error('补丁中的原文与文件不匹配。请重新读取相关内容。')
    for (; nextOutputLine < start; nextOutputLine++) appendSourceLine(nextOutputLine)
    for (const change of changes) {
      if (change.marker === '+') result.push(change.text, preferredEnding)
      else {
        if (change.marker === ' ') appendSourceLine(nextOutputLine)
        nextOutputLine++
      }
    }
    searchStart = nextOutputLine
  }
  for (; nextOutputLine < lines.length; nextOutputLine++) appendSourceLine(nextOutputLine)
  return result.join('') + appendAtEnd.join('')
}
