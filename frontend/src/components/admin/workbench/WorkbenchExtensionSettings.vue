<template>
  <section class="card p-5 sm:p-6" aria-labelledby="workbench-extension-policy-title">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 id="workbench-extension-policy-title" class="text-base font-semibold text-gray-900 dark:text-white">{{ t(prefix + 'title') }}</h2>
        <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t(prefix + 'hint') }}</p>
      </div>
      <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
    </div>
    <form v-if="policy" class="mt-4 space-y-4" @submit.prevent="save">
      <fieldset class="space-y-4" :disabled="busy">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="flex items-center gap-2 text-sm"><input v-model="policy.allow_imports" type="checkbox" />{{ t(prefix + 'imports') }}</label>
          <label class="flex items-center gap-2 text-sm"><input v-model="policy.allow_direct_mcp" type="checkbox" />{{ t(prefix + 'direct') }}</label>
          <label v-for="plugin in builtinOptions" :key="plugin.id" class="flex items-center gap-2 text-sm">
            <input type="checkbox" :checked="!policy.disabled_builtins.includes(plugin.id)" @change="setBuiltin(plugin.id, $event)" />
            {{ t(prefix + plugin.label) }}
          </label>
        </div>
        <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
          <label class="flex items-center gap-2 text-sm font-medium"><input v-model="oauthEnabled" type="checkbox" />{{ t(prefix + 'oauth') }}</label>
          <template v-if="oauthEnabled">
            <p class="break-words text-xs text-gray-500">{{ t(prefix + 'oauthHint') }}</p>
            <p class="break-all font-mono text-xs text-gray-600 dark:text-dark-300">{{ callback }}</p>
            <div class="grid gap-3 sm:grid-cols-2">
              <label v-for="field in oauthFields" :key="field.key" class="block text-sm">
                {{ t(prefix + field.key) }}
                <input v-model.trim="oauth[field.key]" :type="field.type" :maxlength="field.length" class="input mt-1" required />
              </label>
            </div>
          </template>
        </div>
      </fieldset>
      <button class="btn btn-primary btn-sm" type="submit" :disabled="busy">{{ t(busy ? 'common.saving' : 'common.save') }}</button>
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
import type { NativeExtensionPolicy, NativeMCPPublicClient } from '@/workbench-native/extensions/policy'

const props = defineProps<{ stepUp: StepUpController }>()
const { t } = useI18n()
const app = useAppStore()
const prefix = 'admin.workbenchSettings.extensions.'
const callback = new URL(nativeMCPRedirectPath, window.location.origin).href
const builtinOptions = [
  { id: 'builtin-html', label: 'html' }, { id: 'builtin-workbook', label: 'workbook' }, { id: 'builtin-readonly-mcp', label: 'mcp' },
]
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

function setBuiltin(id: string, event: Event) {
  if (!policy.value) return
  const disabled = policy.value.disabled_builtins.filter(entry => entry !== id)
  if (!(event.target as HTMLInputElement).checked) disabled.push(id)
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
