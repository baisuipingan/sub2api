import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'

/** 上游模型 ID 规则（与后端一致）：不含空格和通配符 */
export const MODEL_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,191}$/
export const MAX_MODELS = 500

export interface ParsedModels {
  valid: string[]
  invalid: string[]
}

/** 拆分多行或逗号分隔的模型 ID，去重并按规则分为有效和无效两组 */
export function parseModelInput(text: string): ParsedModels {
  const valid: string[] = []
  const invalid: string[] = []
  for (const raw of text.split(/[\s,，;；]+/)) {
    const item = raw.trim()
    if (!item) continue
    const bucket = MODEL_ID_PATTERN.test(item) ? valid : invalid
    if (!bucket.includes(item)) bucket.push(item)
  }
  return { valid, invalid }
}

/** 十进制 GB，与配置单位一致 */
export function formatGb(bytes: number): string {
  const value = Math.max(0, bytes) / 1e9
  if (value === 0) return '0'
  if (value >= 100) return value.toFixed(0)
  if (value >= 0.1) return value.toFixed(1)
  return value.toFixed(2)
}

const SIZE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB']

/** 十进制单位的文件大小，例如 3.2 MB、10 GB */
export function formatSize(bytes: number): string {
  let value = Math.max(0, bytes || 0)
  let unit = 0
  while (value >= 1000 && unit < SIZE_UNITS.length - 1) {
    value /= 1000
    unit++
  }
  const text = unit === 0 ? String(Math.round(value)) : value.toFixed(value >= 100 ? 0 : 1).replace(/\.0$/, '')
  return `${text} ${SIZE_UNITS[unit]}`
}

export function formatDuration(totalSeconds: number): string {
  if (!Number.isFinite(totalSeconds) || totalSeconds < 0) return '-'
  const seconds = Math.round(totalSeconds)
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = seconds % 60
  if (h > 0) return `${h}h ${String(m).padStart(2, '0')}m`
  if (m > 0) return `${m}m ${String(s).padStart(2, '0')}s`
  return `${s}s`
}

/** 采集文件按北京时间归档，日期筛选默认取北京时间的今天 */
export function beijingToday(now: Date = new Date()): string {
  return new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(now)
}

export function percent(part: number, whole: number): number {
  if (!whole || whole <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((part / whole) * 100)))
}

interface ErrorReporterDeps {
  t: (key: string) => string
  showError: (message: string) => void
  onConflict: () => void
}

/** 统一处理操作失败：取消二次验证静默，无法验证时提示，版本冲突交给页面横幅 */
export function createErrorReporter({ t, showError, onConflict }: ErrorReporterDeps) {
  return function reportActionError(error: unknown, fallbackKey: string) {
    if (isStepUpCancelled(error)) return
    if (isStepUpBlocked(error)) {
      const key = stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled'
      showError(t(key))
      return
    }
    if (extractApiErrorCode(error) === 'RAWDATA_CONFIG_CONFLICT') {
      onConflict()
      return
    }
    showError(extractApiErrorMessage(error, t(fallbackKey)))
  }
}

export type ReportActionError = ReturnType<typeof createErrorReporter>
