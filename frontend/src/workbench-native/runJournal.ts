import type { NativeRunBoundary, NativeRunEvent, NativeRunJournal, NativeRunUpdate } from './protocol'

export const runEventPageSize = 128

export function appendRunBoundaries(
  previous: NativeRunJournal | undefined,
  turnId: string,
  boundaries: readonly NativeRunBoundary[],
  archive?: (event: NativeRunEvent) => void,
): NativeRunJournal {
  const sequence = previous?.sequence ?? 0
  const events = [...(previous?.events ?? []),
    ...boundaries.map((boundary, index) => ({ ...boundary, turnId, sequence: sequence + index + 1 })),
  ]
  if (archive) for (const event of events.slice(0, -runEventPageSize)) archive(event)
  return { sequence: sequence + boundaries.length, events: events.slice(-runEventPageSize) }
}

export function readRunUpdates(journal: NativeRunJournal, conversationId: string, after: number): NativeRunUpdate {
  const { events, sequence } = journal
  const reset = !Number.isSafeInteger(after) || after < (events[0]?.sequence ?? 1) - 1 || after > sequence
  return { conversationId, sequence, reset, events: reset ? [] : events.filter(event => event.sequence > after) }
}

export function readRunEventPage(
  journal: NativeRunJournal,
  conversationId: string,
  after: number,
  through: number,
  archived: NativeRunEvent[],
): NativeRunUpdate {
  const sequence = Math.min(after + runEventPageSize, through)
  const events = [...archived, ...journal.events.filter(event => event.sequence > after && event.sequence <= sequence)]
  if (events.length !== sequence - after || events.some((event, index) => event.sequence !== after + index + 1)) {
    return { conversationId, sequence: through, reset: true, events: [] }
  }
  return { conversationId, sequence, reset: false, events, ...(sequence < through && { more: true }) }
}
