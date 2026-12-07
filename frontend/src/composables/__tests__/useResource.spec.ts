import { describe, expect, it } from 'vitest'
import { useResource } from '../useResource'

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (cause: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('useResource', () => {
  it('keeps the previous result while the next request is in flight', async () => {
    let gate = deferred<number>()
    const resource = useResource(() => gate.promise)

    const first = resource.refresh()
    expect(resource.pending.value).toBe(true)
    expect(resource.data.value).toBeNull()
    gate.resolve(1)
    await first
    expect(resource.data.value).toBe(1)
    expect(resource.pending.value).toBe(false)

    gate = deferred<number>()
    const second = resource.refresh()
    expect(resource.pending.value).toBe(true)
    expect(resource.data.value).toBe(1)
    gate.resolve(2)
    await second
    expect(resource.data.value).toBe(2)
  })

  it('ignores a stale response that finishes after a newer request', async () => {
    const gates: Array<ReturnType<typeof deferred<number>>> = []
    const resource = useResource(() => {
      const gate = deferred<number>()
      gates.push(gate)
      return gate.promise
    })

    const first = resource.refresh()
    const second = resource.refresh()
    gates[1].resolve(2)
    await second
    gates[0].resolve(1)
    await first
    expect(resource.data.value).toBe(2)
    expect(resource.pending.value).toBe(false)
  })

  it('keeps the last value when a refresh fails', async () => {
    let gate = deferred<number>()
    const resource = useResource(() => gate.promise)
    const first = resource.refresh()
    gate.resolve(4)
    await first

    gate = deferred<number>()
    const second = resource.refresh()
    gate.reject(new Error('unavailable'))
    await second
    expect(resource.data.value).toBe(4)
    expect(resource.error.value).toBeInstanceOf(Error)
    expect(resource.pending.value).toBe(false)
  })
})
