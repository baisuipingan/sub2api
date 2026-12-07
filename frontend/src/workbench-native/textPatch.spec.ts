import { describe, expect, it } from 'vitest'
import { applyTextPatch, parseTextPatch } from './textPatch'

function patch(...lines: string[]) {
  return ['*** Begin Patch', ...lines, '*** End Patch'].join('\n')
}

function update(source: string, ...lines: string[]) {
  const [operation] = parseTextPatch(patch('*** Update File: snake.html', ...lines))
  if (operation?.kind !== 'update') throw new Error('Missing update')
  return applyTextPatch(source, operation)
}

describe('Codex text patch grammar', () => {
  it('parses multiple files with add, delete, and move operations', () => {
    expect(parseTextPatch(patch(
      '*** Add File: new report.md', '+# Title', '+', '+  Keep whitespace  ',
      '*** Delete File: old.md',
      '*** Update File: snake.html', '*** Move to: snake-game.html', '@@ function start() {', ' }', '-slow', '+fast',
    ))).toEqual([
      { kind: 'add', path: 'new report.md', text: '# Title\n\n  Keep whitespace  \n' },
      { kind: 'delete', path: 'old.md' },
      { kind: 'update', path: 'snake.html', movePath: 'snake-game.html', hunks: [
        { context: 'function start() {', lines: [{ marker: ' ', text: '}' }, { marker: '-', text: 'slow' }, { marker: '+', text: 'fast' }] },
      ] },
    ])
  })

  it('accepts CRLF patch messages, a pure rename, and simple edits without an @@ heading', () => {
    const [operation] = parseTextPatch(patch('*** Update File: old.txt', '*** Move to: new.txt').replace(/\n/g, '\r\n'))
    if (operation?.kind !== 'update') throw new Error('Missing update')
    expect(operation.movePath).toBe('new.txt')
    expect(applyTextPatch('unterminated', operation)).toBe('unterminated')
    expect(update('slow\n', '-slow', '+fast')).toBe('fast\n')
  })

  it('rejects broken envelopes, empty updates, context with no edit lines, and excessive patches', () => {
    expect(() => parseTextPatch('*** Update File: a\n-old\n+new')).toThrow('*** Begin Patch')
    expect(() => parseTextPatch(patch('*** Environment ID: desktop', '*** Delete File: a'))).toThrow('第 2 行')
    expect(() => parseTextPatch(patch('*** Update File: a'))).toThrow('缺少补丁内容')
    expect(() => parseTextPatch(patch('*** Update File: a', '@@', '@@ next', '+new'))).toThrow('修改区块缺少内容')
    expect(() => parseTextPatch(patch('*** Add File: a', '+' + 'a'.repeat(200_001)))).toThrow('200,000')
    expect(() => parseTextPatch(patch(...Array.from({ length: 33 }, (_, index) => `*** Delete File: ${index}`)))).toThrow('32')
  })
})

describe('Codex context patching', () => {
  it('applies several hunks in source order and leaves surrounding lines intact', () => {
    const original = 'title\nfunction start() {\n  const step = 200;\n}\nfooter\ncredits\n'
    expect(update(original, '@@ function start() {', '-  const step = 200;', '+  const step = 140;', ' }', '@@', ' footer', '-credits', '+contributors'))
      .toBe('title\nfunction start() {\n  const step = 140;\n}\nfooter\ncontributors\n')
  })

  it('keeps BOM, context whitespace, and mixed line endings while using the first line ending for insertions', () => {
    expect(update('\uFEFFheader\r\n fancy “quote”  \n  slow \rnext\r', '@@', ' fancy "quote"', '-slow', '+  fast'))
      .toBe('\uFEFFheader\r\n fancy “quote”  \n  fast\r\nnext\r')
  })

  it('applies a tail-anchored hunk only at EOF and tolerates a trailing empty context line', () => {
    expect(update('same\nfirst\nsame\n', '@@', '-same', '+last', ' ', '*** End of File')).toBe('same\nfirst\nlast\n')
    expect(() => update('same\nfirst\n', '@@', '-same', '+last', '*** End of File')).toThrow('原文与文件不匹配')
  })

  it('chooses a unique exact match over fuzzy candidates and rejects ambiguous or stale matches', () => {
    expect(update('  same\nmarker\nsame\n', '@@', '-same', '+last')).toBe('  same\nmarker\nlast\n')
    expect(() => update('same\nmarker\nsame\n', '@@', '-same', '+last')).toThrow('匹配了多处')
    expect(() => update('new\n', '@@', '-old', '+last')).toThrow('原文与文件不匹配')
  })

  it('uses a repeated @@ anchor to start searching and identifies the edit by its unique surrounding lines', () => {
    expect(update('function start() {\n  old\n}\nfunction start() {\n  another\n}\n',
      '@@ function start() {', '-  another', '+  new', ' }'))
      .toBe('function start() {\n  old\n}\nfunction start() {\n  new\n}\n')
  })

  it('appends add-only hunks and preserves their relative order', () => {
    expect(update('original', '@@', '+append 1', '@@', '-original', '+changed', '@@', '+append 2'))
      .toBe('changed\nappend 1\nappend 2\n')
  })
})
