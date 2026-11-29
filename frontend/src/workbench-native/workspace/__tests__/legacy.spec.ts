import { describe, expect, it } from 'vitest'
import type { ChatArtifact, ChatMessage, ChatRun } from '@/types/workbenchChat'
import { LegacyMigrationBusyError, projectLegacyCompletedHistory } from '../legacy'

const conversation = '8f56b845-412b-4cdd-82bd-6b250df4f259'
const version = '513cc736-0fe7-4b00-b71b-c99efb0908d7'
const deleted = 'abfcf3a8-2402-439d-8e76-9e295ac9fa0a'
const artifact: ChatArtifact = {
  id: '90381be8-05f7-4909-a329-b8d66668c754', version_id: version,
  name: '预算.xlsx', mime: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', bytes: 100,
}

function run(id: string, order: number, values: Partial<ChatRun> = {}): ChatRun {
  const date = new Date(order * 1000).toISOString()
  return { id, conversation_id: conversation, model: 'GPT', created_at: date, updated_at: date, status: 'completed', ...values }
}

function message(runId: string, sequence: number, role: ChatMessage['role'], content: ChatMessage['content']): ChatMessage {
  return { id: `${sequence}`, conversation_id: conversation, run_id: runId, role, sequence, content, created_at: new Date(sequence * 1000).toISOString() }
}

describe('legacy workbench import', () => {
  it('places the explicitly selected regeneration in its original turn and preserves immutable file references', () => {
    const runs = [run('first', 1), run('second', 2, { selected: true }), run('regenerated', 3, { regeneration_of: 'first', selected: true, artifacts: [artifact] })]
    const messages = [
      message('regenerated', 8, 'assistant', { text: '新的答复', citations: [{ id: 'cite', title: '资料' }] }),
      message('first', 1, 'user', { text: '编辑文件', artifacts: [artifact] }),
      message('second', 4, 'assistant', '继续的答复'),
      message('first', 2, 'assistant', '原始答复'),
      message('regenerated', 7, 'user', '重试相同问题'),
      message('second', 3, 'user', '继续'),
      message('second', 5, 'system', '旧系统指令'),
    ]
    const imported = projectLegacyCompletedHistory({ runs, messages })
    expect(imported.checkpoint.messages.map(message => message.content)).toEqual([
      '编辑文件', [{ type: 'text', text: '新的答复' }], '继续', [{ type: 'text', text: '继续的答复' }],
    ])
    expect(imported.turns[0]).toEqual({
      sourceRunId: 'first', selectedRunId: 'regenerated', completedAlternatives: ['first'], citations: [{ id: 'cite', title: '资料' }],
    })
    expect(imported.files).toEqual([expect.objectContaining({
      resourceId: artifact.id, versionId: artifact.version_id, uses: [
        { runId: 'regenerated', role: 'input' }, { runId: 'regenerated', role: 'output' },
      ],
    })])
    expect(imported.checkpoint).toMatchObject({ modelCalls: 0, toolCalls: 0, status: 'completed' })
    expect(imported.checkpoint.pending).toBeUndefined()
  })

  it('respects removed artifacts and skips an incomplete selected turn without replacing it', () => {
    const runs = [
      run('old', 1), run('partial', 2, { regeneration_of: 'old', selected: true, status: 'partially_completed' }),
      run('complete', 3, { selected: true, artifacts: [] }),
    ]
    const messages = [
      message('old', 1, 'user', '旧问题'), message('old', 2, 'assistant', '旧答复'),
      message('partial', 3, 'user', '重试'), message('partial', 4, 'assistant', '不完整的答复'),
      message('complete', 5, 'user', '完成的问题'),
      message('complete', 6, 'assistant', { text: '完成的答复', artifacts: [{ ...artifact, version_id: deleted }] }),
    ]
    const imported = projectLegacyCompletedHistory({ runs, messages })
    expect(imported.turns.map(turn => turn.selectedRunId)).toEqual(['complete'])
    expect(imported.files).toEqual([])
  })

  it('requires legacy work to finish before importing', () => {
    for (const status of ['queued', 'running', 'recovering', 'waiting_user', 'needs_confirmation'] as const) {
      expect(() => projectLegacyCompletedHistory({ runs: [run('pending', 1, { status })], messages: [] })).toThrow(LegacyMigrationBusyError)
    }
  })
})
