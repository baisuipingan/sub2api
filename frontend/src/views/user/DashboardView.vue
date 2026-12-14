<template>
  
    <div v-if="statsPending && !stats" class="flex items-center justify-center py-12" role="status" :aria-label="t('common.loading')"><LoadingSpinner /></div>
    <div v-else-if="!stats && statsError" class="card flex flex-col items-center gap-4 px-4 py-12 text-center">
      <p role="alert">{{ t('dashboard.loadFailed') }}</p>
      <button class="btn btn-secondary" type="button" @click="refreshAll">{{ t('common.refresh') }}</button>
    </div>
    <div v-else-if="stats" class="oxa-home">
      <div class="oxa-home-main">
        <header class="oxa-home-head">
          <h2>{{ t('auth.welcomeBack') }}</h2>
          <p>{{ t('dashboard.welcomeMessage') }}</p>
        </header>
        <div class="oxa-home-top oxa-bento">
          <UserDashboardStats :stats="stats" :balance="user?.balance || 0" :is-simple="authStore.isSimpleMode" :platform-quotas="platformQuotas" />
          <UserDashboardCharts v-model:startDate="startDate" v-model:endDate="endDate" v-model:granularity="granularity" :loading="chartsPending" :load-error="chartsError" :trend="currentCharts?.trend ?? []" :models="currentCharts?.models ?? []" @dateRangeChange="loadCharts" @granularityChange="loadCharts" @refresh="refreshAll" />
          <UserDashboardRecentUsage class="oxa-slot-recent" :data="recentUsage" :loading="recentPending" />
        </div>
      </div>
      <aside class="oxa-home-rail">
        <UserDashboardWallet v-if="!authStore.isSimpleMode" class="oxa-rail-wallet" :today-cost="stats.today_actual_cost || 0" :today-requests="stats.today_requests || 0" />
        <div class="oxa-rail-rest">
          <UserDashboardQuickActions />
        </div>
      </aside>
    </div>
  
</template>

<script setup lang="ts">
defineOptions({ name: 'UserDashboardView' })
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { usageAPI } from '@/api/usage'
import { useResource } from '@/composables/useResource'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import UserDashboardWallet from '@/components/user/dashboard/UserDashboardWallet.vue'
import type { PlatformQuotaItem } from '@/types'
import { getMyPlatformQuotas } from '@/api/user'
import { formatDateLocalInput } from '@/utils/format'

const { t } = useI18n()

const authStore = useAuthStore(); const user = computed(() => authStore.user)
const platformQuotas = ref<PlatformQuotaItem[] | null>(null)
const startDate = ref(formatDateLocalInput(new Date(Date.now() - 6 * 86400000))); const endDate = ref(formatDateLocalInput(new Date())); const granularity = ref<'day' | 'hour'>('day')
const chartQuery = computed(() => ({ start_date: startDate.value, end_date: endDate.value, granularity: granularity.value }))

const { data: stats, pending: statsPending, error: statsError, refresh: refreshStats } = useResource(usageAPI.getDashboardStats)
const chartsResource = useResource(async () => {
  const query = chartQuery.value
  const { start_date, end_date } = query
  const [trend, models] = await Promise.all([
    usageAPI.getDashboardTrend(query),
    usageAPI.getDashboardModels({ start_date, end_date }),
  ])
  return { query, trend: trend.trend || [], models: models.models || [] }
})
const recentResource = useResource(async () => {
  try { const res = await usageAPI.getByDateRange(startDate.value, endDate.value); return res.items.slice(0, 5) }
  catch (error) { console.error('Failed to load recent usage:', error); throw error }
})
const chartsPending = computed(() => chartsResource.pending.value)
const chartsError = computed(() => Boolean(chartsResource.error.value) && !chartsPending.value)
const currentCharts = computed(() => {
  const charts = chartsResource.data.value
  const { start_date, end_date, granularity } = chartQuery.value
  if (charts?.query.start_date === start_date && charts.query.end_date === end_date && charts.query.granularity === granularity) {
    return charts
  }
  return null
})
const recentPending = computed(() => recentResource.pending.value)
const recentUsage = computed(() => recentResource.data.value ?? [])
const loadCharts = () => { void chartsResource.refresh() }
const loadPlatformQuotas = async () => { try { const data = await getMyPlatformQuotas(); platformQuotas.value = data.platform_quotas ?? [] } catch (error) { console.warn('Failed to load platform quotas:', error); platformQuotas.value = [] } }
const refreshAll = () => {
  void authStore.refreshUser().catch((error: unknown) => console.warn('Failed to refresh dashboard user:', error))
  void refreshStats()
  void chartsResource.refresh()
  void recentResource.refresh()
  void loadPlatformQuotas()
}

onMounted(refreshAll)
</script>

<style scoped>
.oxa-home {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.oxa-home-main,
.oxa-home-rail {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 20px;
}

.oxa-home-rail {
  order: -1;
}

.oxa-home-head {
  order: -2;
}

.oxa-home-head h2 {
  margin: 0;
  font-size: 1.5rem;
  font-weight: 500;
  letter-spacing: 0;
  line-height: 2rem;
}

.oxa-home-head p {
  margin: 0;
  font-size: 0.875rem;
  font-weight: 500;
  line-height: 1.25rem;
}

.oxa-home-top {
  display: grid;
  gap: 20px;
}

@media (min-width: 1024px) {
  .oxa-home-head {
    min-height: 52px;
    padding-right: 280px;
  }
}

@media (min-width: 1280px) {
  .oxa-home {
    margin-right: 400px;
  }

  .oxa-home-rail {
    position: fixed;
    top: 32px;
    right: 0;
    bottom: 32px;
    z-index: 20;
    width: 400px;
    order: 0;
    overflow: visible;
    padding: 0 32px 32px 16px;
  }
}

.oxa-rail-wallet {
  position: relative;
  z-index: 2;
  flex: none;
}

.oxa-rail-rest {
  min-height: 0;
  flex: 1 1 auto;
  overflow: auto;
}

@media (min-width: 1536px) {
  .oxa-home-head {
    padding-right: 0;
  }
}
</style>
