import type { Message } from '@earendil-works/pi-ai'
import type { ChatModel } from '@/types/workbenchChat'
import type { NativeModelOperation } from './modelTransport'
import type { NativePresentedCheckPoint, NativeToolActivity } from './presentation'
import type { NativeContextState } from './context'
import type { NativeConnectorCall, NativeConnectorCallResult, NativeExtensionEvent, NativeExtensionGrant, NativeExtensionResource, NativeExtensionSelection } from './extensions/definitions'
import type { NativeDirectoryAction, NativeDirectoryGrant } from './workspace/directoryProtocol'
import type { NativeGoalRef, NativeGoalReport } from './workspace/goal'
import type { HtmlInteractionReport, HtmlInteractionStep } from './htmlPreviewProtocol'
import type { NativeImageGenPolicy } from './imageGenConfig'

export interface NativeImageProgressEvent {
  callId: string
  turnId: string
  phase: 'starting' | 'partial' | 'done' | 'error'
  mode: 'generate' | 'edit'
  model: string
  prompt: string
  size?: string
  transparentBackground?: boolean
  partialDataUrl?: string
  partialIndex?: number
  versionId?: string
  filename?: string
  errorMessage?: string
  retryAttempt?: number
  maxAttempts?: number
  startedAt: number
  elapsedMs: number
}

export interface NativeRunPolicy {
  model: ChatModel
  reasoning: string
  webSearch: boolean
  webRead?: boolean
  searchPrice?: number
  office: boolean
  /** 为 true 时遵循 Codex 风格：不按固定模型/工具次数拦截正常任务 */
  unlimitedRunLimits?: boolean
  maxModelCalls: number
  maxToolCalls: number
  imageGen?: NativeImageGenPolicy
}

export interface NativeRunInput {
  userId: number
  sessionId: string
  sessionToken: string
  workspaceProjectId?: string | null
  localOnly?: true
  htmlInteraction?: true
  policy: NativeRunPolicy
  prompt?: string
  files?: string[]
  replaceRunId?: string
  stopTurnId?: string
  commandId?: string
  goal?: NativeGoalRef
  autoGoal?: true
  extensions?: NativeExtensionSelection
  directoryGrant?: NativeDirectoryGrant
}

export interface NativeAttachmentLabel {
  versionId: string
  name: string
}

export interface NativeLoadedSkill {
  name: string
  pluginId: string
}

export interface NativeTurnMetadata {
  runId?: string
  publicActivityOnly?: true
  localWorkspace?: { policy: NativeRunPolicy; versionIds: string[]; hiddenFileIds: string[] }
  attachments?: NativeAttachmentLabel[]
  completedAt?: number
  steeringMessageIndexes?: number[]
  deliveryVersionIds?: string[]
  modelOperationIds?: string[]
  approvals?: Record<string, { uri: string; revision: string; allowed: boolean }>
  queuedSteering?: { id: string; text: string }[]
  steeringIds?: string[]
  plannedItems?: NativePlanItem[]
  loadedSkills?: NativeLoadedSkill[]
  toolPreparationMs?: Record<string, number>
  goalRun?: true
  goalReport?: NativeGoalReport
}

export interface NativePlanItem {
  description: string
  status: 'pending' | 'in_progress' | 'completed'
}

type NativeExecutionState =
  | { kind: 'model'; state: 'submitted' | 'completed' | 'failed' | 'stopped' | 'unknown' }
  | { kind: 'tool'; state: 'ready' | 'completed' | 'failed' | 'stopped' }
  | { kind: 'steering'; state: 'queued' | 'applied' }

export type NativeExecutionItem = NativeExecutionState & { id: string }

export type NativeRunBoundary = { itemId: string } & (NativeExecutionState
  | { kind: 'turn'; state: NativeCheckPoint['status'] }
  | { kind: 'stop'; state: 'requested' }
  | { kind: 'approval'; state: 'granted' | 'denied' }
  | { kind: 'delivery' | 'plan'; state: 'ready' })

export type NativeRunEvent = NativeRunBoundary & { sequence: number; turnId: string }

export interface NativeRunJournal {
  sequence: number
  events: NativeRunEvent[]
}

export interface NativeRunUpdate extends NativeRunJournal {
  conversationId: string
  reset: boolean
  replay?: true
  more?: true
}

