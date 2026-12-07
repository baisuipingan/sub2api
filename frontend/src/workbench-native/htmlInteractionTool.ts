import type { AgentTool } from '@earendil-works/pi-agent-core'
import { arr, bool, int, lit, obj, opt, str, union } from '@earendil-works/pi-schema'
import { htmlInteractionToolName, type HtmlInteractionReport, type HtmlInteractionStep } from './htmlPreviewProtocol'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'
import { combineNativeSignals } from './abort'
import type { NativeSessionLease } from './workspace'

const node = union([
  obj({ id: str({ minLength: 1, maxLength: 120 }) }),
  obj({ selector: str({ minLength: 1, maxLength: 200 }) }),
  obj({ tag: union([lit('canvas'), lit('body')]) }),
])

const parameters = obj({
  version_id: str({ minLength: 1, maxLength: 128 }),
  steps: arr(union([
    obj({ action: lit('click'), target: node }),
    obj({ action: lit('fill'), target: node, value: str({ maxLength: 1200 }) }),
    obj({ action: lit('press'), target: opt(node), key: str({ pattern: '^(?:Space|Enter|Escape|Arrow(?:Up|Down|Left|Right)|[a-zA-Z0-9])$' }) }),
    obj({ action: lit('wait'), milliseconds: int({ minimum: 16, maximum: 3000 }) }),
    obj({ action: lit('expect-text'), target: node, expected: opt(str({ maxLength: 400 })), contains: opt(str({ maxLength: 400 })) }),
    obj({ action: lit('expect-visible'), target: node, visible: opt(bool()) }),
    obj({
      action: lit('expect-pixel'),
      target: opt(node),
      x: int({ minimum: 0, maximum: 1279 }),
      y: int({ minimum: 0, maximum: 1279 }),
      expected: str({ pattern: '^#[a-fA-F0-9]{6}(?:[a-fA-F0-9]{2})?$' }),
    }),
  ]), { minItems: 1, maxItems: 12 }),
})

export function createHtmlInteractionTool(
  lease: NativeSessionLease,
  run: (version: string, steps: HtmlInteractionStep[], signal: AbortSignal) => Promise<HtmlInteractionReport>,
): AgentTool<typeof parameters, HtmlInteractionReport> {
  return {
    name: htmlInteractionToolName,
    label: '运行网页交互测试',
    description: 'Run one self-contained HTML artifact in a real isolated browser sandbox (sandbox="allow-scripts", offline with no network access; full native DOM, CSS, <form>, <dialog>, dynamic elements, Canvas, Web Audio, and in-memory localStorage/sessionStorage are supported) and assert its behavior. Use an exact workspace HTML version. Supported actions (up to 12 steps): click, fill, press, wait (16–3000 ms), expect-text (exact expected or substring contains), expect-visible, and expect-pixel. Target elements by {id}, CSS {selector}, or {tag:"body"|"canvas"}. Include at least one assertion step and verify the core user flows concisely without exploratory probing loops. Note: synthetic click/press events do not carry real browser user activation (isTrusted=false), so Chrome keeps AudioContext suspended or blocks autoplay; handle AudioContext.resume()/play() errors gracefully in page code, assert DOM states instead of audio playback/AudioContext.state==="running", and do not create temporary diagnostic HTML files.',
    parameters,
    replay: 'safe',
    executionMode: 'sequential',
    async execute(_id, { version_id, steps }, signal) {
      if (!steps.some(step => step.action === 'expect-text' || step.action === 'expect-visible' || step.action === 'expect-pixel')) {
        throw new Error('请添加至少一个可验证的文本、可见性或画布断言。')
      }
      for (const step of steps) {
        if (step.action === 'expect-text' && step.expected === undefined && step.contains === undefined) {
          throw new Error('expect-text 步骤必须提供 expected 或 contains。')
        }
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
      const deadline = AbortSignal.timeout(15_000)
      const report = await run(version_id, steps, signal ? combineNativeSignals([signal, deadline]) : deadline)
      return { content: [{ type: 'text', text: JSON.stringify(report) }], details: report, isError: report.status !== 'passed' }
    },
  }
}
