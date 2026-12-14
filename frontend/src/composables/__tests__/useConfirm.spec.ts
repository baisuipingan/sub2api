import { afterEach, describe, expect, it } from 'vitest'
import { confirmState, resolveConfirm, useConfirm } from '../useConfirm'

describe('useConfirm', () => {
  afterEach(() => {
    resolveConfirm(false)
  })

  it('确认与取消分别返回 true 和 false 并更新弹窗状态', async () => {
    const { confirm } = useConfirm()

    const yesPromise = confirm({
      title: '删除确认',
      message: '确定删除该记录吗？',
      danger: true,
    })
    expect(confirmState.open).toBe(true)
    expect(confirmState.title).toBe('删除确认')
    expect(confirmState.message).toBe('确定删除该记录吗？')
    expect(confirmState.danger).toBe(true)

    resolveConfirm(true)
    await expect(yesPromise).resolves.toBe(true)
    expect(confirmState.open).toBe(false)

    const noPromise = confirm('仅消息提示')
    expect(confirmState.open).toBe(true)
    expect(confirmState.message).toBe('仅消息提示')
    resolveConfirm(false)
    await expect(noPromise).resolves.toBe(false)
    expect(confirmState.open).toBe(false)
  })

  it('连发确认时自动取消前序未决 Promise 防止悬挂', async () => {
    const { confirm } = useConfirm()

    const first = confirm('第一次')
    const second = confirm('第二次')

    await expect(first).resolves.toBe(false)
    expect(confirmState.open).toBe(true)
    expect(confirmState.message).toBe('第二次')

    resolveConfirm(true)
    await expect(second).resolves.toBe(true)
  })
})