type ApprovalIdentity = {
  turnId: string
  itemId: string
}

export type NativeApproval = ApprovalIdentity & ({ uri: string; connector?: never; delegatedEdit?: never } | {
  connector: { endpoint: string; name: string; arguments: string }
  uri?: never
  delegatedEdit?: never
} | {
  delegatedEdit: import('./delegatedEdits').DelegatedEditApproval
  uri?: never
  connector?: never
})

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
  execution?: { sequence: number; items: NativeExecutionItem[] }
}

export interface NativeCheckPoint {
  version: 1
  runId: string
  status: 'running' | 'completed' | 'partial' | 'interrupted' | 'stopped' | 'failed'
  policy: NativeRunPolicy
  messages: Message[]
  pending?: NativeModelOperation
  delegatedOperations?: string[]
  stopRequested?: true
  modelOperationIds?: string[]
  modelCalls: number
  toolCalls: number
  activeFileIds?: string[]
  turnsByMessage?: Record<number, NativeTurnMetadata>
  replacedTurn?: NativeReplacedTurn
  context?: NativeContextState
  contextNeedsRebase?: boolean
  error?: string
  extensions?: NativeExtensionSelection
  privateOutputUnavailable?: boolean
  directoryGrantId?: string
  execution?: { sequence: number; items: NativeExecutionItem[] }
}

export type NativeWorkerCommand =
  | { type: 'run'; input: NativeRunInput }
  | { type: 'subscribe'; conversationId: string; after: number }
  | { type: 'stop'; expectedTurnId?: string }
  | { type: 'stop-child'; expectedTurnId: string; childId: string }
  | { type: 'steer'; id: string; text: string; expectedTurnId: string }
  | { type: 'refresh-auth-result'; requestId: string; userId: number; token?: string }
  | { type: 'extension-result'; id: string; allowed?: boolean; resource?: NativeExtensionResource; result?: NativeConnectorCallResult; error?: string }
  | { type: 'directory-result'; id: string; value?: object; error?: string }
  | { type: 'html-test-result'; id: string; report?: HtmlInteractionReport; error?: string }
  | { type: 'approval-decision'; turnId: string; itemId: string; allowed: boolean }

type NativeModelRecovery = { kind: 'reconnecting' | 'retrying' | 'waiting-for-capacity'; attempt: number; limit: number }

export type NativeModelProgress = { kind: 'generating' } | NativeModelRecovery

export type NativeModelOutputPhase = 'waiting-for-model' | 'reasoning' | 'streaming-answer' |
  'preparing-tools' | 'preparing-file' | 'preparing-patch'

export type NativeRunPhase =
  | NativeModelRecovery
  | { kind: NativeModelOutputPhase | 'executing-tools' | 'processing-results' | 'finalizing' | 'stopping' | 'waiting-for-approval' }

export type NativeTextPlacement = 'commentary' | 'answer'

export type NativeWorkerEvent =
  | { type: 'state'; checkpoint: NativePresentedCheckPoint; update?: NativeRunUpdate }
  | { type: 'run-events'; update: NativeRunUpdate }
  | { type: 'phase'; phase: NativeRunPhase; turnId?: string; itemId?: string }
  | { type: 'steering-saved'; id: string }
  | { type: 'steering-queued'; id: string }
  | { type: 'steering-rejected'; id: string }
  | { type: 'output'; index: number; placement: NativeTextPlacement; text: string; replace?: boolean; turnId?: string; itemId?: string }
  | { type: 'tool'; activity: NativeToolActivity; turnId?: string; itemId?: string }
  | { type: 'error'; message: string }
  | { type: 'refresh-auth'; requestId: string; userId: number; failedToken: string }
  | { type: 'extension-request'; id: string; grant: NativeExtensionGrant; uri?: string; call?: NativeConnectorCall }
  | { type: 'directory-request'; id: string; turnId: string; itemId: string; grantId: string; action: NativeDirectoryAction }
  | { type: 'html-test-request'; id: string; turnId: string; versionId: string; steps: HtmlInteractionStep[] }
  | { type: 'image-progress'; progress: NativeImageProgressEvent }
  | { type: 'extension-event'; event: NativeExtensionEvent }
  | { type: 'approval'; approval: NativeApproval }
  | { type: 'approval-settled'; turnId: string; itemId: string }
  | { type: 'idle' }
