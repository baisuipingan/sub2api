import type { MediaBarItem } from '@/types'

export type { MediaBarItem }

export const MEDIA_BAR_ICONS = [
  'x',
  'telegram',
  'discord',
  'youtube',
  'rss',
  'qq',
  'wechat',
  'feishu',
] as const

export type MediaBarIcon = (typeof MEDIA_BAR_ICONS)[number]

const iconSet = new Set<string>(MEDIA_BAR_ICONS)

export function isMediaBarIcon(icon: string): icon is MediaBarIcon {
  return iconSet.has(icon.trim())
}

export function isMediaBarURL(raw: string): boolean {
  const target = raw.trim()
  if (!/^https?:\/\/[^/]/i.test(target) || /[\\\s\p{Cc}]/u.test(target)) return false
  try {
    const url = new URL(target)
    return Boolean(url.hostname) && !url.username && !url.password
  } catch {
    return false
  }
}

export function visibleMediaBarItems(
  settings: { media_bar_enabled?: boolean; media_bar_items?: MediaBarItem[] } | null | undefined,
): MediaBarItem[] {
  if (!settings?.media_bar_enabled || !settings.media_bar_items?.length) return []
  return settings.media_bar_items
    .filter((item) => isMediaBarIcon(item.icon) && isMediaBarURL(item.url))
    .map((item) => ({
      ...item,
      icon: item.icon.trim(),
      label: item.label.trim(),
      url: item.url.trim(),
    }))
    .sort((a, b) => a.sort_order - b.sort_order)
}
