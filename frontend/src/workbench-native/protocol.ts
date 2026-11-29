import type { Message } from '@earendil-works/pi-ai'
import type { ChatModel } from '@/types/workbenchChat'
import type { NativeModelOperation } from './modelTransport'

export interface NativeRunPolicy {
  model: ChatModel
  reasoning: string
  keyId: number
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
  key: string
  policy: NativeRunPolicy
  prompt?: string
  files?: string[]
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
  error?: string
}

export type NativeWorkerCommand =
  | { type: 'run'; input: NativeRunInput }
  | { type: 'stop' }
  | { type: 'steer'; text: string }
  | { type: 'refresh-auth-result'; requestId: string; userId: number; token?: string }

export type NativeWorkerEvent =
  | { type: 'state'; checkpoint: NativeCheckPoint }
  | { type: 'delta'; message: string }
  | { type: 'tool'; id: string; name: string; finished: boolean; failed?: boolean }
  | { type: 'error'; message: string }
  | { type: 'refresh-auth'; requestId: string; userId: number; failedToken: string }
  | { type: 'idle' }
