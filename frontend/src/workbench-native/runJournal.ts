import type { NativeRunBoundary, NativeRunJournal, NativeRunUpdate } from './protocol'

const retainedEvents = 128

export function appendRunBoundaries(previous: NativeRunJournal | undefined, turnId: string, boundaries: readonly NativeRunBoundary[]): NativeRunJournal {
  const sequence = previous?.sequence ?? 0
  return { sequence: sequence + boundaries.length, events: [...(previous?.events ?? []),
    ...boundaries.map((boundary, index) => ({ ...boundary, turnId, sequence: sequence + index + 1 })),
  ].slice(-retainedEvents) }
}

export function readRunUpdates(journal: NativeRunJournal, conversationId: string, after: number): NativeRunUpdate {
  const { events, sequence } = journal
  const reset = !Number.isSafeInteger(after) || after < (events[0]?.sequence ?? 1) - 1 || after > sequence
  return { conversationId, sequence, reset, events: reset ? [] : events.filter(event => event.sequence > after) }
}
