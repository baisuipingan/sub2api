export interface NativeWorkspaceGoal {
  id: string
  revision: number
  objective: string
  acceptance: string
  status: 'active' | 'paused' | 'blocked' | 'review' | 'completed'
  updatedAt: string
  lastRunId?: string
  lastCommandId?: string
  lastRecordedRunId?: string
  evidence?: string
  progress?: string
  modelCalls?: number
  autoContinue?: true
  automaticIntent?: true
}

export interface NativeGoalReport {
  status: 'active' | 'blocked' | 'review'
  evidence: string
}

export type NativeGoalRef = Pick<NativeWorkspaceGoal, 'id' | 'revision'>

export type NativeGoalChange =
  | { kind: 'set'; current?: NativeGoalRef; objective: string; acceptance: string; autoContinue?: boolean }
  | { kind: 'pause'; current: NativeGoalRef }
  | { kind: 'resume'; current: NativeGoalRef }
  | { kind: 'complete'; current: NativeGoalRef; evidence: string }

export const goalTextLimit = 4_000
export const goalAutomaticModelBudget = 24

function goalText(value: string, label: string): string {
  const trimmed = value.trim()
  if (!trimmed || trimmed.length > goalTextLimit) throw new Error(`${label}须填写 1–${goalTextLimit} 字。`)
  return trimmed
}

export function requireCurrentGoal(goal: NativeWorkspaceGoal | undefined, current?: NativeGoalRef): NativeWorkspaceGoal {
  if (!goal || goal.id !== current?.id || goal.revision !== current.revision) {
    throw new Error('目标已更新，请重新打开目标。')
  }
  return goal
}

export function updateNativeGoal(goal: NativeWorkspaceGoal | undefined, change: NativeGoalChange): NativeWorkspaceGoal {
  if (goal || change.current) requireCurrentGoal(goal, change.current)
  const updatedAt = new Date().toISOString()
  if (change.kind === 'set') {
    const prior = goal?.status === 'completed' ? undefined : goal
    return {
      ...prior,
      id: prior?.id ?? crypto.randomUUID(),
      revision: (prior?.revision ?? 0) + 1,
      objective: goalText(change.objective, '目标'),
      acceptance: goalText(change.acceptance, '验收条件'),
      status: prior?.status === 'paused' ? 'paused' : 'active',
      progress: undefined,
      autoContinue: change.autoContinue ? true : undefined,
      automaticIntent: undefined,
      updatedAt,
    }
  }
  if (!goal || goal.status === 'completed') throw new Error('请先设置一个未完成的目标。')
  if (change.kind === 'pause') return { ...goal, revision: goal.revision + 1, updatedAt, status: 'paused', automaticIntent: undefined }
  if (change.kind === 'resume') return { ...goal, revision: goal.revision + 1, updatedAt, status: 'active' }
  return {
    ...goal, revision: goal.revision + 1, updatedAt, status: 'completed',
    evidence: goalText(change.evidence, '完成依据'),
  }
}

export function startNativeGoalTurn(
  goal: NativeWorkspaceGoal | undefined, current: NativeGoalRef, runId: string, commandId: string,
): NativeWorkspaceGoal {
  const active = requireCurrentGoal(goal, current)
  if (active.status === 'completed') throw new Error('这个目标已完成。')
  return {
    ...active, revision: active.revision + 1, status: 'active', lastRunId: runId, lastCommandId: commandId,
    automaticIntent: undefined,
    updatedAt: new Date().toISOString(),
  }
}

export function nativeGoalPrompt(goal: NativeWorkspaceGoal): string {
  return [
    '请继续推进当前目标。根据本对话已经完成的工作和工作区的现状，执行下一步并核对结果。',
    '当前目标', goal.objective,
    '验收条件', goal.acceptance,
    ...(goal.progress ? ['上一轮记录', goal.progress] : []),
    '在达到可验证的阶段时，用 report_goal 记录证据。遇到确实需要我处理的阻塞时，记录阻塞和原因。全部条件有证据时，标记为等待我验收。我会确认目标是否完成。',
  ].join('\n\n')
}

export function settleNativeGoalTurn(goal: NativeWorkspaceGoal | undefined, runId: string, modelCalls: number,
  report?: NativeGoalReport): NativeWorkspaceGoal | undefined {
  if (!goal || goal.lastRunId !== runId || goal.status !== 'active' || goal.lastRecordedRunId === runId) return
  const total = (goal.modelCalls ?? 0) + modelCalls
  return {
    ...goal, revision: goal.revision + 1, updatedAt: new Date().toISOString(),
    lastRecordedRunId: runId,
    modelCalls: total,
    automaticIntent: goal.autoContinue && report?.status === 'active' && total < goalAutomaticModelBudget ? true : undefined,
    ...(report && { status: report.status, progress: goalText(report.evidence, '推进记录') }),
  }
}
