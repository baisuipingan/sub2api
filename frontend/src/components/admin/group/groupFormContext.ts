import { inject, provide, type InjectionKey } from 'vue'

export const GROUP_FORM_CONTEXT_KEY: InjectionKey<Record<string, any>> = Symbol('adminGroupFormContext')

/** 注入分组新建/编辑弹窗共享上下文 */
export function provideGroupFormContext<T extends Record<string, any>>(context: T): T {
  provide(GROUP_FORM_CONTEXT_KEY, context)
  return context
}

/** 读取分组新建/编辑弹窗共享上下文 */
export function useGroupFormContext(): Record<string, any> {
  const ctx = inject(GROUP_FORM_CONTEXT_KEY)
  if (!ctx) {
    throw new Error('useGroupFormContext 必须在 GroupsView 上下文中使用')
  }
  return ctx
}
