<template>
  <div class="relative" ref="containerRef">
    <button
      ref="triggerRef"
      type="button"
      @click="toggle"
      :aria-expanded="isOpen"
      :aria-controls="isOpen ? panelId : undefined"
      :class="['date-picker-trigger', quiet && 'date-picker-trigger-quiet', isOpen && 'date-picker-trigger-open']"
    >
      <span class="date-picker-icon">
        <Icon name="calendar" size="sm" />
      </span>
      <span class="date-picker-value">
        {{ displayValue }}
      </span>
      <span class="date-picker-chevron">
        <Icon
          name="chevronDown"
          size="sm"
          :class="['transition-transform duration-200', isOpen && 'rotate-180']"
        />
      </span>
    </button>

    <Transition name="date-picker-dropdown">
      <div v-if="isOpen" :id="panelId" class="date-picker-dropdown" :style="{ left: `${dropdownLeft}px` }">
        <!-- Quick presets -->
        <div class="date-picker-presets">
          <button
            v-for="preset in presets"
            :key="preset.value"
            type="button"
            @click="selectPreset(preset)"
            :class="['date-picker-preset', isPresetActive(preset) && 'date-picker-preset-active']"
          >
            {{ t(preset.labelKey) }}
          </button>
        </div>

        <div class="date-picker-divider"></div>

        <!-- Custom date range inputs -->
        <div class="date-picker-custom">
          <div class="date-picker-field">
            <label :for="`${panelId}-start`" class="date-picker-label">{{ t('dates.startDate') }}</label>
            <input
              :id="`${panelId}-start`"
              type="date"
              v-model="localStartDate"
              :max="localEndDate || tomorrow()"
              class="date-picker-input"
              @change="onDateChange"
            />
          </div>
          <div class="date-picker-separator">
            <Icon name="arrowRight" size="sm" class="text-gray-400" />
          </div>
          <div class="date-picker-field">
            <label :for="`${panelId}-end`" class="date-picker-label">{{ t('dates.endDate') }}</label>
            <input
              :id="`${panelId}-end`"
              type="date"
              v-model="localEndDate"
              :min="localStartDate"
              :max="tomorrow()"
              class="date-picker-input"
              @change="onDateChange"
            />
          </div>
        </div>

        <!-- Apply button -->
        <div class="date-picker-actions">
          <button type="button" @click="apply" class="date-picker-apply">
            {{ t('dates.apply') }}
          </button>
        </div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

interface DatePreset {
  labelKey: string
  value: string
  getRange: () => { start: string; end: string }
}

interface Props {
  startDate: string
  endDate: string
  quiet?: boolean
}

