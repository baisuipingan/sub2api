import { afterEach, expect, it, vi } from 'vitest'
import { createNativeAccountOutbox } from '../accountOutbox'

const mocks = vi.hoisted(() => ({
  open: vi.fn(),
  sync: vi.fn(),
  delivery: vi.fn(),
}))
vi.mock('../index', () => ({ openNativeWorkspace: mocks.open }))
vi.mock('../conversationSync', () => ({ createNativeConversationSync: mocks.sync }))
vi.mock('../deliveries', () => ({ createNativeDeliveries: mocks.delivery }))

afterEach(() => {
  localStorage.removeItem('auth_token')
  vi.resetAllMocks()
})

it('keeps flushing the account after leaving a conversation and stops on sign out', async () => {
  let observe: ((event: { type: string }) => void) | undefined
  const unobserve = vi.fn()
  const workspace = { close: vi.fn(), observe: vi.fn(handler => { observe = handler; return unobserve }) }
  const sync = { close: vi.fn(), flush: vi.fn(async () => {}) }
  const delivery = { flush: vi.fn(async () => {}) }
  localStorage.setItem('auth_token', `header.${btoa(JSON.stringify({ user_id: 42 }))}.signature`)
  mocks.open.mockResolvedValue(workspace)
  mocks.sync.mockReturnValue(sync)
  mocks.delivery.mockReturnValue(delivery)

  const outbox = createNativeAccountOutbox(42)
  try {
    await outbox.flush()
    expect(delivery.flush).toHaveBeenNthCalledWith(1, {
      signal: expect.any(AbortSignal), retry: true, retryFailed: false,
    })
    observe?.({ type: 'conversation-outbox' })
    await vi.waitFor(() => expect(sync.flush).toHaveBeenCalledTimes(2))
    await vi.waitFor(() => expect(delivery.flush).toHaveBeenCalledTimes(2))
    window.dispatchEvent(new Event('online'))
    await vi.waitFor(() => expect(sync.flush).toHaveBeenCalledTimes(3))
  } finally {
    outbox.close()
  }
  expect(unobserve).toHaveBeenCalledOnce()
  expect(sync.close).toHaveBeenCalledOnce()
  expect(workspace.close).toHaveBeenCalledOnce()
  window.dispatchEvent(new Event('online'))
  await outbox.flush()
  expect(sync.flush).toHaveBeenCalledTimes(3)
})
