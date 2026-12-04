<template>
  <div class="user-area-switcher area-switch" :class="{ 'is-collapsed': collapsed }" role="tablist" :aria-label="t('nav.switchAreaLabel')">
    <button
      v-for="option in options"
      :key="option.value"
      type="button"
      role="tab"
      class="area-switch-btn"
      :aria-selected="area === option.value"
      :title="collapsed ? option.label : undefined"
      @click="selectArea(option.value)"
    >
      <Icon :name="option.value === 'workbench' ? 'cube' : 'grid'" size="md" aria-hidden="true" />
      <span v-if="!collapsed">{{ option.label }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { WorkspaceArea } from '@/router/workspace'

const props = defineProps<{ area: WorkspaceArea; collapsed: boolean; consoleTo: string; workbenchTo: string }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const { t } = useI18n()
const router = useRouter()
const options = computed(() => [
  { value: 'console', label: t('nav.console') },
  { value: 'workbench', label: t('nav.workbench') },
])

function selectArea(value: unknown) {
  if (value !== 'console' && value !== 'workbench') return
  const target = value === 'workbench' ? props.workbenchTo : props.consoleTo
  emit('navigate', target)
  void router.push(target)
}
</script>
