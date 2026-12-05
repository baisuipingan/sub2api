<template>
  <div v-if="goal" class="native-goal-summary" :class="{ 'is-running': ownRun }">
    <span class="native-goal-dot" :class="{ 'is-running': ownRun, 'is-done': goal.status === 'completed', 'is-paused': goal.status === 'paused' }" aria-hidden="true" />
    <button type="button" class="native-goal-title" :title="goal.objective" @click="open">
      <span>{{ goal.objective }}</span>
    </button>
    <span class="native-goal-status" role="status">{{ status }} · 此浏览器</span>
    <div class="native-goal-actions">
      <button v-if="goal.status !== 'completed' && !ownRun" type="button" class="native-goal-pill is-primary"
        :disabled="!canContinue || busy" @click="continueGoal">
        {{ goal.status === 'paused' ? '恢复目标' : '继续目标' }}
      </button>
      <button v-if="ownRun" type="button" class="native-goal-pill" :disabled="busy || goal.status === 'paused'" @click="pause">
        {{ busy ? '正在停止…' : '停止并暂停' }}
      </button>
    </div>
  </div>
  <BaseDialog :show="show" title="对话目标" width="reading" @close="close">
    <form :id="formId" class="space-y-4" @submit.prevent="save">
      <div v-if="goal && !editing" class="space-y-3 text-sm">
        <p>{{ status }} · 保存在此浏览器</p>
        <div>
          <strong>目标</strong>
          <p class="whitespace-pre-wrap break-words">{{ goal.objective }}</p>
        </div>
        <div>
          <strong>验收条件</strong>
          <p class="whitespace-pre-wrap break-words">{{ goal.acceptance }}</p>
        </div>
        <div v-if="goal.progress">
          <strong>{{ goal.status === 'blocked' ? '阻塞原因' : '最近推进' }}</strong>
          <p class="whitespace-pre-wrap break-words">{{ goal.progress }}</p>
        </div>
        <p v-if="goal.modelCalls">{{ goal.modelCalls }} 次模型步骤</p>
        <p v-if="goal.autoContinue && (goal.modelCalls ?? 0) >= goalAutomaticModelBudget">自动推进已达到 {{ goalAutomaticModelBudget }} 次模型步骤，可手动继续。</p>
        <p v-else-if="goal.autoContinue">已开启自动推进。每个目标的自动推进上限为 {{ goalAutomaticModelBudget }} 次模型步骤。</p>
        <div v-if="goal.evidence">
          <strong>完成依据</strong>
          <p class="whitespace-pre-wrap break-words">{{ goal.evidence }}</p>
        </div>
        <label v-if="completing" class="block">
          <span class="input-label">完成依据</span>
          <textarea v-model="evidence" class="input" rows="3" required :maxlength="goalTextLimit" />
        </label>
      </div>
      <template v-else>
        <p class="text-sm text-gray-500">目标设置和推进状态保存在此浏览器。</p>
        <label class="block">
          <span class="input-label">目标</span>
          <textarea v-model="objective" class="input" rows="3" required :maxlength="goalTextLimit" />
        </label>
        <label class="block">
          <span class="input-label">验收条件</span>
          <textarea v-model="acceptance" class="input" rows="3" required :maxlength="goalTextLimit" />
        </label>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="autoContinue" type="checkbox" />
          在此页面保持打开时自动推进，最多 {{ goalAutomaticModelBudget }} 次模型步骤
        </label>
      </template>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    </form>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <template v-if="editing || completing">
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">取消</button>
          <button type="submit" :form="formId" class="btn btn-primary" :disabled="busy || locked || incompleteTurn">
            {{ completing ? '确认完成' : '保存目标' }}
          </button>
        </template>
        <template v-else-if="goal">
          <template v-if="goal.status !== 'completed'">
            <button type="button" class="btn btn-secondary" :disabled="busy || locked || incompleteTurn" @click="edit">编辑</button>
            <button v-if="goal.status !== 'paused'" type="button" class="btn btn-secondary" :disabled="busy || (locked && !ownRun)" @click="pause">
              {{ ownRun ? '停止并暂停' : '暂停' }}
            </button>
            <button v-else type="button" class="btn btn-secondary" :disabled="busy || locked" @click="activate">恢复</button>
            <button type="button" class="btn btn-secondary" :disabled="busy || locked || incompleteTurn" @click="confirmCompletion">标记完成</button>
            <button type="button" class="btn btn-primary" :disabled="busy || !canContinue" @click="continueGoal">
              {{ goal.status === 'paused' ? '恢复并继续' : '继续目标' }}
            </button>
          </template>
        </template>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { goalAutomaticModelBudget, goalTextLimit, type NativeGoalChange, type NativeGoalRef, type NativeWorkspaceGoal } from '@/workbench-native/workspace/goal'

