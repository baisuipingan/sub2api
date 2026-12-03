import { expect, it } from 'vitest'
import { goalTextLimit, nativeGoalPrompt, settleNativeGoalTurn, startNativeGoalTurn, updateNativeGoal } from '../goal'

it('keeps the goal paused after editing and records confirmation evidence', () => {
  const original = updateNativeGoal(undefined, { kind: 'set', objective: '目标', acceptance: '产物已校验' })
  const paused = updateNativeGoal(original, { kind: 'pause', current: original })
  const edited = updateNativeGoal(paused, { kind: 'set', current: paused, objective: '新目标', acceptance: '逐项校验' })
  expect(edited).toMatchObject({ id: original.id, status: 'paused', revision: 3 })
  expect(nativeGoalPrompt(edited)).toContain('逐项校验')
  expect(() => startNativeGoalTurn(edited, paused, 'turn', 'command')).toThrow('目标已更新')
  expect(() => updateNativeGoal(edited, { kind: 'complete', current: edited, evidence: ' ' })).toThrow('完成依据')
  const completed = updateNativeGoal(edited, { kind: 'complete', current: edited, evidence: ' 已核对文件 ' })
  expect(completed).toMatchObject({ status: 'completed', evidence: '已核对文件' })
  expect(() => startNativeGoalTurn(completed, completed, 'turn', 'command')).toThrow('目标已完成')
  const replacement = updateNativeGoal(completed, { kind: 'set', current: completed, objective: '下一个目标', acceptance: '有成果' })
  expect(replacement.id).not.toBe(original.id)
  expect(replacement).toMatchObject({ status: 'active', revision: 1 })
  expect(replacement.evidence).toBeUndefined()
})

it('rejects empty or oversized goal fields before saving', () => {
  expect(() => updateNativeGoal(undefined, { kind: 'set', objective: 'x'.repeat(goalTextLimit + 1), acceptance: '完成' })).toThrow('目标须填写')
  expect(() => updateNativeGoal(undefined, { kind: 'set', objective: '任务', acceptance: '\n' })).toThrow('验收条件须填写')
})

it('records a settled goal once and carries the reported evidence into the next run', () => {
  const original = updateNativeGoal(undefined, { kind: 'set', objective: '核对文件', acceptance: '交付可用文件' })
  const started = startNativeGoalTurn(original, original, 'turn', 'command')
  const settled = settleNativeGoalTurn(started, 'turn', 3, { status: 'review', evidence: '已编译并交付。' })!
  expect(settled).toMatchObject({ status: 'review', modelCalls: 3, progress: '已编译并交付。' })
  expect(nativeGoalPrompt(settled)).toContain('已编译并交付。')
  expect(settleNativeGoalTurn(settled, 'turn', 3)).toBeUndefined()
  const running = startNativeGoalTurn(settled, settled, 'next-turn', 'next-command')
  const active = settleNativeGoalTurn(running, 'next-turn', 2, { status: 'active', evidence: '还有两处需要核对。' })!
  expect(active).toMatchObject({ status: 'active', modelCalls: 5 })
  expect(settleNativeGoalTurn(active, 'next-turn', 2)).toBeUndefined()
  expect(settleNativeGoalTurn(running, 'turn', 2)).toBeUndefined()
})
