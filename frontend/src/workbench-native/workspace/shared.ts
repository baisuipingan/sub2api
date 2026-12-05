import { openNativeWorkspace, type NativeWorkspace } from './index'

/**
 * 按账号（userId）引用计数复用的共享工作区句柄。
 * 避免侧栏、对话主视图、项目弹窗、文件库和 Worker 回调各自重复打开
 * IndexedDB、OPFS 句柄与 BroadcastChannel。
 */
export interface SharedNativeWorkspaceLease {
  readonly workspace: NativeWorkspace
  /** 幂等释放当前引用；当该账号引用计数归零时真正关闭底层连接。 */
  release: () => void
}

interface PoolEntry {
  promise: Promise<NativeWorkspace>
  workspace?: NativeWorkspace
  refs: number
  abandoned: boolean
}

const pool = new Map<number, PoolEntry>()

/**
 * 获取指定账号的共享 NativeWorkspace 租约。
 * 同一账号并发或连续获取将复用同一个底层实例，调用方负责在卸载或结束时调用 `release()`。
 */
export async function acquireSharedNativeWorkspace(userId: number): Promise<SharedNativeWorkspaceLease> {
  let entry = pool.get(userId)
  if (!entry || entry.abandoned) {
    const created: PoolEntry = {
      promise: openNativeWorkspace(userId).then(
        opened => {
          created.workspace = opened
          if (created.abandoned || created.refs <= 0) {
            if (pool.get(userId) === created) pool.delete(userId)
            opened.close()
          }
          return opened
        },
        error => {
          if (pool.get(userId) === created) pool.delete(userId)
          throw error
        },
      ),
      refs: 0,
      abandoned: false,
    }
    pool.set(userId, created)
    entry = created
  }

  entry.refs += 1
  const currentEntry = entry
  let released = false

  const release = () => {
    if (released) return
    released = true
    currentEntry.refs -= 1
    if (currentEntry.refs <= 0) {
      currentEntry.abandoned = true
      if (pool.get(userId) === currentEntry) pool.delete(userId)
      currentEntry.workspace?.close()
      currentEntry.workspace = undefined
    }
  }

  try {
    const workspace = await currentEntry.promise
    if (released) {
      return { workspace, release }
    }
    return { workspace, release }
  } catch (error) {
    release()
    throw error
  }
}

/**
 * 在共享工作区租约内执行一次性异步操作，并在结束时自动释放引用。
 * 当侧栏或对话页已持有该账号连接时，零开销复用现有连接。
 */
export async function withSharedNativeWorkspace<T>(
  userId: number,
  action: (workspace: NativeWorkspace) => Promise<T>,
): Promise<T> {
  const lease = await acquireSharedNativeWorkspace(userId)
  try {
    return await action(lease.workspace)
  } finally {
    lease.release()
  }
}

/** 仅用于单元测试：强制关闭并清空所有共享工作区缓存。 */
export function resetSharedNativeWorkspacesForTesting() {
  for (const entry of pool.values()) {
    entry.abandoned = true
    entry.workspace?.close()
    entry.workspace = undefined
  }
  pool.clear()
}