const props = defineProps<{
  goal: NativeWorkspaceGoal
  locked: boolean
  ownRun: boolean
  incompleteTurn: boolean
  canContinue: boolean
  change: (change: NativeGoalChange) => Promise<NativeWorkspaceGoal>
  run: (goal: NativeGoalRef) => Promise<void>
}>()

const formId = useId()
const show = ref(false)
const busy = ref(false)
const editing = ref(false)
const completing = ref(false)
const error = ref('')
const objective = ref('')
const acceptance = ref('')
const autoContinue = ref(false)
const evidence = ref('')
const expected = ref<NativeGoalRef>()
const status = computed(() => props.goal?.status === 'completed' ? '已完成' : props.goal?.status === 'paused'
  ? '已暂停' : props.goal?.status === 'blocked' ? '遇到阻塞' : props.goal?.status === 'review' ? '待验收' : props.ownRun ? '进行中' : '待继续')

function open() {
  error.value = ''
  editing.value = false
  completing.value = false
  objective.value = ''
  acceptance.value = ''
  autoContinue.value = false
  expected.value = undefined
  show.value = true
}

function close() {
  if (!busy.value) show.value = false
}

function edit() {
  const goal = props.goal
  if (!goal) return
  objective.value = goal.status === 'completed' ? '' : goal.objective
  acceptance.value = goal.status === 'completed' ? '' : goal.acceptance
  autoContinue.value = goal.status !== 'completed' && goal.autoContinue === true
  expected.value = { id: goal.id, revision: goal.revision }
  error.value = ''
  editing.value = true
}

function confirmCompletion() {
  const goal = props.goal
  if (!goal) return
  evidence.value = ''
  expected.value = { id: goal.id, revision: goal.revision }
  completing.value = true
}

async function perform(action: () => Promise<unknown>, closeOnSuccess = false) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await action()
    editing.value = false
    completing.value = false
    if (closeOnSuccess) show.value = false
  } catch (cause) {
    if (!show.value) open()
    error.value = cause instanceof Error ? cause.message : '目标操作失败，请稍后重试。'
  } finally {
    busy.value = false
  }
}

function save() {
  const current = expected.value
  if (completing.value && current) {
    return perform(() => props.change({ kind: 'complete', current, evidence: evidence.value }))
  }
  if (editing.value) return perform(() => props.change({ kind: 'set', current, objective: objective.value, acceptance: acceptance.value, autoContinue: autoContinue.value }))
}

function pause() {
  const current = props.goal
  if (current) return perform(() => props.change({ kind: 'pause', current }))
}

function activate() {
  const current = props.goal
  if (current) return perform(() => props.change({ kind: 'resume', current }))
}

function continueGoal() {
  const goal = props.goal
  if (!goal || !props.canContinue) return
  return perform(() => props.run({ id: goal.id, revision: goal.revision }), true)
}
defineExpose({ open })
</script>

<style scoped>
.native-goal-summary {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 10px;
  min-width: 0;
  margin-bottom: 8px;
  padding: 7px 12px;
  border-radius: 13px;
  border: 1px solid var(--bc-border);
  background: var(--bc-fill);
  font-size: 12px;
  color: var(--bc-muted);
}
.native-goal-summary.is-running {
  border-color: color-mix(in srgb, var(--bc-ink) 16%, transparent);
}
.native-goal-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: var(--bc-ink);
  flex-shrink: 0;
}
.native-goal-dot.is-done { background: #10b981; }
.native-goal-dot.is-paused { background: #d97706; }
.native-goal-dot.is-running {
  opacity: 0.9;
}
.native-goal-title {
  display: inline-flex;
  align-items: center;
  max-width: min(26rem, 50vw);
  min-width: 0;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--bc-ink);
  font-weight: 600;
  cursor: pointer;
}
.native-goal-title:hover { opacity: 0.78; }
.native-goal-title span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.native-goal-status {
  padding: 1px 8px;
  border-radius: 999px;
  background: var(--bc-page);
  border: 1px solid var(--bc-border);
  font-size: 11px;
  white-space: nowrap;
}
.native-goal-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}
.native-goal-pill {
  display: inline-flex;
  align-items: center;
  padding: 3px 11px;
  border-radius: 999px;
  border: 1px solid var(--bc-border);
  background: var(--bc-page);
  color: var(--bc-ink);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 140ms ease, opacity 140ms ease;
}
.native-goal-pill:hover:enabled {
  background: var(--bc-fill-2);
}
.native-goal-pill.is-primary {
  border-color: transparent;
  background: var(--bc-ink);
  color: var(--bc-page);
}
.native-goal-pill.is-primary:hover:enabled {
  opacity: 0.86;
}
</style>
