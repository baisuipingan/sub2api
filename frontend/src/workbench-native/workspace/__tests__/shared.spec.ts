import { afterEach, describe, expect, it, vi } from 'vitest'
import type { NativeWorkspace } from '../index'

const { openMock } = vi.hoisted(() => ({ openMock: vi.fn() }))

vi.mock('../index', () => ({
  openNativeWorkspace: openMock,
}))

import {
  acquireSharedNativeWorkspace,
  resetSharedNativeWorkspacesForTesting,
  withSharedNativeWorkspace,
} from '../shared'

function makeFakeWorkspace(id: number): NativeWorkspace & { close: ReturnType<typeof vi.fn> } {
  return {
    close: vi.fn(),
    __id: id,
  } as unknown as NativeWorkspace & { close: ReturnType<typeof vi.fn> }
}

describe('shared native workspace pool', () => {
  afterEach(() => {
    resetSharedNativeWorkspacesForTesting()
    openMock.mockReset()
  })

  it('同一账号并发获取共享同一个工作区并在最后一次释放时关闭', async () => {
    const fake = makeFakeWorkspace(1)
    openMock.mockResolvedValueOnce(fake)

    const [leaseA, leaseB] = await Promise.all([
      acquireSharedNativeWorkspace(42),
      acquireSharedNativeWorkspace(42),
    ])

    expect(openMock).toHaveBeenCalledTimes(1)
    expect(leaseA.workspace).toBe(fake)
    expect(leaseB.workspace).toBe(fake)

    // 幂等释放第一个租约时不会关闭底层连接
    leaseA.release()
    leaseA.release()
    expect(fake.close).not.toHaveBeenCalled()

    // 释放最后一个租约后真正关闭底层连接
    leaseB.release()
    expect(fake.close).toHaveBeenCalledTimes(1)
  })

  it('withSharedNativeWorkspace 在已有租约时零开销复用并正确保持计数', async () => {
    const fake = makeFakeWorkspace(2)
    openMock.mockResolvedValueOnce(fake)

    const longLived = await acquireSharedNativeWorkspace(99)
    const result = await withSharedNativeWorkspace(99, async ws => {
      expect(ws).toBe(fake)
      return 'ok'
    })

    expect(result).toBe('ok')
    expect(openMock).toHaveBeenCalledTimes(1)
    expect(fake.close).not.toHaveBeenCalled()

    longLived.release()
    expect(fake.close).toHaveBeenCalledTimes(1)
  })
})
