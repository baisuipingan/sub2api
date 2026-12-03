// Adapted from Pi v1.7.0's structured-output.ts. See the adjacent MIT license.
// https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/examples/extensions/structured-output.ts
import { arr, obj, str } from '@earendil-works/pi-schema'
import type { Message } from '@earendil-works/pi-ai'
import type { PiBrowserExtensionAPI, StructuredAnswer } from './api'

export const structuredPluginID = 'builtin-pi-structured-output'
export const structuredOutputToolName = 'pi_structured_output'
export const structuredCommand = { name: 'structured', description: '查看此分支最新的结构化答复，复制原始 JSON' }

const limits = { headline: 200, summary: 4_000, action: 400, actions: 12 }
const schema = obj({
  headline: str({ minLength: 1, maxLength: limits.headline }),
  summary: str({ minLength: 1, maxLength: limits.summary }),
  actionItems: arr(str({ minLength: 1, maxLength: limits.action }), { maxItems: limits.actions }),
})

function field(value: unknown, limit: number): value is string {
  return typeof value === 'string' && value.length <= limit && !!value.trim() && !value.includes('\0')
}

export function parseStructuredAnswer(value: unknown): StructuredAnswer | undefined {
  if (!value || typeof value !== 'object') return
  const { headline, summary, actionItems } = value as Partial<StructuredAnswer>
  if (!field(headline, limits.headline) || !field(summary, limits.summary) || !Array.isArray(actionItems) ||
      actionItems.length > limits.actions || !actionItems.every(item => field(item, limits.action))) return
  return { headline, summary, actionItems }
}

export function structuredAnswerFromText(text: string): StructuredAnswer | undefined {
  if (text.length > 16_000) return
  try { return parseStructuredAnswer(JSON.parse(text)) } catch { return }
}

export function endsWithStructuredOutput(messages: readonly Message[]): boolean {
  const result = messages.at(-1)
  const assistant = messages.at(-2)
  if (result?.role !== 'toolResult' || result.isError || result.toolName !== structuredOutputToolName ||
      assistant?.role !== 'assistant' || assistant.stopReason !== 'toolUse') return false
  const calls = assistant.content.filter(part => part.type === 'toolCall')
  return calls.length === 1 && calls[0]?.id === result.toolCallId && calls[0].name === structuredOutputToolName
}

export function structuredAnswerMarkdown(answer: StructuredAnswer): string {
  const json = JSON.stringify(answer, null, 2)
  const fence = '`'.repeat(Math.max(2, ...(json.match(/`+/g) ?? []).map(value => value.length)) + 1)
  return `${fence}json\n${json}\n${fence}`
}

export function registerStructuredOutput(pi: PiBrowserExtensionAPI) {
  let latest: StructuredAnswer | undefined
  const restore = (messages: readonly Message[]) => {
    latest = undefined
    for (let index = messages.length - 1; index >= 0; index--) {
      const message = messages[index]
      if (message?.role !== 'toolResult' || message.isError || message.toolName !== structuredOutputToolName) continue
      const content = message.content[0]
      const answer = parseStructuredAnswer(message.details) ?? (content?.type === 'text' && structuredAnswerFromText(content.text))
      if (answer) {
        latest = answer
        break
      }
    }
  }
  pi.on('session_start', restore)
  pi.on('session_tree', restore)
  pi.on('tool_call', ({ input }) => {
    if (!parseStructuredAnswer(input)) return { block: true, reason: '请提供标题、摘要及有效的下一步事项。' }
  })
  pi.on('tool_result', event => {
    if (event.isError) return
    const answer = parseStructuredAnswer(event.details)
    if (!answer) return
    latest = answer
    return {
      content: [{ type: 'text', text: JSON.stringify(answer) }],
      structuredContent: { ...answer },
    }
  })
  pi.registerTool({
    name: structuredOutputToolName,
    label: '交付结构化答复',
    description: 'Return the final structured answer when the user asks for a machine-readable summary with a headline, summary and action items. Use as the sole last tool after any other work is complete. The tool result is the answer.',
    parameters: schema,
    replay: 'safe',
    executionMode: 'sequential',
    async execute(_id, answer, signal) {
      signal?.throwIfAborted()
      return {
        content: [{ type: 'text', text: `Saved structured output: ${answer.headline}` }],
        details: answer,
        terminate: true,
      }
    },
  })
  pi.registerCommand(structuredCommand.name, {
    description: structuredCommand.description,
    handler: () => ({ kind: 'structured-answer', answer: latest }),
  })
}
