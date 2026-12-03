import type { AgentTool } from '@earendil-works/pi-agent-core'
import { arr, int, lit, obj, opt, str, union } from '@earendil-works/pi-schema'
import { htmlInteractionToolName, type HtmlInteractionReport, type HtmlInteractionStep } from '@/components/workbench/chat/htmlPreviewProtocol'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'
import { combineNativeSignals } from './abort'
import type { NativeSessionLease } from './workspace'

const node = union([obj({ id: str({ minLength: 1, maxLength: 120 }) }), obj({ tag: union([lit('canvas'), lit('body')]) })])
const parameters = obj({
  version_id: str({ minLength: 1, maxLength: 128 }),
  steps: arr(union([
    obj({ action: lit('click'), target: node }),
    obj({ action: lit('press'), target: opt(node), key: str({ pattern: '^(?:Space|Enter|Arrow(?:Up|Down|Left|Right)|[a-zA-Z0-9])$' }) }),
    obj({ action: lit('wait'), milliseconds: int({ minimum: 16, maximum: 450 }) }),
    obj({ action: lit('expect-text'), target: node, expected: str({ maxLength: 400 }) }),
    obj({ action: lit('expect-pixel'), target: opt(node), x: int({ minimum: 0, maximum: 1279 }),
      y: int({ minimum: 0, maximum: 1279 }), expected: str({ pattern: '^#[a-fA-F0-9]{6}(?:[a-fA-F0-9]{2})?$' }) }),
  ]), { minItems: 1, maxItems: 8 }),
})

export function createHtmlInteractionTool(lease: NativeSessionLease,
  run: (version: string, steps: HtmlInteractionStep[], signal: AbortSignal) => Promise<HtmlInteractionReport>
): AgentTool<typeof parameters, HtmlInteractionReport> {
  return {
    name: htmlInteractionToolName,
    label: '运行网页交互测试',
    description: 'Run one self-contained HTML artifact in the HaHaCode offline preview and assert its browser-visible behavior. Use an exact workspace HTML version. Use click, press, wait (16–450 ms), expect-text, and expect-pixel with up to 8 steps. Click and text target an existing element by {id} or {tag:"body"|"canvas"}. Send only the minimum meaningful interaction and at least one assertion. Example: click an increment button and check that its count text becomes "1". Pixel coordinates use the canvas drawing buffer. This tests the supported preview runtime, not arbitrary external websites.',
    parameters,
    replay: 'safe',
    executionMode: 'sequential',
    async execute(_id, { version_id, steps }, signal) {
      if (!steps.some(step => step.action === 'expect-text' || step.action === 'expect-pixel')) {
        throw new Error('请添加至少一个可验证的文本或画布断言。')
      }
      const [files, hidden, cloud, project] = await Promise.all([
        lease.listFiles(), lease.listHiddenFileIds(), lease.listConversationFiles(), lease.listProjectFiles?.(),
      ])
      const file = files.find(item => item.id === version_id) ?? project?.find(item => item.id === version_id)
      if (!file || !isWorkbenchHTML(file.name) || hidden.includes(file.id) ||
          cloud.some(item => item.state === 'revoked' && (item.version_id === file.id || file.cloud?.versionId === item.cloud_version_id))) {
        throw new Error('请选择当前工作区中可用的 HTML 文件版本。')
      }
      if (file.bytes <= 0 || file.bytes > maxWorkbenchHTMLPreviewBytes) throw new Error('HTML 文件超过交互预览的大小限制。')
      const deadline = AbortSignal.timeout(10_000)
      const report = await run(version_id, steps, signal ? combineNativeSignals([signal, deadline]) : deadline)
      return { content: [{ type: 'text', text: JSON.stringify(report) }], details: report, isError: report.status !== 'passed' }
    },
  }
}
