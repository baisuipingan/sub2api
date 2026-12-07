<template>
  <section class="card p-5 sm:p-6" aria-labelledby="workbench-extension-policy-title">
    <div class="mb-5 flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2.5">
          <h2 id="workbench-extension-policy-title" class="text-base font-semibold text-gray-900 dark:text-white">{{ t(prefix + 'title') }}</h2>
          <span
            v-if="policy"
            class="inline-flex items-center gap-1.5 rounded-full bg-blue-500/10 px-2.5 py-0.5 text-xs font-semibold text-blue-700 dark:bg-blue-500/15 dark:text-blue-300"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-blue-500" />
            {{ t('admin.workbench.overview.extensionStatusActive') }}
          </span>
        </div>
        <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">{{ t(prefix + 'hint') }}</p>
      </div>
      <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <form v-if="policy" class="space-y-5" @submit.prevent="save">
      <fieldset class="space-y-4" :disabled="busy">
        <!-- 三项扩展准入策略卡片 -->
        <div class="grid gap-3 sm:grid-cols-3">
          <label class="flex cursor-pointer items-center justify-between gap-3 rounded-2xl border border-gray-200/85 bg-[#fafbfe] px-4 py-3.5 text-sm font-medium text-gray-800 transition-colors hover:border-gray-300 dark:border-white/[0.07] dark:bg-[#191a28] dark:text-gray-200 dark:hover:border-white/[0.14]">
            <span>{{ t(prefix + 'imports') }}</span>
            <input v-model="policy.allow_imports" type="checkbox" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600" />
          </label>
          <label class="flex cursor-pointer items-center justify-between gap-3 rounded-2xl border border-gray-200/85 bg-[#fafbfe] px-4 py-3.5 text-sm font-medium text-gray-800 transition-colors hover:border-gray-300 dark:border-white/[0.07] dark:bg-[#191a28] dark:text-gray-200 dark:hover:border-white/[0.14]">
            <span>{{ t(prefix + 'direct') }}</span>
            <input v-model="policy.allow_direct_mcp" type="checkbox" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600" />
          </label>
          <label class="flex cursor-pointer items-center justify-between gap-3 rounded-2xl border border-gray-200/85 bg-[#fafbfe] px-4 py-3.5 text-sm font-medium text-gray-800 transition-colors hover:border-gray-300 dark:border-white/[0.07] dark:bg-[#191a28] dark:text-gray-200 dark:hover:border-white/[0.14]">
            <span>{{ t(prefix + 'mcp') }}</span>
            <input type="checkbox" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600" :checked="!policy.disabled_builtins.includes(nativeServiceConnectorId)" @change="setConnectorEnabled" />
          </label>
        </div>

        <!-- OAuth 公共客户端配置块 -->
        <div class="space-y-4 rounded-2xl border border-gray-200/85 bg-[#fafbfe] p-4 sm:p-5 dark:border-white/[0.07] dark:bg-[#191a28]">
          <label class="flex cursor-pointer items-center justify-between gap-3 text-sm font-semibold text-gray-900 dark:text-white">
            <span>{{ t(prefix + 'oauth') }}</span>
            <input v-model="oauthEnabled" type="checkbox" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600" />
          </label>
          <template v-if="oauthEnabled">
            <p class="break-words text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'oauthHint') }}</p>
            <div class="rounded-xl border border-gray-200/80 bg-white px-3.5 py-2.5 dark:border-white/[0.06] dark:bg-[#131420]">
              <code class="block break-all font-mono text-xs text-gray-700 dark:text-dark-200">{{ callback }}</code>
            </div>
            <div class="grid gap-3.5 sm:grid-cols-2">
              <label v-for="field in oauthFields" :key="field.key" class="block text-sm">
                <span class="input-label mb-1 block">{{ t(prefix + field.key) }}</span>
                <input v-model.trim="oauth[field.key]" :type="field.type" :maxlength="field.length" class="input" required />
              </label>
            </div>
          </template>
        </div>
      </fieldset>

      <div class="flex items-center gap-3">
        <button class="btn btn-primary btn-sm" type="submit" :disabled="busy">{{ t(busy ? 'common.saving' : 'common.save') }}</button>
      </div>
    </form>
    <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getWorkbenchExtensionPolicy, updateWorkbenchExtensionPolicy } from '@/api/admin/workbench'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, type StepUpController } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import { nativeMCPRedirectPath } from '@/workbench-native/extensions/oauth'
import { nativeServiceConnectorId } from '@/workbench-native/extensions/presets'
import type { NativeExtensionPolicy, NativeMCPPublicClient } from '@/workbench-native/extensions/policy'

const props = defineProps<{ stepUp: StepUpController }>()
const { t } = useI18n()
const app = useAppStore()
const prefix = 'admin.workbenchSettings.extensions.'
const callback = new URL(nativeMCPRedirectPath, window.location.origin).href
const oauthFields = [
  { key: 'name', type: 'text', length: 120 }, { key: 'resource', type: 'url', length: 2048 },
  { key: 'issuer', type: 'url', length: 2048 }, { key: 'authorization_url', type: 'url', length: 2048 },
  { key: 'token_url', type: 'url', length: 2048 }, { key: 'client_id', type: 'text', length: 256 },
  { key: 'read_scope', type: 'text', length: 128 },
] as const
const policy = ref<NativeExtensionPolicy>()
const oauthEnabled = ref(false)
const oauth = ref<NativeMCPPublicClient>({ name: '', resource: '', issuer: '', authorization_url: '', token_url: '', client_id: '', read_scope: '' })
const error = ref('')
const busy = ref(false)

function apply(value: NativeExtensionPolicy) {
  policy.value = value
  oauthEnabled.value = !!value.oauth
  if (value.oauth) oauth.value = { ...value.oauth }
}

function setConnectorEnabled(event: Event) {
  if (!policy.value) return
  const disabled = policy.value.disabled_builtins.filter(entry => entry !== nativeServiceConnectorId)
  if (!(event.target as HTMLInputElement).checked) disabled.push(nativeServiceConnectorId)
  policy.value.disabled_builtins = disabled
}

async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await action() }
  catch (cause) {
    if (isStepUpCancelled(cause)) return
    if (isStepUpBlocked(cause)) {
      error.value = t(stepUpBlockReason(cause) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
    } else if ((cause as { reason?: string } | undefined)?.reason === 'WORKBENCH_EXTENSIONS_INVALID') {
      error.value = t(prefix + 'invalid')
    } else { error.value = t('errors.networkError') }
  } finally { busy.value = false }
}

function load() { return run(async () => apply(await getWorkbenchExtensionPolicy())) }
function save() {
  if (!policy.value) return
  const value = { ...policy.value, oauth: oauthEnabled.value ? { ...oauth.value } : undefined }
  return run(async () => {
    apply(await props.stepUp.run(() => updateWorkbenchExtensionPolicy(value)))
    app.showSuccess(t(prefix + 'saved'))
  })
}
onMounted(load)
</script>
