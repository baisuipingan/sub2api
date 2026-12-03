import type { AccountFile } from '@/api/workbenchChat'
import type { ChatArtifact } from '@/types/workbenchChat'

export interface NativeSkillDraftAttachment {
  resource: ChatArtifact
  file?: File
  accountFile?: AccountFile
}

interface ConversationTarget {
  userId: number
  sessionId: string | undefined
  projectId?: string
}

let requestedSkill: (ConversationTarget & { mention: string }) | undefined
let preservedDraft: (ConversationTarget & { text: string; files: Map<string, NativeSkillDraftAttachment> }) | undefined

export function stageNativeSkillDraft(userId: number, sessionId: string | undefined, mention: string, projectId?: string): () => void {
  const request = { userId, sessionId, mention, projectId: sessionId ? undefined : projectId }
  requestedSkill = request
  return () => {
    if (requestedSkill === request) requestedSkill = undefined
  }
}

export function preserveNativeSkillDraft(
  userId: number, sessionId: string | undefined, text: string, files: Map<string, NativeSkillDraftAttachment>, projectId?: string,
) {
  preservedDraft = text || files.size ? { userId, sessionId, text, files, projectId: sessionId ? undefined : projectId } : undefined
}

export function takeNativeSkillDraft(userId: number, sessionId: string | undefined, projectId?: string) {
  const matches = (target?: ConversationTarget) => target?.userId === userId && target.sessionId === sessionId &&
    target.projectId === (sessionId ? undefined : projectId)
  const draft = matches(preservedDraft) ? preservedDraft : undefined
  const skill = matches(requestedSkill) ? requestedSkill : undefined
  if (draft) preservedDraft = undefined
  if (skill) requestedSkill = undefined
  return { draft, mention: skill?.mention }
}
