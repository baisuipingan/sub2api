import type { AssistantMessage, Message, UserMessage } from '@earendil-works/pi-ai'
import type { ChatModel } from '@/types/workbenchChat'
import type { NativePresentedTurn } from '@/workbench-native/presentation'
import type { NativeWorkspaceGoal } from '@/workbench-native/workspace/goal'

export interface ContextUsageInfo {
  usedTokens: number
  limitTokens: number
  percent: number
  /** 'usage' 表示基于上游真实返回 usage 计算，'estimate' 表示按文本字节估算 */
  source: 'usage' | 'estimate'
  /** 最近一步上游真实输入总 Token（含缓存读取与缓存写入） */
  inputTokens?: number
  /** 最近一步上游缓存命中读取 Token */
  cacheReadTokens?: number
  /** 最近一步上游输出 Token */
  outputTokens?: number
  /** 是否允许一键提炼状态并开启新对话 */
  canCompact?: boolean
}

const utf8Encoder = new TextEncoder()

function utf8Bytes(text: string): number {
  return text ? utf8Encoder.encode(text).length : 0
}

function userPlainText(message: UserMessage): string {
  if (typeof message.content === 'string') return message.content
  return message.content
    .filter(part => part.type === 'text')
    .map(part => part.text)
    .join('\n')
}

function messageBytes(message: Message): number {
  if (message.role === 'user') return utf8Bytes(userPlainText(message))
  if (message.role === 'assistant') {
    let bytes = 0
    for (const part of message.content) {
      if (part.type === 'text') bytes += utf8Bytes(part.text)
      else if (part.type === 'thinking') bytes += utf8Bytes(part.thinking || '')
      else if (part.type === 'toolCall') bytes += utf8Bytes(`${part.name}${JSON.stringify(part.arguments ?? {})}`)
    }
    return bytes
  }
  if (message.role === 'toolResult') {
    let bytes = 0
    for (const part of message.content) {
      if (part.type === 'text') bytes += utf8Bytes(part.text)
    }
    return bytes
  }
  return 0
}

function extractRealAssistantUsage(message: AssistantMessage | undefined) {
  const usage = message?.usage
  if (!usage) return undefined
  const inputRaw = Number(usage.input) || 0
  const cacheRead = Number(usage.cacheRead) || 0
  const cacheWrite = Number(usage.cacheWrite) || 0
  const output = Number(usage.output) || 0
  const totalRaw = Number(usage.totalTokens) || 0
  // Pi-AI 中 totalTokens = input + output + cacheRead + cacheWrite，input 与 cacheRead 互斥
  const inputTokens = inputRaw + cacheRead + cacheWrite
  const total = Math.max(totalRaw, inputTokens + output)
  if (total <= 0) return undefined
  return { inputTokens, cacheReadTokens: cacheRead, outputTokens: output, total }
}

/**
 * 计算对话当前上下文占用：
 * 1. 优先读取最近一次携带真实上游 usage 的 AssistantMessage，再叠加其后的新增消息与输入框草稿估算；
 * 2. 若历史消息不含 usage（如云端精简投影或尚未完成首轮），回退为基于 UTF-8 字节数的保守估算。
 */
export function computeNativeContextUsage(params: {
  model: ChatModel | undefined
  messages?: readonly Message[]
  turns: readonly NativePresentedTurn[]
  draft: string
  canCompact: boolean
}): ContextUsageInfo | undefined {
  const { model, messages, turns, draft, canCompact } = params
  if (!model) return undefined

  const rawWindow = model.context_window || 128_000
  const reservedOutput = model.default_max_output_tokens || model.max_output_tokens || 0
  const effectiveWindow = reservedOutput > 0 && rawWindow > reservedOutput * 1.25
    ? rawWindow - reservedOutput
    : rawWindow
  const limitTokens = Math.min(model.max_input_tokens || Infinity, effectiveWindow)
  if (!Number.isFinite(limitTokens) || limitTokens <= 0) return undefined

  // 优先从完整 checkpoint.messages 倒序找最近一次带真实 usage 的助手步骤
  if (messages?.length) {
    for (let i = messages.length - 1; i >= 0; i--) {
      const msg = messages[i]
      if (msg?.role !== 'assistant') continue
      const real = extractRealAssistantUsage(msg)
      if (!real) continue
      let trailingBytes = utf8Bytes(draft)
      for (let j = i + 1; j < messages.length; j++) {
        trailingBytes += messageBytes(messages[j]!)
      }
      const usedTokens = real.total + Math.ceil(trailingBytes / 3.2)
      return {
        usedTokens,
        limitTokens,
        percent: Math.min(100, (usedTokens / limitTokens) * 100),
        source: 'usage',
        inputTokens: real.inputTokens,
        cacheReadTokens: real.cacheReadTokens,
        outputTokens: real.outputTokens,
        canCompact,
      }
    }
  }

  // 次选：检查 turns 中的展示助手项是否带有真实 usage
  for (let t = turns.length - 1; t >= 0; t--) {
    const items = turns[t]!.items
    for (let i = items.length - 1; i >= 0; i--) {
      const item = items[i]
      if (item?.kind !== 'assistant') continue
      const real = extractRealAssistantUsage(item.message)
      if (!real) continue
      const usedTokens = real.total + Math.ceil(utf8Bytes(draft) / 3.2)
      return {
        usedTokens,
        limitTokens,
        percent: Math.min(100, (usedTokens / limitTokens) * 100),
        source: 'usage',
        inputTokens: real.inputTokens,
        cacheReadTokens: real.cacheReadTokens,
        outputTokens: real.outputTokens,
        canCompact,
      }
    }
  }

  // 兜底：无真实 usage 时基于全部可见轮次字节数估算
  let bytes = utf8Bytes(draft)
  for (const turn of turns) {
    bytes += utf8Bytes(userPlainText(turn.user))
    for (const item of turn.items) {
      if (item.kind === 'assistant') {
        for (const part of item.message.content) {
          if (part.type === 'text') bytes += utf8Bytes(part.text)
        }
      } else if (item.kind === 'steering') {
        bytes += utf8Bytes(userPlainText(item.message))
      } else if (item.kind === 'reasoning') {
        bytes += utf8Bytes(item.summary)
      } else if (item.kind === 'tool') {
        if (item.input) bytes += utf8Bytes(item.input)
        if (item.result) bytes += utf8Bytes(item.result)
      }
    }
  }
  const baseTokens = turns.length > 0 ? 1800 : 0
  const usedTokens = baseTokens + Math.ceil(bytes / 3.2)
  if (usedTokens <= 0) return undefined
  return {
    usedTokens,
    limitTokens,
    percent: Math.min(100, (usedTokens / limitTokens) * 100),
    source: 'estimate',
    canCompact,
  }
}

