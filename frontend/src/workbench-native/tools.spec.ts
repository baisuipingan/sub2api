import { describe, expect, it, vi } from 'vitest'
import { localTools, searchPublicWeb } from './tools'
import type { NativeSessionLease } from './workspace'
import type { NativeRunInput } from './protocol'
import type { BrowserOfficeClient } from './office/client'

function response(status: string, httpStatus = 200) {
  return new Response(JSON.stringify({ code: 0, data: { status,
    ...(status === 'succeeded' ? { results: [{ title: 'Test', url: 'https://example.test', snippet: 'fixture' }] } : {}) } }),
  { status: httpStatus, headers: { 'content-type': 'application/json' } })
}

describe('metered search recovery', () => {
  it('reuses its original search ID if the first POST reply is lost before admission', async () => {
    const posts: unknown[] = []
    const requests: string[] = []
    const fetcher = vi.fn(async (path: string, init: RequestInit) => {
      requests.push(new URL(path, 'https://example.test').pathname)
      if (init.method === 'POST') {
        posts.push(JSON.parse(String(init.body)))
        if (posts.length === 1) throw new TypeError('the initial response was dropped')
        return response('running', 202)
      }
      if (requests.filter(item => item.endsWith('/operation')).length === 1) return response('', 404)
      return response('succeeded')
    })

    const result = await searchPublicWeb(fetcher, 'bounded query', 'operation', 0.005)

    expect(posts).toHaveLength(2)
    expect(posts[1]).toEqual(posts[0])
    expect(requests.filter(path => path.endsWith('/operation')).length).toBeGreaterThanOrEqual(2)
    expect(result.details).toMatchObject({ results: [{ url: 'https://example.test' }] })
  })

  it('does not submit again while an admitted search is running', async () => {
    const posts: unknown[] = []
    let gets = 0
    const fetcher = vi.fn(async (_path: string, init: RequestInit) => {
      if (init.method === 'POST') {
        posts.push(JSON.parse(String(init.body)))
        return response('running', 202)
      }
      gets++
      return gets === 1 ? response('running', 200) : response('succeeded')
    })

    const result = await searchPublicWeb(fetcher, 'bounded query', 'operation', undefined, undefined, true)

    expect(posts).toHaveLength(0)
    expect(gets).toBeGreaterThanOrEqual(1)
    expect(result.details).toMatchObject({ results: [{ title: 'Test' }] })
  })
})


describe('workspace text reading', () => {
  it('accepts an explicit offset of zero with a line range, while rejecting a nonzero offset', async () => {
    const file = { name: 'notes.txt', size: 18, text: async () => 'first\nsecond\nthird' }
    const lease = {
      listConversationFiles: vi.fn().mockResolvedValue([]),
      listHiddenFileIds: vi.fn().mockResolvedValue([]),
      readFile: vi.fn().mockResolvedValue(file),
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: false, office: false, model: { supports_tools: true } } } as NativeRunInput
    const reader = localTools(lease, input, 'turn', ['notes'], {} as BrowserOfficeClient, vi.fn())
      .find(tool => tool.name === 'read_text')!
    const selection = { version_id: 'notes', start_line: 2, end_line: 2 }
    const implicit = await reader.execute('implicit', selection)
    expect(await reader.execute('explicit', { ...selection, offset: 0 })).toEqual(implicit)
    expect(implicit.details).toMatchObject({ text: 'second' })
    await expect(reader.execute('conflict', { ...selection, offset: 7 })).rejects.toThrow('非零字符偏移')
  })
})
