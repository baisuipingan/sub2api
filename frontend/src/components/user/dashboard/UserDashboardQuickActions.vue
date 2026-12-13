<template>
  <div class="oxa-assets">
    <h3 class="oxa-assets-title">{{ t('dashboard.quickActions') }}</h3>

    <div class="oxa-list">
      <button
        v-for="action in actions"
        :key="action.path"
        type="button"
        class="oxa-list-row"
        @click="handleAction(action.path)"
      >
        <span class="qa-tile-icon">
          <Icon :name="action.icon" size="sm" :stroke-width="1.9" />
        </span>
        <span class="qa-tile-body">
          <span class="qa-tile-title">{{ action.title }}</span>
          <span class="qa-tile-desc">{{ action.desc }}</span>
        </span>
        <Icon name="chevronRight" size="sm" class="qa-tile-arrow" :stroke-width="1.9" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'

const props = withDefaults(defineProps<{
  /** 首页预览模式：不发起权限接口请求，点击仍指向真实页面 */
  previewMode?: boolean
}>(), {
  previewMode: false,
})

const router = useRouter()
const { t } = useI18n()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()

function handleAction(path: string) {
  void router?.push(path)
}

interface QuickAction {
  path: string
  icon: InstanceType<typeof Icon>['$props']['name']
  title: string
  desc: string
}

/**
 * 快捷操作列表。
 * 图标统一走中性灰（.qa-tile-icon），不用彩色 —— 颜色留给状态和主操作。
 * 批量生图按权限插入到第 3 位。
 */
const actions = computed<QuickAction[]>(() => {
  const list: QuickAction[] = [
    {
      path: '/keys',
      icon: 'key',
      title: t('dashboard.createApiKey'),
      desc: t('dashboard.generateNewKey'),
    },
    {
      path: '/usage',
      icon: 'chart',
      title: t('dashboard.viewUsage'),
      desc: t('dashboard.checkDetailedLogs'),
    },
    {
      path: '/redeem',
      icon: 'gift',
      title: t('dashboard.redeemCode'),
      desc: t('dashboard.addBalanceWithCode'),
    },
  ]

  if (canUseBatchImage.value) {
    list.splice(2, 0, {
      path: '/batch-image',
      icon: 'sparkles',
      title: t('dashboard.batchImageAgent'),
      desc: t('dashboard.batchImageAgentDesc'),
    })
  }

  return list
})

onMounted(() => {
  if (!props.previewMode) {
    void refreshBatchImageAccess()
  }
})
</script>
