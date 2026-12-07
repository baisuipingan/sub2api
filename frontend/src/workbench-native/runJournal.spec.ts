import { describe, expect, it } from 'vitest'
import type { NativeRunEvent } from './protocol'
import { appendRunBoundaries, readRunEventPage, readRunUpdates } from './runJournal'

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

  it('archives the old tail and replays ordered pages across the archive boundary', () => {
    const archive: NativeRunEvent[] = []
    const events = Array.from({ length: 262 }, (_, index) => ({
      kind: 'model' as const, itemId: `op-${index}`, state: 'completed' as const,
    }))
    const legacy = appendRunBoundaries(undefined, 'old', events.slice(0, 130))
    const journal = appendRunBoundaries(legacy, 'new', events.slice(130), event => archive.push(event))

    expect(archive.map(event => event.sequence)).toEqual(Array.from({ length: 132 }, (_, index) => index + 3))
    const first = readRunEventPage(journal, 'session', 2, 250, archive.slice(0, 128))
    expect(first).toMatchObject({ sequence: 130, reset: false, more: true })
    expect(first.events).toHaveLength(128)
    expect(first.events.at(-1)?.turnId).toBe('old')
    const second = readRunEventPage(journal, 'session', first.sequence, 250, archive.slice(128))
    expect(second).toMatchObject({ sequence: 250, reset: false })
    expect(second.more).toBeUndefined()
    expect(second.events.map(event => event.sequence)).toEqual(Array.from({ length: 120 }, (_, index) => index + 131))
  })

  it('falls back to the committed snapshot when earlier boundaries were never saved', () => {
    const journal = appendRunBoundaries({ sequence: 128, events: [] }, 'new', [
      { kind: 'turn', itemId: 'new', state: 'running' },
    ])
    expect(readRunEventPage(journal, 'session', 0, 129, [])).toEqual({
      conversationId: 'session', sequence: 129, reset: true, events: [],
    })
  })
})
