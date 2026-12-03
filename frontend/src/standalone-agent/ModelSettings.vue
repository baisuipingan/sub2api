<template>
  <WorkbenchChatLayout files-enabled @new-conversation="router.push('/workbench/native')">
    <main class="mx-auto w-full max-w-2xl overflow-auto px-5 py-8 sm:px-8">
      <h1 class="text-lg font-semibold">模型设置</h1>
      <p v-if="settings" class="mt-2 text-sm text-gray-500 dark:text-dark-400">
        {{ settings.configured ? '模型请求通过已配置的 Responses API 发送，设置保存在本机。' : '请配置 Responses API 地址、模型 ID 和对应的 API Key，再开始对话。' }}
      </p>
      <p v-if="settings?.configuration_error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ settings.configuration_error }}</p>
      <form v-if="settings" class="mt-6 space-y-4" @submit.prevent="save">
        <label class="block text-sm font-medium">
          Base URL
          <input v-model.trim="baseUrl" class="input mt-1" type="url" placeholder="https://hahacode.com/v1" autocomplete="off" required />
        </label>
        <label class="block text-sm font-medium">
          模型 ID（多个用逗号分隔）
          <input v-model.trim="model" class="input mt-1" placeholder="填写账号可用的模型 ID" autocomplete="off" required />
        </label>
        <label class="block text-sm font-medium">
          API Key
          <input v-model="key" class="input mt-1" type="password" :placeholder="reusesKey ? '已配置，留空保留' : '输入 API Key'" autocomplete="off" />
        </label>
        <div class="flex flex-wrap items-center gap-3">
          <button type="submit" class="btn btn-primary" :disabled="busy">保存设置</button>
          <RouterLink to="/workbench/native" class="btn btn-ghost">回到对话</RouterLink>
        </div>
      </form>
      <p v-if="error" role="alert" class="mt-4 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="notice" role="status" class="mt-4 text-sm text-gray-500 dark:text-dark-400">{{ notice }}</p>
    </main>
  </WorkbenchChatLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { apiClient } from '@/api/client'
import WorkbenchChatLayout from '@/components/layout/WorkbenchChatLayout.vue'
import { chatError } from '@/utils/workbenchChatError'
import '@/components/workbench/chat/chat.css'

interface ModelSettings {
  base_url: string
  model: string
  has_api_key: boolean
  configured: boolean
  configuration_error?: string
}

const path = '/workbench/standalone/settings'
const router = useRouter()
const settings = ref<ModelSettings>()
const baseUrl = ref('')
const model = ref('')
const key = ref('')
const busy = ref(false)
const error = ref('')
const notice = ref('')
const reusesKey = computed(() => {
  const current = settings.value
  if (!current?.has_api_key) return false
  try { return new URL(baseUrl.value).origin === new URL(current.base_url).origin }
  catch { return false }
})

function update(value: ModelSettings) {
  settings.value = value
  baseUrl.value = value.base_url
  model.value = value.model
  key.value = ''
}

async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const { data } = await apiClient.put<ModelSettings>(path, {
      base_url: baseUrl.value, model: model.value, api_key: key.value.trim() || undefined,
    })
    update(data)
    notice.value = '模型设置已保存。'
  } catch (cause) {
    error.value = chatError(cause)
  } finally {
    busy.value = false
  }
}
onMounted(async () => {
  try { update((await apiClient.get<ModelSettings>(path)).data) }
  catch (cause) { error.value = chatError(cause) }
})
</script>
