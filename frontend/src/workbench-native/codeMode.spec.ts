import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it, vi } from 'vitest'
import { serveCodemodeRemote } from '@earendil-works/pi-codemode/portable'
import { obj, str } from '@earendil-works/pi-schema'
import type { AgentTool } from '@earendil-works/pi-agent-core'
import { createCodeModeTool } from './codeMode'

const wasmModule = WebAssembly.compile(
  readFileSync(resolve(process.cwd(), 'node_modules/quickjs-wasi/quickjs.wasm')),
)

vi.mock('./codeModeSandbox', () => ({
  browserCodeSandbox: () => ({
    async execute(
      request: Parameters<typeof serveCodemodeRemote>[0],
      exchange: Parameters<typeof serveCodemodeRemote>[1],
    ) {
      return serveCodemodeRemote(request, exchange, {
        wasm: await wasmModule,
        maxInterruptBudget: 200_000,
        maxMemoryLimitBytes: 32 * 1024 * 1024,
      })
    },
  }),
}))

function fixtureTools(): AgentTool[] {
  return [
    {
      name: 'web_search',
      label: '联网搜索',
      description: 'Search web',
      parameters: obj({ query: str() }),
      execute: vi.fn(),
    },
    {
      name: 'web_read',
      label: '读取网页',
      description: 'Read page',
      parameters: obj({ url: str() }),
      execute: vi.fn(),
    },
    {
      name: 'list_workspace_files',
      label: '查看工作区文件',
      description: 'List files',
      parameters: obj({}),
      execute: vi.fn(),
    },
  ]
}

