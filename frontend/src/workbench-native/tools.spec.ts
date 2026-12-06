import { describe, expect, it, vi } from 'vitest'
import { localTools, searchPublicWeb } from './tools'
import type { NativeProjectFileChange, NativeProjectFileVersion, NativeSessionLease } from './workspace'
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

  it('turns backend failure codes into guidance the user and the model can act on', async () => {
    const failed = (code: string) => new Response(JSON.stringify({ code: 0, data: { status: 'failed', error_code: code } }),
      { status: 200, headers: { 'content-type': 'application/json' } })
    const fetcher = vi.fn(async () => failed('SEARCH_NO_RESULTS'))
    await expect(searchPublicWeb(fetcher, 'site:example.test pricing', 'operation', undefined, undefined, true))
      .rejects.toThrow(/没有返回结果.*site:.*SEARCH_NO_RESULTS/)

    const lease = { getReceipt: async () => undefined, getRemoteRequest: async () => undefined,
      saveRemoteRequest: async () => undefined } as unknown as NativeSessionLease
    const input = { policy: { webSearch: true, webRead: true, office: false, model: { supports_tools: true } } } as NativeRunInput
    const read = localTools(lease, input, 'turn', [], {} as BrowserOfficeClient,
      vi.fn(async () => failed('WEB_READ_ACCESS_DENIED'))).find(tool => tool.name === 'web_read')!
    await expect(read.execute('read-1', { url: 'https://example.test/' })).rejects.toThrow(/拒绝访问.*WEB_READ_ACCESS_DENIED/)
  })

  it('does not force a batch of searches to run one after another, yet caps concurrent requests', async () => {
    let active = 0
    let peak = 0
    const release: Array<() => void> = []
    const fetcher = vi.fn(async (_path: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        active++
        peak = Math.max(peak, active)
        await new Promise<void>(resolve => release.push(resolve))
        active--
        return response('succeeded')
      }
      return response('succeeded')
    })
    const lease = {
      getReceipt: async () => undefined, getRemoteRequest: async () => undefined,
      saveRemoteRequest: async () => undefined, saveReceipt: async () => undefined,
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: true, webRead: false, office: false, model: { supports_tools: true } } } as NativeRunInput
    const search = localTools(lease, input, 'turn', [], {} as BrowserOfficeClient, fetcher).find(tool => tool.name === 'web_search')!

    // 只要带 sequential，pi-agent-core 就会把整批工具退化成串行
    expect(search.executionMode).not.toBe('sequential')
    const runs = Array.from({ length: 9 }, (_, index) => search.execute(`call-${index}`, { query: `q${index}` }))
    await vi.waitFor(() => expect(release.length).toBe(4))
    expect(peak).toBe(4)
    // 每完成一个就放进下一个排队中的搜索
    while (release.length) {
      release.shift()!()
      await new Promise(resolve => setTimeout(resolve, 0))
    }
    await vi.waitFor(() => expect(fetcher.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(9))
    while (release.length) release.shift()!()
    await Promise.all(runs)
    expect(peak).toBe(4)
  })

  it('leaves the queue without holding a slot when a queued search is aborted', async () => {
    const release: Array<() => void> = []
    const fetcher = vi.fn(async (_path: string, init?: RequestInit) => {
      if (init?.method === 'POST') await new Promise<void>(resolve => release.push(resolve))
      return response('succeeded')
    })
    const lease = {
      getReceipt: async () => undefined, getRemoteRequest: async () => undefined,
      saveRemoteRequest: async () => undefined, saveReceipt: async () => undefined,
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: true, webRead: false, office: false, model: { supports_tools: true } } } as NativeRunInput
    const search = localTools(lease, input, 'turn', [], {} as BrowserOfficeClient, fetcher).find(tool => tool.name === 'web_search')!
    const running = Array.from({ length: 4 }, (_, index) => search.execute(`run-${index}`, { query: `q${index}` }))
    await vi.waitFor(() => expect(release.length).toBe(4))
    const controller = new AbortController()
    const queued = search.execute('queued', { query: 'later' }, controller.signal)
    controller.abort(new Error('stopped'))
    await expect(queued).rejects.toThrow('stopped')
    release.splice(0).forEach(resolve => resolve())
    await Promise.all(running)
    // 被中止的排队项不占名额：之后新的搜索仍能立刻发出
    const next = search.execute('after', { query: 'next' })
    await vi.waitFor(() => expect(release.length).toBe(1))
    release.shift()!()
    await next
  })
})


