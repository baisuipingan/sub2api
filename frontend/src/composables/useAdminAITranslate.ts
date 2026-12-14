import { ref } from 'vue'
import { settingsAPI, type AdminAITranslateRequest } from '@/api/admin/settings'

// 模块级共享状态：整个管理端共享一次配置探针结果，保存设置后可即时刷新按钮可见性
const aiTranslateEnabled = ref(false)
const aiTranslateLoaded = ref(false)
let inflightStatusPromise: Promise<boolean> | null = null

/**
 * 懒加载 AI 翻译助手启用状态（仅在表单挂载了带 translateContext 的双语字段时触发一次）
 */
export async function ensureAITranslateStatus(force = false): Promise<boolean> {
  if (!force && aiTranslateLoaded.value) {
    return aiTranslateEnabled.value
  }
  if (!force && inflightStatusPromise) {
    return inflightStatusPromise
  }
  if (typeof settingsAPI.getAITranslateConfig !== 'function') {
    aiTranslateEnabled.value = false
    aiTranslateLoaded.value = true
    return false
  }

  inflightStatusPromise = settingsAPI
    .getAITranslateConfig()
    .then((cfg) => {
      aiTranslateEnabled.value = Boolean(cfg?.enabled)
      aiTranslateLoaded.value = true
      return aiTranslateEnabled.value
    })
    .catch(() => {
      // 探针失败时不阻断页面交互，也不重复打扰管理员
      aiTranslateLoaded.value = true
      return aiTranslateEnabled.value
    })
    .finally(() => {
      inflightStatusPromise = null
    })

  return inflightStatusPromise
}

/** 保存 AI 翻译配置后同步更新全局状态 */
export function setAITranslateEnabled(enabled: boolean): void {
  aiTranslateEnabled.value = Boolean(enabled)
  aiTranslateLoaded.value = true
}

/** 重置 AI 翻译加载状态（供组件单测清理模块缓存） */
export function resetAITranslateStatus(): void {
  aiTranslateEnabled.value = false
  aiTranslateLoaded.value = false
  inflightStatusPromise = null
}

/** 调用后端代理执行管理端文案翻译 */
export async function translateFieldText(payload: AdminAITranslateRequest): Promise<string> {
  if (typeof settingsAPI.translateContent !== 'function') {
    throw new Error('AI translate API unavailable')
  }
  const res = await settingsAPI.translateContent(payload)
  return res.translated_text
}

/** 返回响应式的 AI 翻译状态与操作集合 */
export function useAdminAITranslate() {
  return {
    aiTranslateEnabled,
    aiTranslateLoaded,
    ensureAITranslateStatus,
    setAITranslateEnabled,
    translateFieldText,
  }
}
