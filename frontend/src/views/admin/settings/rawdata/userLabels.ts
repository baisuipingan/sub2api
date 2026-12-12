import { reactive } from 'vue'
import { adminAPI } from '@/api/admin'
import type { AdminUser } from '@/types'

export interface UserLabel {
  id: number
  email: string
  username: string
  /** 按 ID 查询失败（例如用户已被删除） */
  missing: boolean
}

/** 已排除用户的名字缓存：列表接口返回的用户直接记下，其余按 ID 补查 */
export function createUserLabels() {
  const labels = reactive(new Map<number, UserLabel>())
  const inflight = new Map<number, Promise<void>>()

  function remember(users: Pick<AdminUser, 'id' | 'email' | 'username'>[]) {
    for (const user of users) {
      labels.set(user.id, { id: user.id, email: user.email ?? '', username: user.username ?? '', missing: false })
    }
  }

  function fetchOne(id: number): Promise<void> {
    const existing = inflight.get(id)
    if (existing) return existing
    const request = adminAPI.users
      .getById(id, true)
      .then(user => remember([user]))
      .catch(() => {
        labels.set(id, { id, email: '', username: '', missing: true })
      })
      .finally(() => inflight.delete(id))
    inflight.set(id, request)
    return request
  }

  async function resolve(ids: number[]) {
    await Promise.all(ids.filter(id => !labels.has(id)).map(fetchOne))
  }

  function display(id: number): string {
    const label = labels.get(id)
    return label?.email || label?.username || `#${id}`
  }

  return { labels, remember, resolve, display }
}

export type UserLabels = ReturnType<typeof createUserLabels>
