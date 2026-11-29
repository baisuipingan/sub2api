export function chatError(error: unknown): string {
  if (error && typeof error === 'object' && 'error' in error) {
    const detail = error.error
    if (detail && typeof detail === 'object' && 'message' in detail && typeof detail.message === 'string' && detail.message) return detail.message
  }
  if (error && typeof error === 'object' && 'message' in error && typeof error.message === 'string') return error.message
  return '请求失败，请稍后重试'
}
