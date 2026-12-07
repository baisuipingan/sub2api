<template>
  <!-- 顶部极简标题区（复刻 Grok 居中大标题的纯粹留白气质） -->
  <div v-if="section !== 'suggestions'" class="wb-welcome-head">
    <h2>{{ t('workbench.chat.welcomeTitle') }}</h2>
    <p v-if="draftProjectUnavailable" class="wb-welcome-warning" role="status">
      {{ t('workbench.chat.projectUnavailable') }}
      <RouterLink :to="newChatRoute" class="wb-welcome-link">
        {{ t('workbench.chat.openNewChat') }}
      </RouterLink>
    </p>
  </div>

  <!-- 输入栏下方的单色极简建议列表（无彩色卡片噪点，悬停微浮浅灰底） -->
  <div v-if="section !== 'header' && !draftProjectUnavailable" class="wb-suggestion-list" role="list">
    <button
      v-for="item in suggestions"
      :key="item.id"
      type="button"
      class="wb-suggestion-row"
      :disabled="disabled"
      @click="handleSelect(item)"
    >
      <Icon :name="item.icon" size="sm" class="wb-suggestion-icon" aria-hidden="true" />
      <span class="wb-suggestion-label">{{ t(item.titleKey) }}</span>
      <span class="wb-suggestion-desc">{{ t(item.descKey) }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

interface SuggestionItem {
  id: string
  icon: 'globe' | 'sparkles' | 'document' | 'search' | 'target'
  titleKey: string
  descKey: string
  promptKey?: string
  isGoal?: boolean
}

const props = defineProps<{
  section?: 'header' | 'suggestions'
  siteLogo?: string
  draftProjectUnavailable?: boolean
  newChatRoute: RouteLocationRaw
  disabled?: boolean
}>()

const emit = defineEmits<{
  pickPrompt: [prompt: string]
  startGoal: []
}>()

const { t } = useI18n()

const suggestions = computed<SuggestionItem[]>(() => [
  {
    id: 'web',
    icon: 'globe',
    titleKey: 'workbench.chat.quickPrompts.webTitle',
    descKey: 'workbench.chat.quickPrompts.webDesc',
    promptKey: 'workbench.chat.quickPrompts.webPrompt',
  },
  {
    id: 'pelican',
    icon: 'sparkles',
    titleKey: 'workbench.chat.quickPrompts.pelicanTitle',
    descKey: 'workbench.chat.quickPrompts.pelicanDesc',
    promptKey: 'workbench.chat.quickPrompts.pelicanPrompt',
  },
  {
    id: 'doc',
    icon: 'document',
    titleKey: 'workbench.chat.quickPrompts.docTitle',
    descKey: 'workbench.chat.quickPrompts.docDesc',
    promptKey: 'workbench.chat.quickPrompts.docPrompt',
  },
  {
    id: 'research',
    icon: 'search',
    titleKey: 'workbench.chat.quickPrompts.researchTitle',
    descKey: 'workbench.chat.quickPrompts.researchDesc',
    promptKey: 'workbench.chat.quickPrompts.researchPrompt',
  },
  {
    id: 'goal',
    icon: 'target',
    titleKey: 'workbench.chat.quickPrompts.goalTitle',
    descKey: 'workbench.chat.quickPrompts.goalDesc',
    isGoal: true,
  },
])

function handleSelect(item: SuggestionItem) {
  if (props.disabled) return
  if (item.isGoal) {
    emit('startGoal')
    return
  }
  if (item.promptKey) {
    emit('pickPrompt', t(item.promptKey))
  }
}
</script>

<style scoped>
.wb-welcome-head {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  margin-bottom: 24px;
}

.wb-welcome-head h2 {
  margin: 0;
  font-size: clamp(26px, 3.6cqw, 32px);
  font-weight: 600;
  letter-spacing: -0.025em;
  line-height: 1.25;
  color: var(--bc-ink);
}

.wb-welcome-warning {
  margin: 4px 0 0;
  font-size: 13px;
  color: #d97706;
}

.wb-welcome-link {
  margin-inline-start: 6px;
  font-weight: 500;
  color: var(--bc-ink);
  text-decoration: underline;
  text-underline-offset: 3px;
}

.wb-suggestion-list {
  display: flex;
  flex-direction: column;
  width: 100%;
  max-width: 680px;
  margin: 18px auto 0;
  gap: 2px;
}

.wb-suggestion-row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  padding: 10px 14px;
  border: 0;
  border-radius: 12px;
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;
}

.wb-suggestion-row:hover:not(:disabled) {
  background: var(--bc-fill-2);
}

.wb-suggestion-row:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.wb-suggestion-icon {
  flex: none;
  color: var(--bc-muted);
  transition: color 140ms ease;
}

.wb-suggestion-row:hover:not(:disabled) .wb-suggestion-icon {
  color: var(--bc-ink);
}

.wb-suggestion-label {
  flex: none;
  font-size: 14px;
  font-weight: 500;
  color: var(--bc-ink);
}

.wb-suggestion-desc {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  color: var(--bc-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

@media (max-width: 640px) {
  .wb-suggestion-desc {
    display: none;
  }
}
</style>
