<template>
  <nav class="user-area-switcher area-switch" :class="{ 'is-collapsed': collapsed }" :aria-label="t('nav.switchAreaLabel')">
    <RouterLink
      v-for="option in options"
      :key="option.value"
      class="area-switch-btn"
      :to="option.path"
      :class="{ 'is-current': area === option.value }"
      :aria-current="area === option.value ? 'true' : undefined"
      :aria-label="option.label"
      :title="collapsed ? option.label : undefined"
      @click="emit('navigate', option.path)"
    >
      <Icon :name="option.value === 'workbench' ? 'cube' : 'grid'" size="md" aria-hidden="true" />
      <span v-if="!collapsed">{{ option.label }}</span>
    </RouterLink>
  </nav>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { WorkspaceArea } from '@/router/workspace'

const props = defineProps<{ area: WorkspaceArea; collapsed: boolean; consoleTo: string; workbenchTo: string }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const { t } = useI18n()
const options = computed(() => [
  { value: 'console', label: t('nav.console'), path: props.consoleTo },
  { value: 'workbench', label: t('nav.workbench'), path: props.workbenchTo },
])
</script>