interface Emits {
  (e: 'update:startDate', value: string): void
  (e: 'update:endDate', value: string): void
  (e: 'change', range: { startDate: string; endDate: string; preset: string | null }): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()

const { t, locale } = useI18n()

const isOpen = ref(false)
const containerRef = ref<HTMLElement | null>(null)
const triggerRef = ref<HTMLButtonElement | null>(null)
const panelId = useId()
const dropdownLeft = ref(0)
const localStartDate = ref(props.startDate)
const localEndDate = ref(props.endDate)
const activePreset = ref<string | null>('last24Hours')

const today = () => formatDateToString(new Date())

// Tomorrow's date - used for max date to handle timezone differences
// When user is in a timezone behind the server, "today" on server might be "tomorrow" locally
const tomorrow = () => {
  const d = new Date()
  d.setDate(d.getDate() + 1)
  return formatDateToString(d)
}

// Helper function to format date to YYYY-MM-DD using local timezone
const formatDateToString = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const presets: DatePreset[] = [
  {
    labelKey: 'dates.today',
    value: 'today',
    getRange: () => {
      const t = today()
      return { start: t, end: t }
    }
  },
  {
    labelKey: 'dates.yesterday',
    value: 'yesterday',
    getRange: () => {
      const d = new Date()
      d.setDate(d.getDate() - 1)
      const yesterday = formatDateToString(d)
      return { start: yesterday, end: yesterday }
    }
  },
  {
    labelKey: 'dates.last24Hours',
    value: 'last24Hours',
    getRange: () => {
      const end = new Date()
      const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
      return {
        start: formatDateToString(start),
        end: formatDateToString(end)
      }
    }
  },
  {
    labelKey: 'dates.last7Days',
    value: '7days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 6)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.last14Days',
    value: '14days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 13)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.last30Days',
    value: '30days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 29)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.thisMonth',
    value: 'thisMonth',
    getRange: () => {
      const now = new Date()
      const start = formatDateToString(new Date(now.getFullYear(), now.getMonth(), 1))
      return { start, end: today() }
    }
  },
  {
    labelKey: 'dates.lastMonth',
    value: 'lastMonth',
    getRange: () => {
      const now = new Date()
      const start = formatDateToString(new Date(now.getFullYear(), now.getMonth() - 1, 1))
      const end = formatDateToString(new Date(now.getFullYear(), now.getMonth(), 0))
      return { start, end }
    }
  }
]

const displayValue = computed(() => {
  if (activePreset.value) {
    const preset = presets.find((p) => p.value === activePreset.value)
    if (preset) return t(preset.labelKey)
  }

  if (localStartDate.value && localEndDate.value) {
    if (localStartDate.value === localEndDate.value) {
      return formatDate(localStartDate.value)
    }
    return `${formatDate(localStartDate.value)} - ${formatDate(localEndDate.value)}`
  }

  return t('dates.selectDateRange')
})

const formatDate = (dateStr: string): string => {
  const date = new Date(dateStr + 'T00:00:00')
  const dateLocale = locale.value === 'zh' ? 'zh-CN' : 'en-US'
  return date.toLocaleDateString(dateLocale, { month: 'short', day: 'numeric' })
}

const isPresetActive = (preset: DatePreset): boolean => {
  return activePreset.value === preset.value
}

const selectPreset = (preset: DatePreset) => {
  const range = preset.getRange()
  localStartDate.value = range.start
  localEndDate.value = range.end
  activePreset.value = preset.value
}

const onDateChange = () => {
  // Check if current dates match any preset
  activePreset.value = null
  for (const preset of presets) {
    const range = preset.getRange()
    if (range.start === localStartDate.value && range.end === localEndDate.value) {
      activePreset.value = preset.value
      break
    }
  }
}

function positionDropdown() {
  const container = containerRef.value
  if (!container || !isOpen.value) return

  const inset = 16
  const width = Math.min(320, window.innerWidth - 2 * inset)
  const { left } = container.getBoundingClientRect()
  const viewportLeft = Math.max(inset, Math.min(left, window.innerWidth - width - inset))
  dropdownLeft.value = viewportLeft - left
}

const toggle = () => {
  isOpen.value = !isOpen.value
  if (isOpen.value) positionDropdown()
}

const apply = () => {
  emit('update:startDate', localStartDate.value)
  emit('update:endDate', localEndDate.value)
  emit('change', {
    startDate: localStartDate.value,
    endDate: localEndDate.value,
    preset: activePreset.value
  })
  isOpen.value = false
  triggerRef.value?.focus()
}

const handleClickOutside = (event: MouseEvent) => {
  if (containerRef.value && !containerRef.value.contains(event.target as Node)) {
    isOpen.value = false
  }
}

const handleEscape = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && !event.defaultPrevented && isOpen.value) {
    event.preventDefault()
    isOpen.value = false
    triggerRef.value?.focus()
  }
}

// Restore the applied range after dismissal, including parent updates from Apply.
watch(isOpen, (open) => {
  if (open) return
  localStartDate.value = props.startDate
  localEndDate.value = props.endDate
  onDateChange()
}, { flush: 'post' })

// Sync local state with props
watch(
  () => props.startDate,
  (val) => {
    localStartDate.value = val
    onDateChange()
  }
)

watch(
  () => props.endDate,
  (val) => {
    localEndDate.value = val
    onDateChange()
  }
)

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  document.addEventListener('keydown', handleEscape, true)
  window.addEventListener('resize', positionDropdown)
  // Initialize active preset detection
  onDateChange()
})

onUnmounted(() => {
  document.removeEventListener('click', handleClickOutside)
  document.removeEventListener('keydown', handleEscape, true)
  window.removeEventListener('resize', positionDropdown)
})
</script>

