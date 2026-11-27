<template>
  <BaseDialog :show="Boolean(displayedAnnouncement)" :title="displayedAnnouncement?.title || t('announcements.systemTitle')" width="reading" :z-index="120" @close="closePopup">
    <template v-if="displayedAnnouncement">
      <time :datetime="displayedAnnouncement.created_at" class="mb-4 block text-xs text-gray-500 dark:text-dark-400">{{ formatRelativeWithDateTime(displayedAnnouncement.created_at) }}</time>
      <AnnouncementContent :content="displayedAnnouncement.content" />
    </template>
    <template #footer>
      <button type="button" class="btn btn-primary" data-testid="announcement-popup-dismiss" @click="handleDismiss">
        {{ preview ? t('common.close') : t('announcements.markRead') }}
      </button>
    </template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useAnnouncementStore } from '@/stores/announcements'
import { formatRelativeWithDateTime } from '@/utils/format'
import type { Announcement, UserAnnouncement } from '@/types'
import BaseDialog from './BaseDialog.vue'
import AnnouncementContent from './AnnouncementContent.vue'

type PreviewAnnouncement = Pick<Announcement | UserAnnouncement, 'title' | 'content' | 'created_at'>
const props = withDefaults(defineProps<{ announcement?: PreviewAnnouncement | null; preview?: boolean }>(), { announcement: null, preview: false })
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const announcementStore = useAnnouncementStore()
const appStore = useAppStore()
const authStore = useAuthStore()
const displayedAnnouncement = computed(() => props.preview ? props.announcement : announcementStore.centerOpen ? null : announcementStore.currentPopup)

function closePopup() {
  if (props.preview) emit('close')
  else if (displayedAnnouncement.value) void announcementStore.dismissPopup(false)
}

async function handleDismiss() {
  if (props.preview) {
    closePopup()
    return
  }
  if (!displayedAnnouncement.value) return
  const viewer = authStore.user?.id
  if (!await announcementStore.dismissPopup() && viewer === authStore.user?.id) {
    appStore.showError(t('announcements.readFailed'))
  }
}
</script>
