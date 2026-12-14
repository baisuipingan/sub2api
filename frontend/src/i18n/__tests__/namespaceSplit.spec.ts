import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import enFull from '../locales/en'
import zhFull from '../locales/zh'
import enCore from '../locales/en/core'
import zhCore from '../locales/zh/core'
import enAdminBundle from '../locales/en/adminBundle'
import zhAdminBundle from '../locales/zh/adminBundle'
import enWorkbenchBundle from '../locales/en/workbenchBundle'
import zhWorkbenchBundle from '../locales/zh/workbenchBundle'
import { ensureLocaleNamespace, i18n, setLocale } from '../index'

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function deepMerge(target: Record<string, unknown>, ...sources: Record<string, unknown>[]): Record<string, unknown> {
  for (const source of sources) {
    for (const [key, value] of Object.entries(source)) {
      const existing = target[key]
      if (isPlainObject(existing) && isPlainObject(value)) {
        target[key] = deepMerge({ ...existing }, value)
      } else {
        target[key] = value
      }
    }
  }
  return target
}

function flattenEntries(value: unknown, prefix = ''): Map<string, string> {
  const result = new Map<string, string>()
  if (!isPlainObject(value)) {
    if (prefix) result.set(prefix, String(value))
    return result
  }
  for (const [key, child] of Object.entries(value)) {
    const path = prefix ? `${prefix}.${key}` : key
    for (const [leafKey, leafVal] of flattenEntries(child, path)) {
      result.set(leafKey, leafVal)
    }
  }
  return result
}

describe('i18n 命名空间拆分校验', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })
  it.each([
    { locale: 'zh', full: zhFull, core: zhCore, adminBundle: zhAdminBundle, workbenchBundle: zhWorkbenchBundle },
    { locale: 'en', full: enFull, core: enCore, adminBundle: enAdminBundle, workbenchBundle: enWorkbenchBundle },
  ])('$locale 核心包 + 管理端包 + 工作台包合并后与全量包完全等价', ({ full, core, adminBundle, workbenchBundle }) => {
    const merged = deepMerge({}, core, adminBundle, workbenchBundle)
    const fullEntries = flattenEntries(full)
    const mergedEntries = flattenEntries(merged)

    expect([...mergedEntries.keys()].sort()).toEqual([...fullEntries.keys()].sort())
    for (const [key, expectedValue] of fullEntries) {
      expect(mergedEntries.get(key)).toBe(expectedValue)
    }
  })

  it('按需合并命名空间与切换语言后均能正确解析嵌套键而不互相覆盖', async () => {
    await setLocale('zh')
    // 核心包已包含用户侧/共享图表复用的 admin.dashboard
    expect(i18n.global.t('admin.dashboard.title')).toBe('管理控制台')

    await ensureLocaleNamespace('admin', 'zh')
    await ensureLocaleNamespace('workbench', 'zh')
    // 幂等重复调用
    await ensureLocaleNamespace('admin', 'zh')

    expect(i18n.global.t('admin.dashboard.title')).toBe('管理控制台')
    expect(i18n.global.t('admin.accounts.title')).toBe('账号管理')
    expect(i18n.global.t('admin.workbenchSettings.imageCapEdit')).toBe(zhFull.admin.workbenchSettings.imageCapEdit)
    expect(i18n.global.t('workbench.sidebar.newChat')).toBe(zhFull.workbench.sidebar.newChat)

    // 切换语言后自动补齐已激活的命名空间
    await setLocale('en')
    expect(i18n.global.t('admin.dashboard.title')).toBe(enFull.admin.dashboard.title)
    expect(i18n.global.t('admin.accounts.title')).toBe(enFull.admin.accounts.title)
    expect(i18n.global.t('admin.workbenchSettings.imageCapEdit')).toBe(enFull.admin.workbenchSettings.imageCapEdit)
    expect(i18n.global.t('workbench.sidebar.newChat')).toBe(enFull.workbench.sidebar.newChat)
  })
})
