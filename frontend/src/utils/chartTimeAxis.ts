const WALL_TIME = /^(\d{4}-\d{2}-\d{2})[ T](\d{2}):(\d{2})(?::(\d{2}))?(?:\.\d+)?(Z|[+-]\d{2}:?\d{2})?$/

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

function hasExplicitTime(label: string): boolean {
  return /[ T]\d{2}:\d{2}/.test(label)
}

function parseChartTime(label: string): Date | null {
  const trimmed = label.trim()
  const normalized = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(trimmed) ? trimmed.replace(' ', 'T') : trimmed
  const date = new Date(normalized)
  return Number.isNaN(date.getTime()) ? null : date
}

/** 整条序列都是整点时，横轴只显示小时。纯日期（按天）保持原样。 */
export function isHourlySeries(labels: string[]): boolean {
  if (!labels.length) return false
  return labels.every((label) => {
    const match = WALL_TIME.exec(label.trim())
    if (!match || !hasExplicitTime(label)) return false
    return match[3] === '00' && (match[4] == null || match[4] === '00')
  })
}

export function hourTick(label: string): string {
  const trimmed = label.trim()
  const match = WALL_TIME.exec(trimmed)
  if (!match) return label
  if (match[5]) {
    const date = parseChartTime(trimmed)
    return date ? pad(date.getHours()) : match[2]
  }
  return match[2]
}

/** 悬停标题用的完整时间。无时区的墙钟时间不经过 Date，避免被浏览器时区改掉。 */
export function formatChartTimeTitle(label: string): string {
  const trimmed = label.trim()
  const match = WALL_TIME.exec(trimmed)
  if (!match) return label
  if (match[5]) {
    const date = parseChartTime(trimmed)
    if (!date) return label
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
  }
  return `${match[1]} ${match[2]}:${match[3]}`
}

export function labelAt(labels: string[], value: string | number): string {
  const index = Number(value)
  if (Number.isInteger(index) && labels[index] != null) return labels[index]
  return String(value)
}

export function categoryTimeTicks(labels: string[], fallback?: (label: string) => string) {
  const hourly = isHourlySeries(labels)
  return {
    autoSkip: true,
    ...(hourly ? { maxRotation: 0, minRotation: 0 } : {}),
    callback(value: string | number) {
      const label = labelAt(labels, value)
      if (hourly) return hourTick(label)
      return fallback ? fallback(label) : label
    },
  }
}

export function timeAxisTitle(items: Array<{ dataIndex?: number }>, labels: string[]): string {
  const index = items[0]?.dataIndex
  if (index == null || labels[index] == null) return ''
  return formatChartTimeTitle(labels[index])
}
