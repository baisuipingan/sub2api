import type { ChatStatus, WorkbenchImageModel } from '@/types/workbenchChat'

export const nativeImageGenPluginId = 'builtin-imagegen'

const imageGenStoragePrefix = 'hahacode-workbench-imagegen-v1:'

export type WorkbenchImageDefaultQuality = 'auto' | 'low' | 'medium' | 'high'
export type WorkbenchImageDefaultSize = 'auto' | 'square' | 'landscape' | 'portrait'

export interface UserImageGenSettings {
  /** 是否开启工作台内建图像生成扩展（默认开启） */
  enabled: boolean
  /** 用户个人默认生图模型 ID；留空表示跟随管理端全局默认 */
  defaultModel: string
  /** 默认生成画质 */
  defaultQuality: WorkbenchImageDefaultQuality
  /** 默认画面比例 */
  defaultSize: WorkbenchImageDefaultSize
}

export interface NativeImageGenPolicy {
  enabled: boolean
  defaultModel: string
  defaultQuality: WorkbenchImageDefaultQuality
  defaultSize: WorkbenchImageDefaultSize
  models: WorkbenchImageModel[]
}

const DEFAULT_USER_IMAGEGEN_SETTINGS: UserImageGenSettings = {
  enabled: true,
  defaultModel: '',
  defaultQuality: 'medium',
  defaultSize: 'auto',
}

function validUserId(userId: number | undefined): userId is number {
  return typeof userId === 'number' && Number.isSafeInteger(userId) && userId > 0
}

function normalizeQuality(value: unknown): WorkbenchImageDefaultQuality {
  return value === 'auto' || value === 'low' || value === 'medium' || value === 'high'
    ? value
    : DEFAULT_USER_IMAGEGEN_SETTINGS.defaultQuality
}

function normalizeSize(value: unknown): WorkbenchImageDefaultSize {
  return value === 'auto' || value === 'square' || value === 'landscape' || value === 'portrait'
    ? value
    : DEFAULT_USER_IMAGEGEN_SETTINGS.defaultSize
}

export function imageGenSettingsStorageKey(userId: number): string {
  return `${imageGenStoragePrefix}${userId}`
}

/** 读取指定账号的个人 ImageGen 扩展配置，缺失或损坏时回退为“默认开启”。 */
export function readUserImageGenSettings(userId?: number): UserImageGenSettings {
  if (!validUserId(userId) || typeof localStorage === 'undefined') {
    return { ...DEFAULT_USER_IMAGEGEN_SETTINGS }
  }
  try {
    const raw = localStorage.getItem(imageGenSettingsStorageKey(userId))
    if (!raw) return { ...DEFAULT_USER_IMAGEGEN_SETTINGS }
    const parsed = JSON.parse(raw) as Partial<UserImageGenSettings> | null
    if (!parsed || typeof parsed !== 'object') {
      return { ...DEFAULT_USER_IMAGEGEN_SETTINGS }
    }
    return {
      enabled: parsed.enabled !== false,
      defaultModel: typeof parsed.defaultModel === 'string' ? parsed.defaultModel.trim() : '',
      defaultQuality: normalizeQuality(parsed.defaultQuality),
      defaultSize: normalizeSize(parsed.defaultSize),
    }
  } catch {
    return { ...DEFAULT_USER_IMAGEGEN_SETTINGS }
  }
}

/** 保存指定账号的个人 ImageGen 扩展配置到 localStorage。 */
export function writeUserImageGenSettings(
  userId: number,
  patch: Partial<UserImageGenSettings>,
): UserImageGenSettings {
  const current = readUserImageGenSettings(userId)
  const next: UserImageGenSettings = {
    enabled: patch.enabled !== undefined ? Boolean(patch.enabled) : current.enabled,
    defaultModel: patch.defaultModel !== undefined ? patch.defaultModel.trim() : current.defaultModel,
    defaultQuality: patch.defaultQuality !== undefined ? normalizeQuality(patch.defaultQuality) : current.defaultQuality,
    defaultSize: patch.defaultSize !== undefined ? normalizeSize(patch.defaultSize) : current.defaultSize,
  }
  if (validUserId(userId) && typeof localStorage !== 'undefined') {
    try {
      localStorage.setItem(imageGenSettingsStorageKey(userId), JSON.stringify(next))
    } catch {
      // 隐私模式或配额受限时忽略存储异常，保留内存态返回值
    }
  }
  return next
}

/**
 * 结合管理端下发的 ChatStatus 与用户个人扩展配置，计算本轮会话实际生效的生图策略。
 * 若用户设置的默认模型已被管理员下线，自动回退到管理端全局默认模型。
 */
export function resolveEffectiveImageGenPolicy(
  userId: number | undefined,
  status: ChatStatus | undefined,
): NativeImageGenPolicy | undefined {
  const models = Array.isArray(status?.image_models) ? status.image_models : []
  if (!status?.image_enabled || !models.length) {
    return undefined
  }
  const prefs = readUserImageGenSettings(userId)
  const allowedIds = new Set(models.map(item => item.id))
  const fallbackModel = status.default_image_model && allowedIds.has(status.default_image_model)
    ? status.default_image_model
    : models[0].id
  const effectiveDefaultModel = prefs.defaultModel && allowedIds.has(prefs.defaultModel)
    ? prefs.defaultModel
    : fallbackModel

  return {
    enabled: prefs.enabled,
    defaultModel: effectiveDefaultModel,
    defaultQuality: prefs.defaultQuality,
    defaultSize: prefs.defaultSize,
    models: structuredClone(models),
  }
}