describe('full browser code mode', () => {
  it('orchestrates concurrent web_search + web_read in QuickJS, collects deduped sources, and isolates single failures', async () => {
    const tools = fixtureTools()
    let activeSearches = 0
    let peakSearches = 0
    const invoke = vi.fn(async (_parentId, call) => {
      if (call.name === 'web_search') {
        activeSearches++
        peakSearches = Math.max(peakSearches, activeSearches)
        await new Promise(resolveDelay => setTimeout(resolveDelay, 25))
        activeSearches--
        const query = String(call.arguments.query ?? '')
        const url = query.includes('cursor') ? 'https://cursor.com/pricing' : 'https://copilot.github.com/pricing'
        const details = {
          results: [
            { title: `${query} 官方定价`, url, snippet: `${query} 方案 $10-$20` },
          ],
        }
        return {
          result: { content: [{ type: 'text' as const, text: JSON.stringify(details) }], details },
          isError: false,
          durationMs: 25,
        }
      }
      if (call.name === 'web_read') {
        const url = String(call.arguments.url ?? '')
        if (url.includes('copilot')) {
          return {
            result: {
              content: [{ type: 'text' as const, text: '目标网站拒绝访问。不要重试同一网站的同类链接。（WEB_READ_ACCESS_DENIED）' }],
              details: {},
            },
            isError: true,
            durationMs: 12,
          }
        }
        const details = { url, title: 'Cursor 定价详情', text: 'Pro $20/月，Ultra $200/月' }
        return {
          result: { content: [{ type: 'text' as const, text: JSON.stringify(details) }], details },
          isError: false,
          durationMs: 15,
        }
      }
      return {
        result: { content: [{ type: 'text' as const, text: JSON.stringify({ files: [] }) }], details: { files: [] } },
        isError: false,
        durationMs: 3,
      }
    })

    const codeMode = createCodeModeTool({
      tools,
      invoke,
      getReceipt: async () => undefined,
      commit: async (_id, result) => result,
    })

    expect(codeMode.description).toContain('tools.web_search')
    expect(codeMode.description).toContain('tools.web_read')

    const code = `
      const searches = await Promise.all([
        tools.web_search({ query: 'cursor pricing' }),
        tools.web_search({ query: 'copilot pricing' }),
      ]);
      const urls = searches.flatMap(s => (s.results || []).map(r => r.url));
      const pages = await Promise.allSettled(urls.map(url => tools.web_read({ url })));
      return pages.map((entry, idx) => entry.status === 'fulfilled'
        ? { url: urls[idx], ok: true, text: entry.value.text }
        : { url: urls[idx], ok: false, reason: String(entry.reason?.message || entry.reason) });
    `
    const result = await codeMode.execute('parent-1', { code })
    expect(result.isError).toBe(false)
    // 验证 Promise.all 确实并发发起了两次 web_search
    expect(peakSearches).toBe(2)

    const payload = JSON.parse((result.content[0] as { text: string }).text) as {
      status: string
      value: Array<{ url: string; ok: boolean; text?: string; reason?: string }>
    }
    expect(payload.status).toBe('completed')
    expect(payload.value).toEqual([
      { url: 'https://cursor.com/pricing', ok: true, text: 'Pro $20/月，Ultra $200/月' },
      expect.objectContaining({
        url: 'https://copilot.github.com/pricing',
        ok: false,
        reason: expect.stringContaining('WEB_READ_ACCESS_DENIED'),
      }),
    ])

    // 验证 details.sources 去重收集了网页与搜索来源，且 code_mode_calls 含公开目标和失败说明
    expect(result.details).toMatchObject({
      sources: [
        expect.objectContaining({ url: 'https://cursor.com/pricing' }),
        expect.objectContaining({ url: 'https://copilot.github.com/pricing' }),
      ],
      code_mode_calls: [
        expect.objectContaining({ tool_name: 'web_search', state: 'done', target: 'cursor pricing' }),
        expect.objectContaining({ tool_name: 'web_search', state: 'done', target: 'copilot pricing' }),
        expect.objectContaining({ tool_name: 'web_read', state: 'done', target: 'https://cursor.com/pricing' }),
        expect.objectContaining({
          tool_name: 'web_read',
          state: 'failed',
          target: 'https://copilot.github.com/pricing',
          error_detail: expect.stringContaining('WEB_READ_ACCESS_DENIED'),
        }),
      ],
    })
  })

  it('caps metered web_search calls per script run at 16 to prevent runaway loops', async () => {
    const tools = fixtureTools()
    const invoke = vi.fn(async (_parentId, call) => {
      const details = { results: [{ title: String(call.arguments.query), url: 'https://example.test' }] }
      return {
        result: { content: [{ type: 'text' as const, text: JSON.stringify(details) }], details },
        isError: false,
        durationMs: 1,
      }
    })

    const codeMode = createCodeModeTool({
      tools,
      invoke,
      getReceipt: async () => undefined,
      commit: async (_id, result) => result,
    })

    const code = `
      for (let i = 0; i < 18; i++) {
        await tools.web_search({ query: 'item-' + i });
      }
      return 'done';
    `
    const result = await codeMode.execute('parent-limit', { code })
    expect(invoke).toHaveBeenCalledTimes(16)
    expect(result.isError).toBe(true)
    expect(result.details).toMatchObject({
      script_error: expect.stringContaining('16 次'),
      code_mode_calls: expect.arrayContaining([
        expect.objectContaining({ tool_name: 'web_search', state: 'failed', error_code: 'SCRIPT_CALL_LIMIT' }),
      ]),
    })
  })

  it('marks all_nested_calls_failed and warns when Promise.allSettled swallows 100% tool failures', async () => {
    const tools = fixtureTools()
    const invoke = vi.fn(async () => ({
      result: { content: [{ type: 'text' as const, text: '读取网页失败：HTTP 403' }] },
      isError: true,
      durationMs: 2,
    }))

    const codeMode = createCodeModeTool({
      tools,
      invoke,
      getReceipt: async () => undefined,
      commit: async (_id, result) => result,
    })

    const code = `
      const settled = await Promise.allSettled([
        tools.web_read({ url: 'https://blocked-a.test' }),
        tools.web_read({ url: 'https://blocked-b.test' }),
      ]);
      return settled.map(item => item.status);
    `
    const result = await codeMode.execute('parent-all-failed', { code })
    expect(result.isError).toBe(false)
    expect(result.details).toMatchObject({ all_nested_calls_failed: true })
    expect(result.content[0]).toMatchObject({
      type: 'text',
      text: expect.stringContaining('全部工具调用均失败'),
    })

    // 若脚本至少有一次成功调用，或通过 stage_text 暂存了输出，则不误标 all_nested_calls_failed
    let callCount = 0
    const partialCodeMode = createCodeModeTool({
      tools,
      invoke: vi.fn(async () => {
        callCount++
        if (callCount === 1) {
          return { result: { content: [{ type: 'text' as const, text: 'HTTP 403' }] }, isError: true, durationMs: 1 }
        }
        return { result: { content: [{ type: 'text' as const, text: '{"title":"Ok","text":"data"}' }] }, isError: false, durationMs: 1 }
      }),
      getReceipt: async () => undefined,
      commit: async (_id, res) => res,
    })
    const partialResult = await partialCodeMode.execute('parent-partial', { code })
    expect(partialResult.details).not.toHaveProperty('all_nested_calls_failed')
  })
})
