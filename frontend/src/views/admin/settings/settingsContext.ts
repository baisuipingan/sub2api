import { inject, provide, type InjectionKey } from 'vue'
import type { AdminGroup } from '@/types'

export interface DefaultSubscriptionGroupOption {
  value: number
  label: string
  description: string | null
  platform: AdminGroup['platform']
  subscriptionType: AdminGroup['subscription_type']
  rate: number
  [key: string]: unknown
}

export const SETTINGS_CONTEXT_KEY: InjectionKey<Record<string, any>> = Symbol('adminSettingsContext')

/** 注入管理端系统设置页共享状态与方法上下文 */
export function provideSettingsContext<T extends Record<string, any>>(context: T): T {
  provide(SETTINGS_CONTEXT_KEY, context)
  return context
}

/** 读取管理端系统设置页共享上下文 */
export function useSettingsContext(): Record<string, any> {
  const ctx = inject(SETTINGS_CONTEXT_KEY)
  if (!ctx) {
    throw new Error('useSettingsContext 必须在 SettingsView 上下文中使用')
  }
  return ctx
}
