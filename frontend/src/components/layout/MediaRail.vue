<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { visibleMediaBarItems } from '@/utils/mediaBar'
import MediaIcon from './MediaIcon.vue'

const { t } = useI18n()
const appStore = useAppStore()
const items = computed(() => visibleMediaBarItems(appStore.cachedPublicSettings))

function labelFor(icon: string, label: string): string {
  const name = label.trim()
  if (name) return name
  const key = `common.mediaBarIcons.${icon}`
  const translated = t(key)
  return translated === key ? icon : translated
}
</script>

<template>
  <nav v-if="items.length" class="media-rail" :aria-label="t('common.mediaBar')">
    <svg class="media-rail-cap" xmlns="http://www.w3.org/2000/svg" width="46" height="91.854" viewBox="0 0 46 91.854" aria-hidden="true">
      <path d="M58,91.325H13V0a55.674,55.674,0,0,0,3.536,16.592,55.5,55.5,0,0,0,8.392,14.784L47.056,59.314A50.635,50.635,0,0,1,58,90.757v.567Z" transform="translate(-13 0.028)" stroke="rgba(0,0,0,0)" stroke-width="1" />
    </svg>
    <div class="media-rail-body">
      <a
        v-for="(item, index) in items"
        :key="item.id || item.url"
        :href="item.url"
        target="_blank"
        rel="noopener noreferrer"
        :class="index === 0 || index === items.length - 1 ? 'is-end' : ''"
        :aria-label="labelFor(item.icon, item.label)"
        :title="labelFor(item.icon, item.label)"
      >
        <MediaIcon :name="item.icon" />
      </a>
    </div>
    <svg class="media-rail-cap is-bottom" xmlns="http://www.w3.org/2000/svg" width="46" height="91.854" viewBox="0 0 46 91.854" aria-hidden="true">
      <path d="M58,0H13V91.325A55.652,55.652,0,0,1,24.927,59.949L47.056,32.01a50.517,50.517,0,0,0,8.13-14.8A50.52,50.52,0,0,0,58,.568V0Z" transform="translate(-13 0.5)" stroke="rgba(0,0,0,0)" stroke-width="1" />
    </svg>
  </nav>
</template>