function truncateText(value: string, maxChars: number): string {
  const clean = value.replace(/\s+/g, ' ').trim()
  if (clean.length <= maxChars) return clean
  return `${clean.slice(0, Math.max(0, maxChars - 1)).trimEnd()}…`
}

function turnFinalAnswerText(turn: NativePresentedTurn): string {
  const chunks: string[] = []
  for (const item of turn.items) {
    if (item.kind === 'assistant' && item.placement === 'answer' &&
      item.message.stopReason !== 'aborted' && item.message.stopReason !== 'error') {
      const text = item.message.content
        .filter(part => part.type === 'text')
        .map(part => part.text)
        .join('\n')
        .trim()
      if (text) chunks.push(text)
    }
  }
  return chunks.join('\n')
}

/**
 * 从当前对话提炼一份精简、结构化的中文交接提示词，用于轻装开启新对话继续长任务。
 */
export function buildContextHandoffPrompt(params: {
  title?: string
  goal?: NativeWorkspaceGoal
  turns: readonly NativePresentedTurn[]
  fileNames?: readonly string[]
}): string {
  const { title, goal, turns, fileNames } = params
  const sections: string[] = [
    '以下是上一轮对话提炼的状态交接，请直接基于这些进展继续推进，无需重复已完成步骤：',
  ]

  if (title?.trim()) {
    sections.push(`\n【原对话主题】\n${truncateText(title, 120)}`)
  }

  if (goal?.objective?.trim()) {
    const goalLines = [`- 目标：${truncateText(goal.objective, 300)}`]
    if (goal.acceptance?.trim()) goalLines.push(`- 验收标准：${truncateText(goal.acceptance, 300)}`)
    sections.push(`\n【长期目标】\n${goalLines.join('\n')}`)
  }

  const latestPlan = [...turns].reverse().find(turn => turn.plan?.length)?.plan
  if (latestPlan?.length) {
    const statusLabel: Record<string, string> = {
      completed: '已完成',
      in_progress: '进行中',
      pending: '待办',
    }
    const planLines = latestPlan.slice(0, 12).map(
      step => `- [${statusLabel[step.status] ?? step.status}] ${truncateText(step.description, 140)}`,
    )
    sections.push(`\n【任务计划进度】\n${planLines.join('\n')}`)
  }

  const uniqueFiles = Array.from(new Set((fileNames ?? []).map(name => name.trim()).filter(Boolean))).slice(0, 12)
  if (uniqueFiles.length) {
    sections.push(`\n【涉及文件】\n${uniqueFiles.map(name => `- ${name}`).join('\n')}`)
  }

  if (turns.length) {
    const picked: NativePresentedTurn[] = turns.length <= 4
      ? [...turns]
      : [turns[0]!, ...turns.slice(-3)]
    const digestLines: string[] = []
    for (const [idx, turn] of picked.entries()) {
      const prefix = turns.length > 4 && idx === 0 ? '初始需求' : `近期轮次 ${idx + 1}`
      const prompt = truncateText(userPlainText(turn.user), 260)
      if (prompt) digestLines.push(`- ${prefix}（用户）：${prompt}`)
      const answer = truncateText(turnFinalAnswerText(turn), 420)
      if (answer) digestLines.push(`  结论（助手）：${answer}`)
    }
    if (digestLines.length) {
      sections.push(`\n【关键进展摘要】\n${digestLines.join('\n')}`)
    }
  }

  sections.push('\n请确认已承接以上上下文，并直接从下一步开始：')
  const full = sections.join('\n')
  return full.length <= 4500 ? full : `${full.slice(0, 4460).trimEnd()}\n…\n请基于以上交接继续下一步：`
}
