import { describe, expect, it } from 'vitest'
import { assertFileDiffSize, buildFileDiff } from '../fileDiff'

describe('file version diff', () => {
  it('shows changes in separate hunks with the original and new line numbers', () => {
    const previous = ['before', ...Array.from({ length: 10 }, (_, index) => `${index}`), 'old', 'last'].join('\n')
    const current = ['first', 'before', ...Array.from({ length: 10 }, (_, index) => `${index}`), 'new', 'last'].join('\n')
    const diff = buildFileDiff(previous, current)
    expect(diff).toMatchObject({ added: 2, removed: 1, truncated: false })
    expect(diff.hunks).toHaveLength(2)
    expect(diff.hunks[0]?.slice(0, 2)).toMatchObject([
      { kind: 'added', after: 1, text: 'first' },
      { kind: 'context', before: 1, after: 2, text: 'before' },
    ])
    expect(diff.hunks[1]?.slice(-3)).toMatchObject([
      { kind: 'removed', before: 12, text: 'old' },
      { kind: 'added', after: 13, text: 'new' },
      { kind: 'context', before: 13, after: 14, text: 'last' },
    ])
  })

  it('distinguishes CRLF and missing final newlines without inventing a blank line', () => {
    expect(buildFileDiff('one\r\n', 'one').hunks[0]).toMatchObject([
      { kind: 'removed', before: 1, text: 'one', ending: 'CRLF' },
      { kind: 'added', after: 1, text: 'one', ending: '无换行符' },
    ])
    expect(buildFileDiff('one\n', 'one\n').hunks).toEqual([])
    expect(buildFileDiff('one\n', '').removed).toBe(1)
    expect(buildFileDiff('one\rtwo\r', 'one\rthree\r').hunks[0]).toMatchObject([
      { kind: 'context', before: 1, after: 1, text: 'one' },
      { kind: 'removed', before: 2, text: 'two', ending: 'CR' },
      { kind: 'added', after: 2, text: 'three', ending: 'CR' },
    ])
  })

  it('bounds both comparison work and displayed line count', () => {
    expect(() => assertFileDiffSize({ bytes: 256 * 1024 + 1 })).toThrow('256 KiB')
    const diff = buildFileDiff('', 'new\n'.repeat(700))
    expect(diff).toMatchObject({ added: 700, removed: 0, truncated: true })
    expect(diff.hunks[0]).toHaveLength(600)
    expect(() => buildFileDiff('a\n'.repeat(1100), 'b\n'.repeat(1100))).toThrow('改动的范围太大')
  })
})
