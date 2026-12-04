<template>
  <Teleport to="body">
    <Transition name="oxa-filter">
      <div v-if="open" class="oxa-filter-overlay" @click.self="emit('close')">
        <div
          class="oxa-filter-card"
          role="dialog"
          aria-modal="true"
          :aria-label="title"
        >
          <header class="oxa-filter-head">
            <h3>{{ title }}</h3>
            <button type="button" class="oxa-filter-x" :aria-label="t('common.cancel')" @click="emit('close')">
              <Icon name="x" size="sm" />
            </button>
          </header>
          <div class="oxa-filter-body">
            <slot />
          </div>
          <footer class="oxa-filter-foot">
            <button type="button" class="oxa-filter-reset" @click="emit('reset')">{{ t('common.reset') }}</button>
            <button type="button" class="oxa-filter-apply" @click="emit('apply')">{{ t('common.apply') }}</button>
          </footer>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ open: boolean; title: string }>()
const emit = defineEmits<{ close: []; reset: []; apply: [] }>()
const { t } = useI18n()

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape') emit('close')
}

watch(() => props.open, (open) => {
  document.body.style.overflow = open ? 'hidden' : ''
  if (open) window.addEventListener('keydown', onKey)
  else window.removeEventListener('keydown', onKey)
}, { immediate: true })

onBeforeUnmount(() => {
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onKey)
})
</script>
