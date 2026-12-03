import type { StreamFn } from '@earendil-works/pi-agent-core'
import type { Model } from '@earendil-works/pi-ai'
import { cancelModelOperation, createModelFetch, type NativeModelOperation } from './modelTransport'
import { streamNativeResponses } from './responses'

interface DelegatedModelsOptions {
  model: Model<'openai-responses'>
  token(): string
  refreshToken(failed: string): Promise<string | undefined>
  record(operation: NativeModelOperation, previous?: NativeModelOperation): Promise<void>
  settled(id: string, state: 'completed' | 'failed' | 'stopped' | 'unknown'): Promise<void>
}

export function createDelegatedModels(options: DelegatedModelsOptions) {
  const unresolved = new Map<string, string>()
  const completions = new Map<string, Promise<void>>()
  const cancelled = async (id: string) => {
    const status = await cancelModelOperation(id, options.token(), options.refreshToken).catch(() => undefined)
    if (status === undefined) return false
    await options.settled(id, status === 'succeeded' ? 'completed' : status === 'cancelled' ? 'stopped' : status)
    return true
  }
  return {
    async stream(childId: string, _step: number, _model: Parameters<StreamFn>[0], context: Parameters<StreamFn>[1],
      requestOptions?: Parameters<StreamFn>[2]) {
      await completions.get(childId)
      requestOptions?.signal?.throwIfAborted()
      let operation: NativeModelOperation | undefined
      const stream = streamNativeResponses(options.model, context, requestOptions, createModelFetch({
        sessionToken: options.token(), sessionId: childId, transientInput: true, refreshToken: options.refreshToken,
        async save(next) {
          requestOptions?.signal?.throwIfAborted()
          await options.record(next, operation)
          operation = next
          unresolved.set(childId, next.id)
        },
      }))
      const complete = stream.result().then(async message => {
        if (!operation || message.stopReason === 'aborted' || message.stopReason === 'error') return
        await options.settled(operation.id, 'completed')
        if (unresolved.get(childId) === operation.id) unresolved.delete(childId)
      }).catch(() => undefined)
      completions.set(childId, complete)
      return stream
    },
    async settle(childId: string) {
      await completions.get(childId)
      completions.delete(childId)
      const id = unresolved.get(childId)
      if (!id) return
      if (await cancelled(id) && unresolved.get(childId) === id) unresolved.delete(childId)
    },
    reconcile(id: string) { return cancelled(id) },
  }
}
