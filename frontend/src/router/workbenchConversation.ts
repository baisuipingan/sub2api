const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const keyFor = (userId: number) => `hahacode-workbench-conversation:${userId}`

export function workbenchConversationRoute(id = '') {
  return { name: 'NativeWorkbenchChat', params: { conversationId: id } }
}

export function workbenchProjectRoute(projectId: string) {
  return { ...workbenchConversationRoute(), query: { project: projectId } }
}

export function rememberWorkbenchConversation(userId: number, id: string) {
  if (!uuid.test(id)) return
  try { sessionStorage.setItem(keyFor(userId), id) } catch { /* Session storage can be unavailable. */ }
}

export function rememberedWorkbenchConversation(userId: number) {
  try {
    const id = sessionStorage.getItem(keyFor(userId))
    return id && uuid.test(id) ? id : undefined
  } catch { return undefined }
}

export function forgetWorkbenchConversation(userId: number, id: string) {
  try {
    if (rememberedWorkbenchConversation(userId) === id) sessionStorage.removeItem(keyFor(userId))
  } catch { /* Session storage can be unavailable. */ }
}
