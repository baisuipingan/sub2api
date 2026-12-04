import { describe, expect, it } from 'vitest'
import router from '@/router'
import { pageStateKey } from '../pageStateKey'

describe('app shell routing', () => {
  it('keeps the product shell mounted across console and workbench pages', () => {
    expect(router.resolve('/dashboard').matched.map((record) => record.name)).toEqual(['AppShell', 'Dashboard'])
    expect(router.resolve('/admin/users').matched.map((record) => record.name)).toEqual(['AppShell', 'AdminUsers'])
    expect(router.resolve('/workbench/files').matched.map((record) => record.name)).toEqual(['AppShell', 'WorkbenchFiles'])
    expect(router.resolve('/workbench/files').meta.shell).toBe('immersive')
    expect(router.resolve('/workbench/native/conversation-1').meta.shell).toBe('immersive')
    expect(router.resolve('/admin/workbench').meta.shell).toBeUndefined()
    expect(router.resolve('/docs/batch-image').name).toBe('BatchImageGuide')
    expect(router.resolve('/docs/batch-image').matched[0]?.name).toBe('AppShell')
    expect(router.getRoutes().find((record) => record.name === 'RootRedirect')?.redirect).toBe('/home')
  })

  it('leaves auth, public, popup, and fullscreen pages outside the shell', () => {
    for (const path of ['/login', '/home', '/setup', '/model-plaza', '/payment/result', '/payment/stripe', '/payment/stripe-popup', '/admin/ops', '/key-usage']) {
      expect(router.resolve(path).matched.some((record) => record.name === 'AppShell'), path).toBe(false)
    }
    expect(router.resolve('/missing-page').name).toBe('NotFound')
    expect(router.resolve('/missing-page').matched.some((record) => record.name === 'AppShell')).toBe(false)
  })

  it('treats a query change as the same page and a conversation change as the same chat', () => {
    const usage = router.resolve({ name: 'AdminUsage', query: { user_id: '7' } })
    const usageAgain = router.resolve({ name: 'AdminUsage', query: { user_id: '8', start_date: '2026-12-01' } })
    expect(pageStateKey(usage)).toBe(pageStateKey(usageAgain))

    const firstChat = router.resolve({ name: 'NativeWorkbenchChat', params: { conversationId: 'one' } })
    const secondChat = router.resolve({ name: 'NativeWorkbenchChat', params: { conversationId: 'two' } })
    expect(pageStateKey(firstChat)).toBe('NativeWorkbenchChat')
    expect(pageStateKey(firstChat)).toBe(pageStateKey(secondChat))

    const firstPage = router.resolve({ name: 'CustomPage', params: { id: 'guide' } })
    const secondPage = router.resolve({ name: 'CustomPage', params: { id: 'pricing' } })
    expect(pageStateKey(firstPage)).not.toBe(pageStateKey(secondPage))
  })
})
