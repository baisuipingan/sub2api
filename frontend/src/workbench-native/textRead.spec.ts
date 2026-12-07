import { describe, expect, it } from 'vitest'
import { readTextLines, searchTextLines } from './textRead'

describe('line-oriented workbench file tools', () => {
  it('reads 1-based inclusive ranges and preserves source line endings', () => {
    expect(readTextLines('first\r\n\r\nthird\r\nfourth\r\n', 2, 3)).toEqual({
      start_line: 2, end_line: 3, offset: 7, text: '\r\nthird', total_lines: 4, next_line: 4,
    })
    expect(readTextLines('first\n', 2)).toEqual({ start_line: 2, end_line: 1, offset: 0, text: '', total_lines: 1 })
    expect(() => readTextLines('first', 0)).toThrow('行号从 1 开始')
  })

  it('uses the same line numbers for mixed LF, CRLF and bare CR as the patch engine', () => {
    const text = 'first\rsecond\r\nthird\nfourth'
    expect(readTextLines(text, 2, 3)).toMatchObject({ start_line: 2, end_line: 3, offset: 6, text: 'second\r\nthird' })
    expect(searchTextLines(text, 'third', { contextLines: 1 }).matches).toEqual([
      { line: 3, column: 1, offset: 14, start_line: 2, end_line: 4, text: 'second\r\nthird\nfourth' },
    ])
  })

  it('paginates complete lines and provides an offset for an oversized line', () => {
    const manyLines = Array.from({ length: 202 }, (_, index) => `line ${index + 1}`).join('\n')
    const page = readTextLines(manyLines, 1)
    expect(page).toMatchObject({ start_line: 1, end_line: 200, total_lines: 202, next_line: 201, truncated: true })
    expect(readTextLines(manyLines, page.next_line!).text).toBe('line 201\nline 202')

    const singleLongLine = 'x'.repeat(7_999) + '😀' + 'z'.repeat(10)
    const text = `first\n${singleLongLine}\nlast`
    expect(readTextLines(text, 1)).toMatchObject({ end_line: 1, text: 'first', next_line: 2, truncated: true })
    const longPage = readTextLines(text, 2)
    expect(longPage).toMatchObject({ end_line: 2, next_offset: 8_005, truncated: true })
    expect(longPage.text).toBe('x'.repeat(7_999))
    expect(text.slice(longPage.next_offset)).toBe('😀zzzzzzzzzz\nlast')
  })

  it('matches literals using the original Unicode column and offset with context', () => {
    const text = 'start\r\n😀[TeSt].*\r\nend\r\n'
    expect(searchTextLines(text, '[test].*').matches).toEqual([])
    expect(searchTextLines(text, '[test].*', { caseSensitive: false, contextLines: 1 })).toEqual({
      matches: [{ line: 2, column: 3, offset: 9, start_line: 1, end_line: 3, text: 'start\r\n😀[TeSt].*\r\nend' }],
      truncated: false,
    })
    expect(searchTextLines('\n\nitem', 'item', { contextLines: 2 }).matches[0]).toMatchObject({ start_line: 1, text: '\n\nitem' })
  })

  it('keeps a long-line hit inside its capped excerpt and reports excess matching lines', () => {
    const text = `${'a'.repeat(20_000)}needle${'b'.repeat(2_000)}\nneedle\nneedle`
    const result = searchTextLines(text, 'needle', { contextLines: 1, maxMatches: 2 })
    expect(result.truncated).toBe(true)
    expect(result.matches).toHaveLength(2)
    expect(result.matches[0]).toMatchObject({ line: 1, column: 20_001, offset: 20_000, truncated: true })
    expect(result.matches[0]?.text).toContain('needle')
    expect(result.matches[0]?.text.length).toBe(600)
    expect(searchTextLines('needle\nother', 'needle', { maxMatches: 1 }).truncated).toBe(false)
    expect(() => searchTextLines(text, 'needle\nneedle')).toThrow('单行搜索内容')
  })
})
