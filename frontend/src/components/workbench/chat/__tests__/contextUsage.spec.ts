import { describe, expect, it } from 'vitest'
import type { AssistantMessage, Message } from '@earendil-works/pi-ai'
import type { NativePresentedTurn } from '@/workbench-native/presentation'
import { buildContextHandoffPrompt, computeNativeContextUsage } from '../contextUsage'

function makeAssistant(usage: AssistantMessage['usage'], text = '完成'): AssistantMessage {
  return {
    role: 'assistant',
    api: 'openai-responses',
    provider: 'openai',
    model: 'gpt-6.2-sol',
    stopReason: 'stop',
    timestamp: 100,
    content: [{ type: 'text', text }],
    usage,
  }
}

describe('contextUsage', () => {
  it('优先使用最近一步上游真实 usage 并累加后续新增消息与草稿', () => {
    const messages: Message[] = [
      { role: 'user', content: '帮我写一个番茄钟', timestamp: 1 },
      makeAssistant({
        input: 20_000,
        cacheRead: 60_000,
        cacheWrite: 0,
        output: 4_000,
        totalTokens: 84_000,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
      }),
      { role: 'user', content: '继续优化音效', timestamp: 200 },
    ]
    const result = computeNativeContextUsage({
      model: { id: 'gpt-6.2-sol', context_window: 128_000, default_max_output_tokens: 16_000 },
      messages,
      turns: [],
      draft: '增加音量滑块',
      canCompact: true,
    })

    expect(result).toBeDefined()
    expect(result?.source).toBe('usage')
    expect(result?.limitTokens).toBe(112_000)
    expect(result?.inputTokens).toBe(80_000)
    expect(result?.cacheReadTokens).toBe(60_000)
    expect(result?.outputTokens).toBe(4_000)
    expect(result?.usedTokens).toBeGreaterThan(84_000)
    expect(result?.percent).toBeGreaterThan(75)
    expect(result?.canCompact).toBe(true)
  })

  it('无真实 usage 时平滑回退为基于轮次文本的估算模式', () => {
    const turns: NativePresentedTurn[] = [
      {
        id: 't-1',
        user: { role: 'user', content: '生成贪吃蛇游戏', timestamp: 1 },
        attachments: [],
        references: [],
        items: [
          {
            kind: 'assistant',
            id: 'a-1',
            placement: 'answer',
            message: makeAssistant({
              input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
              cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
            }, '已生成 snake.html'),
          },
        ],
      },
    ]
    const result = computeNativeContextUsage({
      model: { id: 'deepseek-v4.1-flash', context_window: 128_000 },
      messages: [],
      turns,
      draft: '',
      canCompact: true,
    })

    expect(result?.source).toBe('estimate')
    expect(result?.usedTokens).toBeGreaterThanOrEqual(1800)
    expect(result?.limitTokens).toBe(128_000)
  })

  it('提炼结构化状态交接摘要时保留目标、计划、文件与近期结论', () => {
    const turns: NativePresentedTurn[] = [
      {
        id: 't-1',
        user: { role: 'user', content: '做一个番茄钟网页', timestamp: 1 },
        attachments: [],
        references: [],
        plan: [
          { description: '搭建界面与倒计时逻辑', status: 'completed' },
          { description: '补齐 WebAudio 音效与本地记录', status: 'in_progress' },
        ],
        items: [
          {
            kind: 'assistant',
            id: 'a-1',
            placement: 'answer',
            message: makeAssistant({
              input: 100, output: 50, cacheRead: 0, cacheWrite: 0, totalTokens: 150,
              cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
            }, '已完成基础倒计时页面 pomodoro.html。'),
          },
        ],
      },
    ]

    const prompt = buildContextHandoffPrompt({
      title: '番茄钟专注网页',
      goal: {
        id: 'g-1',
        revision: 1,
        objective: '完成可离线运行的番茄钟网页',
        acceptance: '自定义时长、音效提醒、今日专注记录全部可用',
        status: 'active',
        updatedAt: '2026-12-05T00:00:00Z',
      },
      turns,
      fileNames: ['pomodoro.html', 'pomodoro.html'],
    })

    expect(prompt).toContain('番茄钟专注网页')
    expect(prompt).toContain('完成可离线运行的番茄钟网页')
    expect(prompt).toContain('[已完成] 搭建界面与倒计时逻辑')
    expect(prompt).toContain('[进行中] 补齐 WebAudio 音效与本地记录')
    expect(prompt).toContain('- pomodoro.html')
    expect(prompt).toContain('已完成基础倒计时页面 pomodoro.html')
  })
})
