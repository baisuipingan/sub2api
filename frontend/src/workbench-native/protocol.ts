import type { Message } from '@earendil-works/pi-ai'
import type { ChatModel } from '@/types/workbenchChat'
import type { NativeModelOperation } from './modelTransport'
import type { NativePresentedCheckPoint, NativeToolActivity } from './presentation'
import type { NativeContextState } from './context'

export interface NativeRunPolicy {
  model: ChatModel
  reasoning: string
  webSearch: boolean
  searchPrice?: number
  office: boolean
  maxModelCalls: number
  maxToolCalls: number
}

export interface NativeRunInput {
  userId: number
  sessionId: string
  sessionToken: string
  policy: NativeRunPolicy
  prompt?: string
  files?: string[]
  replaceRunId?: string
}

export interface NativeAttachmentLabel {
  versionId: string
  name: string
}

export interface NativeTurnMetadata {
  runId?: string
  attachments?: NativeAttachmentLabel[]
  completedAt?: number
  steeringMessageIndexes?: number[]
  deliveryVersionIds?: string[]
  modelOperationIds?: string[]
}

export interface NativeReplacedTurn {
  messageIndex: number
  runId: string
  policy: NativeRunPolicy
  messages: Message[]
  metadata: NativeTurnMetadata
  modelCalls: number
  toolCalls: number
  activeFileIds?: string[]
  context?: NativeContextState
  contextNeedsRebase?: boolean
}

export interface NativeCheckPoint {
  version: 1
  runId: string
  status: 'running' | 'completed' | 'partial' | 'interrupted' | 'stopped' | 'failed'
  policy: NativeRunPolicy
  messages: Message[]
  pending?: NativeModelOperation
  modelOperationIds?: string[]
  modelCalls: number
  toolCalls: number
  activeFileIds?: string[]
  turnsByMessage?: Record<number, NativeTurnMetadata>
  replacedTurn?: NativeReplacedTurn
  context?: NativeContextState
  contextNeedsRebase?: boolean
  error?: string
}

export type NativeWorkerCommand =
  | { type: 'run'; input: NativeRunInput }
  | { type: 'stop' }
  | { type: 'steer'; id: string; text: string }
  | { type: 'refresh-auth-result'; requestId: string; userId: number; token?: string }

export type NativeModelProgress =
  | { kind: 'generating' }
  | { kind: 'reconnecting' | 'retrying' | 'waiting-for-capacity'; attempt: number; limit: number }

export type NativeRunPhase =
  | NativeModelProgress
  | { kind: 'preparing-tools' | 'preparing-file' | 'preparing-patch' | 'executing-tools' | 'processing-results' | 'finalizing' }

export type NativeTextPlacement = 'commentary' | 'answer'

export type NativeWorkerEvent =
  | { type: 'state'; checkpoint: NativePresentedCheckPoint }
  | { type: 'phase'; phase: NativeRunPhase }
  | { type: 'steering-saved'; id: string }
  | { type: 'output'; index: number; placement: NativeTextPlacement; text: string; replace?: boolean }
  | { type: 'tool'; activity: NativeToolActivity }
  | { type: 'error'; message: string }
  | { type: 'refresh-auth'; requestId: string; userId: number; failedToken: string }
  | { type: 'idle' }
