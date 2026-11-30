type RechargeTarget = { path: string } | { url: string }

export function parseRechargeTarget(value: string | undefined): RechargeTarget | undefined {
  const target = value?.trim()
  if (!target || /[\\\s\p{Cc}]/u.test(target)) return
  if (target.startsWith('/')) {
    if (!target.startsWith('//')) return { path: target }
    return
  }
  if (!/^https?:\/\/[^/]/i.test(target)) return
  try {
    const url = new URL(target)
    if (!url.hostname || url.username || url.password) return
    return { url: url.href }
  } catch {
    return
  }
}
