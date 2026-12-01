/** Combine browser cancellation scopes on browsers that predate AbortSignal.any. */
export function combineNativeSignals(signals: AbortSignal[]): AbortSignal {
  if (signals.length === 1) return signals[0]!
  if (typeof AbortSignal.any === 'function') return AbortSignal.any(signals)
  const controller = new AbortController()
  const alreadyAborted = signals.find(signal => signal.aborted)
  if (alreadyAborted) {
    controller.abort(alreadyAborted.reason)
    return controller.signal
  }
  const listeners = new Map<AbortSignal, () => void>()
  for (const signal of new Set(signals)) {
    const abort = () => {
      for (const [source, listener] of listeners) source.removeEventListener('abort', listener)
      controller.abort(signal.reason)
    }
    listeners.set(signal, abort)
    signal.addEventListener('abort', abort, { once: true })
  }
  return controller.signal
}