<style scoped>
.date-picker-trigger {
  @apply flex items-center gap-2;
  @apply rounded-lg px-3 py-2 text-sm;
  border: 1px solid var(--oxa-border-ctrl);
  background: #fff;
  color: #5c6278;
  @apply transition-all duration-200;
  @apply focus:border-[#3478f6] focus:outline-none focus:ring-2 focus:ring-[#3478f6]/30;
  @apply cursor-pointer;
}

.date-picker-trigger:hover {
  border-color: var(--oxa-border-ctrl-hover);
  background: #f4f6fa;
}

.dark .date-picker-trigger {
  border-color: var(--oxa-border-ctrl);
  background: var(--oxa-well);
  color: #d5dbe6;
}

.dark .date-picker-trigger:hover {
  border-color: var(--oxa-border-ctrl-hover);
  background: var(--oxa-hover);
}

.date-picker-trigger-open {
  border-color: #4b90f1;
  box-shadow: 0 0 0 2px rgba(75, 144, 241, 0.22);
}

.date-picker-trigger:focus-visible {
  outline: 2px solid #4b90f1;
  outline-offset: 2px;
}

.date-picker-icon {
  @apply text-[color:var(--oxa-caption)];
}

.date-picker-value {
  @apply font-medium;
}

.date-picker-chevron {
  @apply text-[color:var(--oxa-caption)];
}

.date-picker-dropdown {
  @apply absolute z-[100] mt-2;
  background-color: #ffffff;
  border-radius: 12px;
  border: 1px solid var(--oxa-border);
  box-shadow: var(--oxa-shadow-popover);
  @apply overflow-hidden;
  width: min(320px, calc(100vw - 32px));
}

.dark .date-picker-dropdown {
  background-color: var(--oxa-popover);
  border-color: var(--oxa-border);
  box-shadow: var(--oxa-shadow-popover);
}

.date-picker-presets {
  @apply grid grid-cols-2 gap-1 p-2;
}

.date-picker-preset {
  @apply rounded-[7px] px-3 py-1.5 text-xs font-medium;
  color: var(--oxa-text-2);
  @apply transition-colors duration-150;
}

.date-picker-preset:hover {
  background-color: var(--oxa-hover);
  color: var(--oxa-ink);
}

.date-picker-preset-active {
  background-color: rgba(26, 52, 194, 0.10);
  color: #1a34c2;
}

.dark .date-picker-preset-active {
  background-color: rgba(75, 144, 241, 0.18);
  color: #98b9ff;
}

.date-picker-divider {
  border-top: 1px solid var(--oxa-border);
}

.date-picker-custom {
  @apply flex items-end gap-2 p-3;
}

.date-picker-field {
  @apply min-w-0 flex-1;
}

.date-picker-label {
  @apply mb-1 block text-xs font-medium;
  color: var(--oxa-caption);
}

.date-picker-input {
  @apply w-full rounded-[8px] px-2.5 py-1.5 text-sm;
  background-color: var(--oxa-well);
  border: 1px solid var(--oxa-border-ctrl);
  color: var(--oxa-ink);
  @apply focus:border-[#4b90f1] focus:outline-none focus:ring-2 focus:ring-[#4b90f1]/25;
}

.dark .date-picker-input {
  color-scheme: dark;
}

.date-picker-input::-webkit-calendar-picker-indicator {
  @apply cursor-pointer opacity-60 hover:opacity-100;
}

.date-picker-separator {
  @apply flex items-center justify-center pb-1;
}

@media (max-width: 380px) {
  .date-picker-custom {
    flex-direction: column;
    align-items: stretch;
  }

  .date-picker-separator {
    display: none;
  }
}

.date-picker-actions {
  @apply flex justify-end p-2.5 pt-0;
}

.date-picker-apply {
  @apply rounded-[8px] px-4 py-1.5 text-xs font-medium;
  background-color: #121537;
  color: #ffffff;
  @apply transition-colors duration-150;
}

.date-picker-apply:hover {
  background-color: #1a34c2;
}

.dark .date-picker-apply {
  background-color: #ffffff;
  color: #151520;
}

.dark .date-picker-apply:hover {
  background-color: #1a34c2;
  color: #ffffff;
}

/* Dropdown animation */
.date-picker-dropdown-enter-active,
.date-picker-dropdown-leave-active {
  transition: all 0.2s ease;
}

.date-picker-dropdown-enter-from,
.date-picker-dropdown-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
</style>
