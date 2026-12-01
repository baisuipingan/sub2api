import { describe, expect, it, vi } from 'vitest'
import { searchPublicWeb } from './tools'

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