describe('workspace text reading', () => {
  it('uses shared project paths by default and keeps conversation files in their own scope', async () => {
    const projectFile = { id: 'main-v1', path: 'src/main.ts', name: 'main.ts', bytes: 10 }
    const original = 'let n = 1\n'
    const commitProjectFiles = vi.fn(async (changes: NativeProjectFileChange[], _id: string,
      receipt: (versions: NativeProjectFileVersion[]) => unknown) => receipt(changes.map(change => ({
        id: 'main-v2', path: change.path, name: 'main.ts', bytes: 10,
      } as NativeProjectFileVersion))))
    const lease = {
      projectId: 'browser-project',
      listProjectFiles: async () => [projectFile],
      listFiles: async () => [{ id: 'note', name: 'note.txt', bytes: 4 }],
      listConversationFiles: async () => [],
      listHiddenFileIds: async () => [],
      getReceipt: async () => undefined,
      readFile: vi.fn(async () => ({ name: 'main.ts', size: 10, text: async () => original,
        arrayBuffer: async () => new TextEncoder().encode(original).buffer })),
      commitProjectFiles,
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: false, office: false, model: { supports_tools: true } } } as NativeRunInput
    const tools = localTools(lease, input, 'turn', ['note'], {} as BrowserOfficeClient, vi.fn())
    const list = tools.find(tool => tool.name === 'list_workspace_files')!
    expect((await list.execute('root', { path: '.' })).details).toMatchObject({ files: [{ name: 'src/main.ts', version_id: 'main-v1' }] })
    expect((await list.execute('chat', { scope: 'conversation' })).details).toMatchObject({ files: [{ name: 'note.txt', version_id: 'note' }] })
    const read = tools.find(tool => tool.name === 'read_text')!
    expect((await read.execute('read', { version_id: 'main-v1' })).details).toMatchObject({ text: original })
    expect(await read.execute('foreign', { version_id: 'foreign-version' })).toMatchObject({
      isError: true, details: { workspace_error_code: 'VERSION_UNAVAILABLE' },
    })
    const patch = tools.find(tool => tool.name === 'apply_patch')!
    const edit = '*** Begin Patch\n*** Update File: src/main.ts\n@@\n-let n = 1\n+let n = 2\n*** End Patch'
    await expect(patch.execute('stale', { patch: edit, version_ids: ['stale-version'] })).rejects.toThrow('当前版本')
    expect(commitProjectFiles).not.toHaveBeenCalled()
    expect((await patch.execute('edit', { patch: edit, version_ids: ['main-v1'] })).details).toMatchObject({
      files: [{ name: 'src/main.ts', version_id: 'main-v2', parent_version_id: 'main-v1' }],
    })
    expect(commitProjectFiles.mock.calls[0]?.[0]).toMatchObject([{ kind: 'write', path: 'src/main.ts', baseVersionId: 'main-v1' }])
  })

  it('reads project scripts and configs as UTF-8, and classifies binary or invalid input', async () => {
    const fixture = (name: string, content: string | Uint8Array) => {
      const bytes = typeof content === 'string' ? new TextEncoder().encode(content) : content
      return { name, size: bytes.byteLength, arrayBuffer: async () => bytes.buffer }
    }
    const files = new Map([
      ['script', fixture('test.sh', '#!/bin/sh\necho fixture\n')],
      ['config', fixture('test.conf', 'mode=fixture\n')],
      ['binary', fixture('.DS_Store', new Uint8Array([0, 255]))],
      ['invalid', fixture('invalid.sh', new Uint8Array([0, 255]))],
    ])
    const lease = {
      projectId: 'browser-project',
      listProjectFiles: async () => [...files].map(([id, file]) => ({ id, path: `fixtures/${file.name}`, name: file.name, bytes: file.size })),
      listFiles: async () => [], listConversationFiles: async () => [], listHiddenFileIds: async () => [],
      readFile: async (id: string) => files.get(id), commitProjectFiles: vi.fn(),
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: false, office: false, model: { supports_tools: true } } } as NativeRunInput
    const tools = localTools(lease, input, 'turn', [], {} as BrowserOfficeClient, vi.fn())
    const list = tools.find(tool => tool.name === 'list_workspace_files')!
    expect((await list.execute('list', {})).details).toMatchObject({ scope: 'project', files: [
      { version_id: 'script', text_readable: true }, { version_id: 'config', text_readable: true },
      { version_id: 'binary', text_readable: false }, { version_id: 'invalid', text_readable: true },
    ] })
    const read = tools.find(tool => tool.name === 'read_text')!
    expect((await read.execute('shell', { version_id: 'script' })).details).toMatchObject({ text: '#!/bin/sh\necho fixture\n' })
    expect((await read.execute('settings', { version_id: 'config' })).details).toMatchObject({ text: 'mode=fixture\n' })
    expect(await read.execute('binary', { version_id: 'binary' })).toMatchObject({
      isError: true, details: { workspace_error_code: 'UNSUPPORTED_TEXT' },
    })
    expect(await read.execute('invalid-utf8', { version_id: 'invalid' })).toMatchObject({
      isError: true, details: { workspace_error_code: 'INVALID_UTF8' },
    })
    const search = tools.find(tool => tool.name === 'search_text')!
    expect((await search.execute('search', { query: 'fixture' })).details).toMatchObject({
      matches: [{ name: 'fixtures/test.sh' }, { name: 'fixtures/test.conf' }], skipped_files: 1,
    })
  })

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

  it('offers native bounded batch reads without a plugin and keeps workspace isolation', async () => {
    const file = { name: 'created.html', size: 140, text: async () => Array.from({ length: 50 }, (_, index) => String(index + 1)).join('\n') }
    const readFile = vi.fn().mockResolvedValue(file)
    const lease = {
      listFiles: vi.fn().mockResolvedValue([{ id: 'page', name: file.name, bytes: file.size }, { id: 'hidden', name: file.name, bytes: file.size }]),
      listConversationFiles: vi.fn().mockResolvedValue([]),
      listHiddenFileIds: vi.fn().mockResolvedValue(['hidden']),
      readFile,
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: false, office: false, model: { supports_tools: true } } } as NativeRunInput
    const batch = localTools(lease, input, 'turn', ['page', 'hidden'], {} as BrowserOfficeClient, vi.fn())
      .find(tool => tool.name === 'parallel_read_files')!
    const result = await batch.execute('batch', { files: [
      { version_id: 'page', start_line: 2, end_line: 50 }, { version_id: 'hidden' }, { version_id: 'other-session' },
    ] })
    expect(result.details).toMatchObject({ results: [
      { status: 'completed', version_id: 'page', start_line: 2, end_line: 41 },
      { status: 'failed', version_id: 'hidden' }, { status: 'failed', version_id: 'other-session' },
    ] })
    expect(readFile.mock.calls).toEqual([['page']])
  })

  it('rejects Office binary files in parallel_read_files with a clear tool-switch hint', async () => {
    const docx = { name: '报告.docx', size: 1024, text: async () => 'binary' }
    const lease = {
      listFiles: vi.fn().mockResolvedValue([{ id: 'doc-v1', name: docx.name, bytes: docx.size }]),
      listConversationFiles: vi.fn().mockResolvedValue([]),
      listHiddenFileIds: vi.fn().mockResolvedValue([]),
      readFile: vi.fn().mockResolvedValue(docx),
    } as unknown as NativeSessionLease
    const input = { policy: { webSearch: false, office: true, model: { supports_tools: true } } } as NativeRunInput
    const batch = localTools(lease, input, 'turn', ['doc-v1'], {} as BrowserOfficeClient, vi.fn())
      .find(tool => tool.name === 'parallel_read_files')!
    const result = await batch.execute('batch-docx', { files: [{ version_id: 'doc-v1' }] })
    expect(result.isError).toBe(true)
    expect(result.details).toMatchObject({
      results: [{ status: 'failed', version_id: 'doc-v1', workspace_error_code: 'UNSUPPORTED_TEXT', text: expect.stringContaining('read_docx') }],
    })
  })
})
