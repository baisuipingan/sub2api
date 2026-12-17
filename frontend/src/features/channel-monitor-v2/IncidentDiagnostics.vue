<template>
  <section class="card overflow-hidden !rounded-3xl !border-0 !p-0 shadow-sm ring-1 ring-gray-900/5 dark:!bg-dark-800 dark:ring-dark-700">
    <div class="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
      <div>
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ tr('diagnostics') }}</h3>
        <p class="mt-1 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ tr('diagnosticHint') }}</p>
      </div>
      <button v-if="all.length > important.length" type="button" class="btn btn-secondary btn-sm" @click="expanded = !expanded">
        {{ expanded ? tr('issuesOnly') : tr('showAll') }}
      </button>
    </div>
    <div v-if="failed || report?.delayed || gaps" class="bg-amber-50 px-5 py-2 text-xs text-amber-800 dark:bg-amber-900/20 dark:text-amber-200">
      {{ failed || report?.delayed ? tr('delayed') : tr('gaps') }}
      <span v-if="report?.data_through"> · {{ t('channelMonitorV2.updatedTo', { time: stamp(report.data_through) }) }}</span>
    </div>
    <p v-if="outcome" role="status" class="px-5 pb-3 text-sm">{{ outcome }}</p>
    <div v-if="rows.length" class="max-h-[420px] overflow-auto">
      <table class="w-full whitespace-nowrap text-left text-xs tabular-nums text-gray-700 dark:text-gray-300">
        <thead class="sticky top-0 z-10 bg-gray-50 text-gray-500 dark:bg-dark-700 dark:text-dark-300">
          <tr>
            <th v-for="key in headers" :key="key" class="px-4 py-2.5 font-medium">{{ tr(key) }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
          <tr v-for="row in rows" :key="`${row.platform}:${row.group_id}:${row.model}`">
            <td class="px-4 py-3">
              <div class="font-semibold">{{ row.group_name }}</div>
              <div class="mt-1 max-w-64 truncate text-gray-500 dark:text-gray-400" :title="row.model">{{ row.model || tr('groupHistory') }} · {{ row.platform }}</div>
            </td>
            <td class="px-4 py-3">
              <div :class="color(row.status)">{{ row.inherited ? tr('inherited') : tr(`states.${row.status}`) }}</div>
              <div v-if="row.diagnostics?.cause" class="mt-1">{{ t(`channelMonitorV2.errorCategories.${row.diagnostics.cause}`) }}</div>
            </td>
            <td class="px-4 py-3">
              {{ rate(row.diagnostics) }}
              <div class="mt-1">{{ row.diagnostics?.ok }} / {{ row.diagnostics?.failed }}</div>
            </td>
            <td class="px-4 py-3">{{ row.diagnostics?.excluded }} / {{ row.diagnostics?.uncertain }}</td>
            <td class="px-4 py-3">
              <div>{{ stamp(row.diagnostics?.started_at) }} → {{ stamp(row.diagnostics?.resolved_at) }}</div>
              <div class="mt-1 text-gray-500 dark:text-gray-400">{{ tr('lastFailed') }} {{ stamp(row.diagnostics?.failed_at) }}</div>
            </td>
            <td class="px-4 py-3">
              <div v-if="row.diagnostics?.probe_result">{{ probe(row.diagnostics.probe_result) }} · {{ row.diagnostics.probe_count }}</div>
              <div v-if="row.diagnostics?.last_probe" class="mt-1 text-gray-500 dark:text-gray-400">{{ stamp(row.diagnostics.last_probe) }}</div>
              <div v-if="row.diagnostics?.last_mail">{{ mail(row.diagnostics.last_mail) }}</div>
              <span v-if="!row.diagnostics?.last_probe && !row.diagnostics?.last_mail">—</span>
              <button
                v-if="row.diagnostics?.probe_key_id && row.diagnostics?.incident_id"
                type="button"
                class="mt-1 block text-xs font-medium text-primary-600 hover:underline disabled:opacity-60 dark:text-primary-300"
                :disabled="busy || failed || report?.delayed"
                @click="target = row"
              >{{ busy ? tr('checking') : tr('verify') }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="report && !failed" class="px-5 pb-4 text-sm text-gray-600 dark:text-gray-400">
      {{ report.delayed ? tr('staleDetail') : tr('noEvents') }}
    </p>
    <ConfirmDialog
      :show="!!target"
      :title="tr('verify')"
      :message="t('channelMonitorV2.incident.confirm', { group: target?.group_name, model: target?.model, key: target?.diagnostics?.probe_key_id })"
      :confirm-text="tr('verify')"
      @cancel="target = null"
      @confirm="verify"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { verifyIncident, type IncidentReport, type IncidentDiagnostics, type IncidentStatus, type IncidentRow } from '@/api/channelMonitorV2'
const props = defineProps<{ report: IncidentReport | null; failed: boolean }>()
const { t, te, locale } = useI18n()
const tr = (name: string) => t(`channelMonitorV2.incident.${name}`)
const emit = defineEmits<{ verified: [] }>()
const target = ref<IncidentRow | null>(null)
const busy = ref(false)
const outcome = ref('')
async function verify() {
  const row = target.value
  const d = row?.diagnostics
  target.value = null
  if (busy.value || !row || !d?.incident_id || !d.probe_key_id) return
  busy.value = true
  outcome.value = ''
  try {
    const result = await verifyIncident(d.incident_id, d.probe_key_id)
    outcome.value = `${row.group_name} · ${row.model} · ${probe(result)}`
    emit('verified')
  } catch {
    outcome.value = tr('checkFailed')
  } finally {
    busy.value = false
  }
}
const expanded = ref(false)
const headers = ['path', 'statusCause', 'rate', 'excluded', 'period', 'checks']
const all = computed(() => props.report?.items ?? [])
const gaps = computed(() => all.value.some((r) => r.slots.includes('stale')))
const important = computed(() => all.value.filter((r) => r.status !== 'clear' || r.diagnostics?.incident_id))
const rows = computed(() => expanded.value ? all.value : important.value)
function stamp(iso?: string) {
  return iso ? new Date(iso).toLocaleString(locale.value, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : '—'
}
function rate(d?: IncidentDiagnostics) {
  if (!d || !d.ok && !d.failed) return '—'
  return `${(100 * d.ok / (d.ok + d.failed)).toFixed(2)}%`
}
function color(status: IncidentStatus) {
  if (status === 'down') return 'font-semibold text-rose-600 dark:text-rose-400'
  if (status === 'clear' || status === 'recovered') return 'text-emerald-700 dark:text-emerald-400'
  return 'text-amber-700 dark:text-amber-300'
}
function probe(result: string) {
  const key = `channelMonitorV2.incident.results.${result}`
  return te(key) ? t(key) : result
}
function mail(result: string) {
  const [type, outcome] = result.split('/')
  return `${tr(`notices.${type}`)} · ${tr(`notices.${outcome}`)}`
}
</script>
