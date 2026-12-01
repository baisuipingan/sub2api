import { describe, expect, it } from 'vitest'
import { appendRunBoundaries, readRunUpdates } from './runJournal'

describe('conversation run journal', () => {
  it('carries a monotonically increasing cursor across turns starting from a legacy state', () => {
    const first = appendRunBoundaries(undefined, 'turn-1', [
      { kind: 'turn', itemId: 'turn-1', state: 'running' },
      { kind: 'stop', itemId: 'model-1', state: 'requested' },
      { kind: 'turn', itemId: 'turn-1', state: 'stopped' },
    ])
    const second = appendRunBoundaries(first, 'turn-2', [{ kind: 'turn', itemId: 'turn-2', state: 'running' }])
    expect(readRunUpdates(second, 'session', 1)).toMatchObject({ sequence: 4, reset: false, events: [
      { turnId: 'turn-1', sequence: 2, itemId: 'model-1', kind: 'stop' },
      { turnId: 'turn-1', sequence: 3, state: 'stopped' },
      { turnId: 'turn-2', sequence: 4, state: 'running' },
    ] })
    expect(readRunUpdates(second, 'session', 4).events).toEqual([])
  })

  it('serves a reset after pruning and bounds the stored metadata', () => {
    const journal = appendRunBoundaries(undefined, 'turn', Array.from({ length: 131 }, (_, index) => ({
      kind: 'model', itemId: `op-${index}`, state: 'completed',
    })))
    expect(journal.events).toHaveLength(128)
    expect(readRunUpdates(journal, 'session', 1)).toEqual({ conversationId: 'session', sequence: 131, reset: true, events: [] })
    expect(readRunUpdates(journal, 'session', 1000).reset).toBe(true)
    expect(readRunUpdates(journal, 'session', 3).events[0]?.sequence).toBe(4)
  })
})
