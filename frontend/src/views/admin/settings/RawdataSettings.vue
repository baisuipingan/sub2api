<template>
  <div class="space-y-6" @keydown.enter="preventParentSubmit">
    <!-- 配置卡片（在 section === 'all' 或 'config' 时显示） -->
    <section
      v-if="showConfigSection"
      class="card overflow-hidden"
      aria-labelledby="rawdata-title"
    >
      <!-- OxaPay 统一卡片头 -->
      <div class="flex flex-wrap items-start justify-between gap-4 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
        <div class="min-w-0">
          <h2 id="rawdata-title" class="text-lg font-semibold text-gray-900 dark:text-white">
            {{ t('admin.settings.rawdata.title') }}
          </h2>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.rawdata.description') }}
          </p>
        </div>
        <div class="flex shrink-0 items-center gap-3">
          <div v-if="config && !loading && !loadError" class="flex items-center gap-2.5">
            <span id="rawdata-enabled-label" class="text-sm font-medium text-gray-700 dark:text-gray-200">
              {{ t('admin.settings.rawdata.enabled') }}
            </span>
            <Toggle
              v-model="config.enabled"
              :disabled="busy || conflict"
              aria-labelledby="rawdata-enabled-label"
            />
          </div>
          <button
            v-if="loadError || conflict"
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="loading"
            @click="loadConfiguration"
          >
            {{ t('admin.settings.rawdata.reload') }}
          </button>
        </div>
      </div>

      <div class="p-6">
        <p v-if="loading" class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
        <p v-else-if="loadError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ loadError }}</p>

        <fieldset v-else-if="config" :disabled="busy || conflict" class="min-w-0 space-y-5">
          <!-- 分组多选 -->
          <div>
            <GroupSelector v-model="config.group_ids" :groups="groups" searchable />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.groupsHint') }}</p>
            <div v-if="unavailableGroupIds.length" class="mt-2 flex flex-wrap gap-2">
              <button
                v-for="id in unavailableGroupIds"
                :key="id"
                type="button"
                class="btn btn-danger-outline btn-sm"
                @click="removeGroup(id)"
              >
                {{ t('admin.settings.rawdata.removeGroup', { id }) }}
              </button>
            </div>
          </div>

          <div class="space-y-2">
            <label for="rawdata-users" class="input-label">
              {{ t(config.user_scope === 'selected' ? 'admin.settings.rawdata.legacyUsers' : 'admin.settings.rawdata.excludedUsers') }}
            </label>
            <p class="text-xs text-gray-500 dark:text-gray-400">
              {{ t(config.user_scope === 'selected' ? 'admin.settings.rawdata.legacyUsersHint' : 'admin.settings.rawdata.excludedUsersHint') }}
            </p>
            <OpenAIFastPolicyUserSelector
              :key="config.user_scope === 'selected' ? 'included' : 'excluded'"
              input-id="rawdata-users"
              :model-value="config.user_ids"
              @update:model-value="updateUserList"
            />
            <button
              v-if="config.user_scope === 'selected'"
              type="button"
              class="btn btn-secondary btn-sm"
              @click="startExclusionList"
            >
              {{ t('admin.settings.rawdata.switchToExclusions') }}
            </button>
          </div>

          <!-- 上游模型白名单 -->
          <div>
            <div class="mb-1.5 flex flex-wrap items-center justify-between gap-2">
              <label for="rawdata-models" class="input-label !mb-0">{{ t('admin.settings.rawdata.models') }}</label>
              <span
                v-if="modelAllowlist.length"
                class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                {{ t('admin.settings.rawdata.modelsParsedCount', { count: modelAllowlist.length }) }}
              </span>
            </div>
            <textarea
              id="rawdata-models"
              v-model="modelText"
              class="input w-full font-mono text-xs leading-relaxed"
              rows="4"
              spellcheck="false"
              placeholder="gpt-6-astra&#10;gpt-6.2-sol&#10;claude-opus-5-5"
              aria-describedby="rawdata-models-hint"
            />
            <p id="rawdata-models-hint" class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.settings.rawdata.modelsHint') }}
            </p>
          </div>

          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.recordsHint') }}</p>

          <div class="grid gap-4 md:grid-cols-2">
            <div>
              <label id="rawdata-mode-label" class="input-label">{{ t('admin.settings.rawdata.storage') }}</label>
              <Select
                v-model="config.storage_mode"
                :options="storageModeOptions"
                :disabled="busy || conflict"
                :aria-label="t('admin.settings.rawdata.storage')"
              />
            </div>
            <div v-if="config.storage_mode === 'local'">
              <label for="rawdata-retention" class="input-label">{{ t('admin.settings.rawdata.retentionHours') }}</label>
              <input
                id="rawdata-retention"
                v-model.number="config.retention_hours"
                class="input w-full tabular-nums"
                type="number"
                min="1"
                max="720"
                step="1"
                aria-describedby="rawdata-retention-hint"
              />
              <p id="rawdata-retention-hint" class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.settings.rawdata.retentionHint') }}
              </p>
            </div>
          </div>

          <!-- 采集熔断与自动封存：保护网关不被采集自身的异常占用拖垮 -->
          <div class="grid gap-4 md:grid-cols-3">
            <div v-for="field in captureLimitFields" :key="field.key">
              <label :for="`rawdata-${field.id}`" class="input-label">{{ t(field.label) }}</label>
              <input
                :id="`rawdata-${field.id}`"
                v-model.number="config[field.key]"
                class="input w-full tabular-nums"
                type="number"
                min="1"
                :max="field.max"
                step="1"
                :disabled="busy || conflict"
                :aria-describedby="`rawdata-${field.id}-hint`"
              />
              <p :id="`rawdata-${field.id}-hint`" class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t(field.hint) }}
              </p>
            </div>
          </div>

          <!-- S3 独立配置区 -->
          <div
            v-if="config.storage_mode === 's3'"
            class="space-y-4 rounded-xl border border-gray-200/80 bg-gray-50/60 p-4 dark:border-dark-600 dark:bg-dark-900/30"
          >
            <p class="text-xs text-gray-600 dark:text-gray-300">{{ t('admin.settings.rawdata.s3Hint') }}</p>
            <div class="grid gap-3 md:grid-cols-2">
              <div v-for="field in s3TextFields" :key="field.key">
                <label :for="`rawdata-s3-${field.key}`" class="input-label">{{ t(field.label) }}</label>
                <input
                  :id="`rawdata-s3-${field.key}`"
                  v-model="s3Form[field.key]"
                  :placeholder="field.key === 'region' ? defaultS3Region : field.placeholder"
                  class="input w-full"
                  autocomplete="off"
                  spellcheck="false"
                />
              </div>
              <div>
                <label for="rawdata-s3-secret" class="input-label">{{ t('admin.backup.s3.secretAccessKey') }}</label>
                <input
                  id="rawdata-s3-secret"
                  v-model="s3Form.secret_access_key"
                  type="password"
                  class="input w-full"
                  autocomplete="new-password"
                  :placeholder="canReuseSecret ? t('admin.backup.s3.secretConfigured') : ''"
                />
              </div>
            </div>

            <div class="grid gap-3 border-t border-gray-200/70 pt-3 dark:border-dark-700 sm:grid-cols-2">
              <div class="flex items-center justify-between gap-3 rounded-lg bg-white px-3 py-2 dark:bg-dark-800/70">
                <span id="rawdata-s3-pathstyle-label" class="text-sm text-gray-700 dark:text-gray-200">
                  {{ t('admin.backup.s3.forcePathStyle') }}
                </span>
                <Toggle
                  v-model="s3Form.force_path_style"
                  :disabled="busy || conflict"
                  aria-labelledby="rawdata-s3-pathstyle-label"
                />
              </div>
              <div class="flex items-center justify-between gap-3 rounded-lg bg-white px-3 py-2 dark:bg-dark-800/70">
                <span id="rawdata-pause-upload-label" class="text-sm text-gray-700 dark:text-gray-200">
                  {{ t('admin.settings.rawdata.pauseUpload') }}
                </span>
                <Toggle
                  v-model="config.pause_upload"
                  :disabled="busy || conflict"
                  aria-labelledby="rawdata-pause-upload-label"
                />
              </div>
            </div>

            <div class="flex justify-end">
              <button type="button" class="btn btn-secondary btn-sm" :disabled="!storageValid" @click="testStorage">
                {{ testingStorage ? t('common.loading') : t('admin.backup.s3.testConnection') }}
              </button>
            </div>
          </div>

          <!-- 本地模式下显式移除已存 S3 密钥（使用 Toggle） -->
          <div
            v-else-if="config.s3?.secret_access_key_configured"
            class="flex items-center justify-between gap-3 rounded-xl border border-gray-200/80 bg-gray-50/60 px-4 py-3 dark:border-dark-600 dark:bg-dark-900/30"
          >
            <span id="rawdata-clear-secret-label" class="text-sm text-gray-700 dark:text-gray-200">
              {{ t('admin.settings.rawdata.clearStoredSecret') }}
            </span>
            <Toggle
              v-model="clearStoredSecret"
              :disabled="busy || conflict"
              aria-labelledby="rawdata-clear-secret-label"
            />
          </div>

          <!-- 独立保存栏 -->
          <div class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 pt-4 dark:border-dark-700">
            <div class="min-w-0 flex-1">
              <p v-if="validationError" class="text-sm text-red-600 dark:text-red-400" role="alert">
                {{ validationError }}
              </p>
              <p
                v-else-if="isDirty"
                class="inline-flex items-center gap-1.5 text-xs font-medium text-amber-600 dark:text-amber-400"
              >
                <span class="h-1.5 w-1.5 rounded-full bg-amber-500" />
                {{ t('admin.settings.rawdata.unsavedChanges') }}
              </p>
            </div>
            <button
              type="button"
              class="btn btn-primary"
              :disabled="Boolean(validationError) || !isDirty"
              @click="save"
            >
              {{ saving ? t('admin.settings.saving') : t('admin.settings.rawdata.save') }}
            </button>
          </div>
        </fieldset>

        <p v-if="conflict" class="mt-3 text-sm text-red-600 dark:text-red-400" role="alert">
          {{ t('admin.settings.rawdata.conflict') }}
        </p>
      </div>
    </section>

    <!-- 仅在数据包 Tab 且初始加载失败时给出状态与重试 -->
    <section v-if="showBatchesSection && !showConfigSection && (loading || loadError)" class="card p-6">
      <p v-if="loading" class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
      <div v-else-if="loadError" class="flex flex-wrap items-center justify-between gap-3">
        <p class="text-sm text-red-600 dark:text-red-400" role="alert">{{ loadError }}</p>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadConfiguration">
          {{ t('admin.settings.rawdata.reload') }}
        </button>
      </div>
    </section>

    <!-- 本机运行状态与数据包管理卡片 -->
    <section v-if="showBatchesSection && config" class="card overflow-hidden">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
        <div class="flex flex-wrap items-center gap-2.5">
          <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.rawdata.batches') }}</h3>
          <span
            v-if="status"
            class="inline-flex items-center rounded-md border border-gray-200/80 bg-gray-50 px-2 py-0.5 text-xs text-gray-600 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300"
          >
            {{ t('admin.settings.rawdata.nodeStatus', { node: status.node, version: status.active_version }) }}
          </span>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="busy || flushing || openRecords <= 0"
            @click="flushOpenBatch"
          >
            {{ flushing ? t('common.loading') : t('admin.settings.rawdata.flushNow') }}
          </button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loadingBatches || busy" @click="loadOperations">
            {{ loadingBatches ? t('common.loading') : t('common.refresh') }}
          </button>
        </div>
      </div>

      <div class="space-y-4 p-6">
        <p v-if="operationsError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ operationsError }}</p>

        <template v-if="status">
          <p v-if="!status.ready" class="text-sm text-amber-700 dark:text-amber-400">{{ t('admin.settings.rawdata.unavailable') }}</p>
          <p v-else-if="status.active_version !== config.version" class="text-sm text-amber-700 dark:text-amber-400">
            {{ t('admin.settings.rawdata.waitingForConfig') }}
          </p>

          <!-- OxaPay 风格紧凑运行指标栏 -->
          <div class="grid grid-cols-2 gap-3 sm:grid-cols-5">
            <div class="rounded-xl border border-gray-200/70 bg-gray-50/60 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/40">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.statOpen') }}</div>
              <div class="mt-1 font-mono text-base font-semibold tabular-nums text-gray-900 dark:text-white">
                {{ openRecords }}
              </div>
            </div>
            <div class="rounded-xl border border-gray-200/70 bg-gray-50/60 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/40">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.statSaved') }}</div>
              <div class="mt-1 font-mono text-base font-semibold tabular-nums text-emerald-600 dark:text-emerald-400">
                {{ status.stats.saved }}
              </div>
            </div>
            <div class="rounded-xl border border-gray-200/70 bg-gray-50/60 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/40">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.statDropped') }}</div>
              <div
                class="mt-1 font-mono text-base font-semibold tabular-nums"
                :class="droppedCount > 0 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-white'"
              >
                {{ droppedCount }}
              </div>
            </div>
            <div class="rounded-xl border border-gray-200/70 bg-gray-50/60 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/40">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.statPending') }}</div>
              <div class="mt-1 font-mono text-base font-semibold tabular-nums text-gray-900 dark:text-white">
                {{ status.stats.pending }}
              </div>
              <p v-if="status.stats.uploading_batch_id" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.settings.rawdata.oneBatchUploading') }}
              </p>
            </div>
            <div class="rounded-xl border border-gray-200/70 bg-gray-50/60 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-900/40">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.statUploaded') }}</div>
              <div class="mt-1 font-mono text-base font-semibold tabular-nums text-gray-900 dark:text-white">
                {{ status.stats.uploaded }}
              </div>
            </div>
          </div>

          <div v-if="openRecords && status.stats.open_records_by_model" class="flex flex-wrap items-center gap-2 text-xs">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.openByModel') }}</span>
            <span
              v-for="(count, model) in status.stats.open_records_by_model"
              :key="model"
              class="inline-flex items-center gap-2 rounded-md bg-gray-50 px-2 py-1 text-gray-700 dark:bg-dark-900 dark:text-gray-200"
            >
              <span class="break-all">{{ model }}</span>
              <span class="font-mono font-semibold tabular-nums">{{ count }}</span>
            </span>
          </div>

          <!-- 丢弃原因明细 -->
          <dl v-if="droppedCount" class="flex flex-wrap gap-2 text-xs">
            <div
              v-for="(count, reason) in status.stats.dropped"
              :key="reason"
              class="inline-flex items-baseline gap-1.5 rounded-md border border-amber-200/80 bg-amber-50/70 px-2 py-1 text-amber-800 dark:border-amber-500/20 dark:bg-amber-500/10 dark:text-amber-300"
            >
              <dt>{{ dropReason(reason) }}</dt>
              <dd class="font-mono font-semibold tabular-nums">{{ count }}</dd>
            </div>
          </dl>

          <p v-if="status.stats.last_upload_error" class="text-sm text-amber-700 dark:text-amber-400">
            {{ t('admin.settings.rawdata.uploadError') }}
          </p>
          <p v-if="status.stats.cleanup_failures" class="text-sm text-amber-700 dark:text-amber-400">
            {{ t('admin.settings.rawdata.cleanupError', { count: status.stats.cleanup_failures }) }}
          </p>
        </template>

        <!-- 按模型汇总进度条（从已封存批次自动聚合） -->
        <div v-if="modelSummary.length" class="space-y-1.5">
          <div class="text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.rawdata.modelProgressTitle') }}
          </div>
          <div class="flex flex-wrap gap-2">
            <span
              v-for="item in modelSummary"
              :key="item.model"
              class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200/80 bg-gray-50/70 px-2.5 py-1 font-mono text-xs text-gray-700 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
            >
              <span>{{ item.model }}</span>
              <span class="rounded bg-white px-1.5 py-0.5 text-[11px] font-semibold tabular-nums text-gray-900 dark:bg-dark-700 dark:text-white">
                {{ item.count }}
              </span>
            </span>
          </div>
        </div>

        <!-- 本机节点提示与批量操作工具条 -->
        <div v-if="batchNode || batches.length" class="flex flex-wrap items-center justify-between gap-2 pt-1">
          <p v-if="batchNode" class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.rawdata.batchNode', { node: batchNode }) }}
          </p>
          <div v-if="batches.length" class="flex flex-wrap items-center gap-2">
            <span v-if="selectedBatchIds.length" class="text-xs font-medium text-gray-600 dark:text-gray-300">
              {{ t('admin.settings.rawdata.selectedCount', { count: selectedBatchIds.length }) }}
            </span>
            <button
              v-if="uploadedLocalBatches.length"
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="busy"
              @click="openCleanUploadedDialog"
            >
              {{ t('admin.settings.rawdata.cleanUploadedLocal', { count: uploadedLocalBatches.length }) }}
            </button>
            <button
              type="button"
              class="btn btn-danger-outline btn-sm"
              :disabled="busy || selectedBatchIds.length === 0"
              @click="openBatchDeleteDialog"
            >
              {{ t('admin.settings.rawdata.batchDelete', { count: selectedBatchIds.length }) }}
            </button>
          </div>
        </div>

        <p v-if="!batches.length && !loadingBatches && !operationsError" class="text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.rawdata.noBatches') }}
        </p>

        <div v-if="batches.length" class="overflow-x-auto rounded-xl border border-gray-200/80 bg-white dark:border-dark-700 dark:bg-dark-800">
          <table class="w-full min-w-[40rem] text-left text-sm text-gray-600 dark:text-gray-300">
            <thead class="border-b border-gray-100 bg-gray-50/70 text-xs dark:border-dark-700 dark:bg-dark-900/40">
              <tr>
                <th class="w-10 px-4 py-2.5" scope="col">
                  <input
                    type="checkbox"
                    class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-800"
                    :checked="allVisibleBatchesSelected"
                    :aria-label="t('admin.settings.rawdata.selectAll')"
                    @change="toggleAllVisibleBatches"
                  />
                </th>
                <th class="px-4 py-2.5 font-medium" scope="col">{{ t('admin.settings.rawdata.file') }}</th>
                <th class="px-4 py-2.5 font-medium" scope="col">{{ t('admin.settings.rawdata.captureDetails') }}</th>
                <th class="px-4 py-2.5 font-medium" scope="col">{{ t('admin.settings.rawdata.fileStatus') }}</th>
                <th class="px-4 py-2.5 text-right font-medium" scope="col">{{ t('common.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="batch in visibleBatches" :key="batch.id" class="transition-colors hover:bg-gray-50/60 dark:hover:bg-dark-700/30">
                <td class="px-4 py-3">
                  <input
                    type="checkbox"
                    class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-800"
                    :checked="selectedBatchIds.includes(batch.id)"
                    :aria-label="batch.filename"
                    @change="toggleBatchSelection(batch.id)"
                  />
                </td>
                <td class="px-4 py-3">
                  <div class="break-all font-mono text-xs font-medium text-gray-900 dark:text-white">{{ batch.filename }}</div>
                  <div class="mt-0.5 text-xs text-gray-400">{{ formatDateTime(batch.created_at, undefined, locale) }}</div>
                </td>
                <td class="px-4 py-3">
                  <div class="font-medium tabular-nums text-gray-800 dark:text-gray-200">
                    {{ t('admin.settings.rawdata.fileDetails', { count: batch.records, size: formatBytes(batch.bytes) }) }}
                  </div>
                  <div class="mt-0.5 break-all font-mono text-xs text-gray-400">
                    {{ Object.keys(batch.models ?? {}).join(', ') }}
                  </div>
                </td>
                <td class="px-4 py-3">
                  <span class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium" :class="batchStatusBadgeClass(localBatchStatus(batch))">
                    {{ batchStatus(localBatchStatus(batch)) }}
                  </span>
                  <!-- 上传进度：自动和手动上传都会显示 -->
                  <div v-if="currentUpload && currentUpload.batch_id === batch.id" class="mt-1.5 w-44 max-w-full">
                    <div
                      class="h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700"
                      role="progressbar"
                      aria-valuemin="0"
                      aria-valuemax="100"
                      :aria-valuenow="uploadPercent(currentUpload)"
                      :aria-label="batch.filename"
                    >
                      <div
                        class="h-full rounded-full bg-primary-500 transition-[width] duration-700 ease-linear"
                        :style="{ width: `${uploadPercent(currentUpload)}%` }"
                      />
                    </div>
                    <div class="mt-1 font-mono text-[11px] tabular-nums text-gray-600 dark:text-gray-300">
                      {{
                        t('admin.settings.rawdata.uploadProgress', {
                          percent: uploadPercent(currentUpload),
                          sent: formatBytes(currentUpload.sent_bytes),
                          total: formatBytes(currentUpload.total_bytes),
                        })
                      }}
                    </div>
                    <div class="font-mono text-[11px] tabular-nums text-gray-500 dark:text-gray-400">
                      {{ uploadSpeedText(currentUpload) }}
                    </div>
                  </div>
                  <p v-else-if="localBatchStatus(batch) === 'failed'" class="mt-1 max-w-[14rem] text-xs text-red-600 dark:text-red-400">
                    {{ uploadFailureReason(batch) }}
                  </p>
                </td>
                <td class="px-4 py-3">
                  <div class="flex justify-end gap-2">
                    <button
                      v-if="canUploadBatch(batch)"
                      type="button"
                      class="btn btn-secondary btn-sm"
                      :disabled="busy || requestingUpload !== null"
                      @click="uploadLocalBatch(batch)"
                    >
                      {{ requestingUpload === batch.id ? t('common.loading') : t('admin.settings.rawdata.upload') }}
                    </button>
                    <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || preparingDownload" @click="downloadLocalBatch(batch)">
                      {{ t('admin.settings.rawdata.download') }}
                    </button>
                    <button type="button" class="btn btn-danger-outline btn-sm" :disabled="busy" @click="openSingleDeleteDialog(batch)">
                      {{ t('common.delete') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="batchPages > 1" class="flex items-center justify-end gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="batchPage <= 1" @click="batchPage--">
            {{ t('pagination.previous') }}
          </button>
          <span class="text-sm text-gray-600 dark:text-gray-300">{{ t('pagination.pageOf', { page: batchPage, total: batchPages }) }}</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="batchPage >= batchPages" @click="batchPage++">
            {{ t('pagination.next') }}
          </button>
        </div>
      </div>
    </section>

    <!-- S3 远端存储桶文件管理卡片（仅在 S3 模式下显示，权限不足自动置灰删除按钮） -->
    <section v-if="showBatchesSection && config && config.storage_mode === 's3'" class="card overflow-hidden">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
        <div class="min-w-0 space-y-1">
          <div class="flex flex-wrap items-center gap-2.5">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.rawdata.s3ObjectsTitle') }}</h3>
            <span
              v-if="s3Capabilities?.checked"
              class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium"
              :class="s3CapabilityBadgeClass"
            >
              {{ s3CapabilityBadgeText }}
            </span>
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.s3ObjectsHint') }}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="btn btn-danger-outline btn-sm"
            :class="!s3CanDelete ? 'cursor-not-allowed opacity-50' : ''"
            :disabled="busy || !s3CanDelete || selectedS3Filenames.length === 0"
            :title="!s3CanDelete ? t('admin.settings.rawdata.s3DeleteNoPermission') : undefined"
            @click="openS3BatchDeleteDialog"
          >
            {{ t('admin.settings.rawdata.s3DeleteSelected', { count: selectedS3Filenames.length }) }}
          </button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loadingS3Objects || busy" @click="loadS3Objects">
            {{ loadingS3Objects ? t('common.loading') : t('common.refresh') }}
          </button>
        </div>
      </div>

      <div class="space-y-3 p-6">
        <p v-if="s3ObjectsError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ s3ObjectsError }}</p>

        <!-- 无列举权限时优雅提示，不报错 -->
        <div
          v-else-if="s3Capabilities?.checked && !s3Capabilities.can_list"
          class="rounded-xl border border-gray-200/80 bg-gray-50/70 px-4 py-3 text-sm text-gray-600 dark:border-dark-600 dark:bg-dark-900/40 dark:text-gray-300"
        >
          {{ t('admin.settings.rawdata.s3ListNoPermission') }}
        </div>

        <template v-else>
          <!-- 有列举权限但无删除权限时的明确提示条 -->
          <div
            v-if="s3Capabilities?.checked && !s3Capabilities.can_delete"
            class="rounded-xl border border-amber-200/80 bg-amber-50/70 px-4 py-2.5 text-xs text-amber-800 dark:border-amber-500/20 dark:bg-amber-500/10 dark:text-amber-300"
          >
            {{ t('admin.settings.rawdata.s3DeleteNoPermission') }}
          </div>

          <p v-if="!s3Objects.length && !loadingS3Objects" class="text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.rawdata.s3ObjectsEmpty') }}
          </p>

          <div v-if="s3Objects.length" class="overflow-x-auto rounded-xl border border-gray-200/80 bg-white dark:border-dark-700 dark:bg-dark-800">
            <table class="w-full min-w-[36rem] text-left text-sm text-gray-600 dark:text-gray-300">
              <thead class="border-b border-gray-100 bg-gray-50/70 text-xs dark:border-dark-700 dark:bg-dark-900/40">
                <tr>
                  <th class="w-10 px-4 py-2.5" scope="col">
                    <input
                      type="checkbox"
                      class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:bg-dark-800"
                      :disabled="!s3CanDelete"
                      :checked="allS3ObjectsSelected"
                      :aria-label="t('admin.settings.rawdata.selectAll')"
                      @change="toggleAllS3Objects"
                    />
                  </th>
                  <th class="px-4 py-2.5 font-medium" scope="col">{{ t('admin.settings.rawdata.file') }}</th>
                  <th class="px-4 py-2.5 font-medium" scope="col">{{ t('admin.settings.rawdata.s3Size') }}</th>
                  <th class="px-4 py-2.5 font-medium" scope="col">{{ t('admin.settings.rawdata.s3LastModified') }}</th>
                  <th class="px-4 py-2.5 text-right font-medium" scope="col">{{ t('common.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                <tr v-for="obj in s3Objects" :key="obj.key" class="transition-colors hover:bg-gray-50/60 dark:hover:bg-dark-700/30">
                  <td class="px-4 py-3">
                    <input
                      type="checkbox"
                      class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 disabled:cursor-not-allowed disabled:opacity-40 dark:border-dark-600 dark:bg-dark-800"
                      :disabled="!s3CanDelete"
                      :checked="selectedS3Filenames.includes(obj.filename)"
                      :aria-label="obj.filename"
                      @change="toggleS3Selection(obj.filename)"
                    />
                  </td>
                  <td class="px-4 py-3">
                    <div class="break-all font-mono text-xs font-medium text-gray-900 dark:text-white">{{ obj.filename }}</div>
                    <div class="mt-0.5 break-all font-mono text-[11px] text-gray-400">{{ obj.key }}</div>
                  </td>
                  <td class="px-4 py-3 font-mono text-xs tabular-nums">{{ formatBytes(obj.bytes) }}</td>
                  <td class="px-4 py-3 text-xs text-gray-500 dark:text-gray-400">
                    {{ obj.last_modified ? formatDateTime(obj.last_modified, undefined, locale) : '-' }}
                  </td>
                  <td class="px-4 py-3 text-right">
                    <button
                      type="button"
                      class="btn btn-secondary btn-sm mr-2"
                      :disabled="busy || preparingDownload"
                      @click="downloadS3Object(obj)"
                    >
                      {{ t('admin.settings.rawdata.download') }}
                    </button>
                    <button
                      type="button"
                      class="btn btn-danger-outline btn-sm"
                      :class="!s3CanDelete ? 'cursor-not-allowed opacity-50' : ''"
                      :disabled="busy || !s3CanDelete"
                      :title="!s3CanDelete ? t('admin.settings.rawdata.s3DeleteNoPermission') : undefined"
                      @click="openS3SingleDeleteDialog(obj.filename)"
                    >
                      {{ t('common.delete') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </section>

    <!-- 本机删除确认弹窗（支持单个、批量、以及清理已上传本地副本） -->
    <ConfirmDialog
      :show="localDeleteDialog.open"
      :title="localDeleteDialog.title"
      :message="localDeleteDialog.message"
      :confirm-text="t('common.delete')"
      danger
      @cancel="closeLocalDeleteDialog"
      @confirm="confirmLocalDelete"
    >
      <div
        v-if="localDeleteDialog.allowS3Option"
        class="rounded-xl border border-gray-200/80 bg-gray-50/70 p-3 dark:border-dark-600 dark:bg-dark-900/40"
      >
        <div class="flex items-center justify-between gap-3">
          <span
            id="rawdata-also-delete-s3-label"
            class="text-sm"
            :class="s3CanDelete ? 'text-gray-700 dark:text-gray-200' : 'text-gray-400 dark:text-gray-500'"
          >
            {{ t('admin.settings.rawdata.alsoDeleteS3') }}
          </span>
          <Toggle
            v-model="localDeleteDialog.alsoDeleteS3"
            :disabled="!s3CanDelete"
            aria-labelledby="rawdata-also-delete-s3-label"
          />
        </div>
        <p v-if="!s3CanDelete" class="mt-1.5 text-xs text-amber-700 dark:text-amber-400">
          {{ t('admin.settings.rawdata.s3DeleteNoPermission') }}
        </p>
      </div>
    </ConfirmDialog>

    <!-- S3 远端删除确认弹窗 -->
    <ConfirmDialog
      :show="s3DeleteTargets.length > 0"
      :title="t('admin.settings.rawdata.s3DeleteTitle')"
      :message="
        s3DeleteTargets.length === 1
          ? t('admin.settings.rawdata.s3DeleteSingleMessage', { name: s3DeleteTargets[0] })
          : t('admin.settings.rawdata.s3DeleteMessage', { count: s3DeleteTargets.length })
      "
      :confirm-text="t('common.delete')"
      danger
      @cancel="s3DeleteTargets = []"
      @confirm="confirmS3Delete"
    />

    <TotpStepUpDialog :controller="stepUp" />
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import * as rawdataAPI from '@/api/admin/rawdata'
import type {
  RawdataBatch,
  RawdataConfig,
  RawdataS3Capabilities,
  RawdataS3Input,
  RawdataS3Object,
  RawdataStatus,
  RawdataUploadProgress,
} from '@/api/admin/rawdata'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import type { AdminGroup } from '@/types'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import { formatBytes, formatDateTime } from '@/utils/format'
import OpenAIFastPolicyUserSelector from './OpenAIFastPolicyUserSelector.vue'

interface Props {
  section?: 'all' | 'batches' | 'config'
}

const props = withDefaults(defineProps<Props>(), {
  section: 'all',
})

const showConfigSection = computed(() => props.section === 'all' || props.section === 'config')
const showBatchesSection = computed(() => props.section === 'all' || props.section === 'batches')

const { t, te, locale } = useI18n()
const appStore = useAppStore()
const stepUp = useStepUp()
const config = ref<RawdataConfig | null>(null)
const groups = ref<AdminGroup[]>([])
const status = ref<RawdataStatus | null>(null)
const batches = ref<RawdataBatch[]>([])
const batchNode = ref('')
const batchPage = ref(1)
const batchPageSize = 25
const selectedBatchIds = ref<string[]>([])
const s3Capabilities = ref<RawdataS3Capabilities | null>(null)
const s3Objects = ref<RawdataS3Object[]>([])
const selectedS3Filenames = ref<string[]>([])
const s3DeleteTargets = ref<string[]>([])
const loadingS3Objects = ref(false)
const s3ObjectsError = ref('')
const modelText = ref('')
const savedRetentionHours = ref(24)
const initialSnapshot = ref('')
const loading = ref(false)
const loadingBatches = ref(false)
const saving = ref(false)
const flushing = ref(false)
const testingStorage = ref(false)
const workingOnBatch = ref(false)
const preparingDownload = ref(false)
const requestingUpload = ref<string | null>(null)
const conflict = ref(false)
const clearStoredSecret = ref(false)
const loadError = ref('')
const operationsError = ref('')
let operationsRevision = 0
let s3ObjectsRevision = 0

const localDeleteDialog = reactive({
  open: false,
  ids: [] as string[],
  singleFilename: '',
  title: '',
  message: '',
  allowS3Option: false,
  alsoDeleteS3: false,
})

const s3Form = reactive<RawdataS3Input>({
  endpoint: '',
  region: '',
  bucket: '',
  prefix: '',
  access_key_id: '',
  secret_access_key: '',
  force_path_style: false,
})
const s3TextFields: {
  key: Exclude<keyof RawdataS3Input, 'force_path_style' | 'secret_access_key'>
  label: string
  placeholder?: string
}[] = [
  { key: 'endpoint', label: 'admin.backup.s3.endpoint', placeholder: 'https://' },
  { key: 'region', label: 'admin.backup.s3.region' },
  { key: 'bucket', label: 'admin.backup.s3.bucket' },
  { key: 'prefix', label: 'admin.backup.s3.prefix', placeholder: t('admin.settings.rawdata.rootPrefix') },
  { key: 'access_key_id', label: 'admin.backup.s3.accessKeyId' },
]

// 与后端 rawdata 包的 DefaultXxxGB / MaxXxxGB 常量保持一致
const captureLimitDefaults = { memory_limit_gb: 5, disk_limit_gb: 30, seal_size_gb: 10 } as const
const captureLimitFields = [
  {
    key: 'memory_limit_gb',
    id: 'memory-limit',
    label: 'admin.settings.rawdata.memoryLimit',
    hint: 'admin.settings.rawdata.memoryLimitHint',
    max: 1024,
  },
  {
    key: 'disk_limit_gb',
    id: 'disk-limit',
    label: 'admin.settings.rawdata.diskLimit',
    hint: 'admin.settings.rawdata.diskLimitHint',
    max: 100_000,
  },
  {
    key: 'seal_size_gb',
    id: 'seal-size',
    label: 'admin.settings.rawdata.sealSize',
    hint: 'admin.settings.rawdata.sealSizeHint',
    max: 10,
  },
] as const

const storageModeOptions = computed(() => [
  { value: 'local', label: t('admin.settings.rawdata.local') },
  { value: 's3', label: t('admin.settings.rawdata.s3') },
])

const busy = computed(() => saving.value || flushing.value || testingStorage.value || workingOnBatch.value)
const batchPages = computed(() => Math.max(1, Math.ceil(batches.value.length / batchPageSize)))
const visibleBatches = computed(() => {
  const offset = (batchPage.value - 1) * batchPageSize
  return batches.value.slice(offset, offset + batchPageSize)
})
const uploadedLocalBatches = computed(() => batches.value.filter(batch => batch.status === 'uploaded'))
const allVisibleBatchesSelected = computed(() =>
  visibleBatches.value.length > 0 && visibleBatches.value.every(batch => selectedBatchIds.value.includes(batch.id)),
)
const s3CanDelete = computed(() => Boolean(s3Capabilities.value?.checked && s3Capabilities.value.can_delete))
const allS3ObjectsSelected = computed(() =>
  s3Objects.value.length > 0 && s3Objects.value.every(obj => selectedS3Filenames.value.includes(obj.filename)),
)

const s3CapabilityBadgeText = computed(() => {
  const caps = s3Capabilities.value
  if (!caps?.checked) return ''
  if (caps.can_list && caps.can_delete) return t('admin.settings.rawdata.s3CapabilitiesFull')
  if (caps.can_list) return t('admin.settings.rawdata.s3CapabilitiesNoDelete')
  return t('admin.settings.rawdata.s3CapabilitiesWriteOnly')
})

const s3CapabilityBadgeClass = computed(() => {
  const caps = s3Capabilities.value
  if (caps?.can_list && caps?.can_delete) {
    return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
  }
  if (caps?.can_list) {
    return 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
})

const currentUpload = computed(() => status.value?.stats.upload ?? null)
/** 有文件在上传或排队时，状态每秒刷新一次以更新进度条 */
const uploadActive = computed(() => {
  const stats = status.value?.stats
  return Boolean(stats?.upload || stats?.uploading_batch_id || stats?.upload_queue?.length)
})
const openRecords = computed(() => status.value?.stats.open_records ?? 0)
const droppedCount = computed(() => Object.values(status.value?.stats.dropped ?? {}).reduce((sum, count) => sum + count, 0))
const unavailableGroupIds = computed(() => config.value?.group_ids.filter(id => !groups.value.some(group => group.id === id)) ?? [])
const modelAllowlist = computed(() => [...new Set(modelText.value.split(/[,，\r\n]+/).map(model => model.trim()).filter(Boolean))])
const modelIdPattern = /^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,191}$/
const invalidModelEntries = computed(() => modelAllowlist.value.filter(model => !modelIdPattern.test(model)))
const defaultS3Region = computed(() => s3Form.endpoint.trim() ? 'auto' : 'us-east-1')

/** 汇总当前节点所有本地已封存批次中各模型的累计条数 */
const modelSummary = computed(() => {
  const counts = new Map<string, number>()
  for (const batch of batches.value) {
    for (const [model, count] of Object.entries(batch.models ?? {})) {
      counts.set(model, (counts.get(model) ?? 0) + count)
    }
  }
  return Array.from(counts.entries())
    .map(([model, count]) => ({ model, count }))
    .sort((a, b) => b.count - a.count || a.model.localeCompare(b.model))
})

const canReuseSecret = computed(() => {
  const saved = config.value?.s3
  const next = storageInput()
  return Boolean(saved?.secret_access_key_configured &&
    s3TextFields.every(({ key }) => saved[key] === next[key]) &&
    saved.force_path_style === next.force_path_style)
})
const storageValid = computed(() => Boolean(
  s3Form.bucket.trim() && s3Form.access_key_id.trim() && (s3Form.secret_access_key || canReuseSecret.value),
))
const retentionHoursForSave = computed(() =>
  config.value?.storage_mode === 'local' ? config.value.retention_hours : savedRetentionHours.value,
)

function buildDraftSnapshot(): string {
  const draft = config.value
  if (!draft) return ''
  return JSON.stringify({
    enabled: draft.enabled,
    group_ids: [...draft.group_ids],
    user_scope: draft.user_scope,
    user_ids: draft.user_scope === 'all' ? [] : [...draft.user_ids],
    model_allowlist: [...modelAllowlist.value],
    retention_hours: retentionHoursForSave.value,
    memory_limit_gb: draft.memory_limit_gb,
    disk_limit_gb: draft.disk_limit_gb,
    seal_size_gb: draft.seal_size_gb,
    storage_mode: draft.storage_mode,
    pause_upload: draft.pause_upload,
    clear_secret_access_key: draft.storage_mode === 'local' ? clearStoredSecret.value : false,
    s3: draft.storage_mode === 's3'
      ? {
          endpoint: s3Form.endpoint.trim(),
          region: s3Form.region.trim(),
          bucket: s3Form.bucket.trim(),
          prefix: s3Form.prefix.trim(),
          access_key_id: s3Form.access_key_id.trim(),
          secret_access_key: s3Form.secret_access_key,
          force_path_style: s3Form.force_path_style,
        }
      : null,
  })
}

const isDirty = computed(() => Boolean(config.value && buildDraftSnapshot() !== initialSnapshot.value))

const validationError = computed(() => {
  const draft = config.value
  if (!draft) return ''
  if (draft.enabled && (!draft.group_ids.length || unavailableGroupIds.value.length > 0)) return t('admin.settings.rawdata.invalidGroups')
  if (draft.enabled && draft.user_scope === 'selected' && !draft.user_ids.length) return t('admin.settings.rawdata.invalidUsers')
  if (draft.enabled && !modelAllowlist.value.length) return t('admin.settings.rawdata.invalidModels')
  if (invalidModelEntries.value.length > 0) {
    return t('admin.settings.rawdata.invalidModelIdDetails', { models: invalidModelEntries.value.slice(0, 5).join(', ') })
  }
  if (modelAllowlist.value.length > 500) return t('admin.settings.rawdata.invalidModelIds')
  if (draft.storage_mode === 'local' && (!Number.isInteger(draft.retention_hours) || draft.retention_hours < 1 || draft.retention_hours > 720)) {
    return t('admin.settings.rawdata.invalidRetention')
  }
  const invalidLimit = captureLimitFields.find(({ key, max }) => {
    const value = draft[key]
    return !Number.isInteger(value) || (value ?? 0) < 1 || (value ?? 0) > max
  })
  if (invalidLimit) {
    return t('admin.settings.rawdata.invalidCaptureLimit', { field: t(invalidLimit.label), max: invalidLimit.max })
  }
  if ((draft.disk_limit_gb ?? 0) < (draft.seal_size_gb ?? 0)) return t('admin.settings.rawdata.invalidDiskBelowSeal')
  if (draft.storage_mode === 's3' && !storageValid.value) return t('admin.settings.rawdata.invalidStorage')
  return ''
})

function applyConfig(value: RawdataConfig) {
  savedRetentionHours.value = value.retention_hours
  config.value = {
    ...value,
    memory_limit_gb: value.memory_limit_gb ?? captureLimitDefaults.memory_limit_gb,
    disk_limit_gb: value.disk_limit_gb ?? captureLimitDefaults.disk_limit_gb,
    seal_size_gb: value.seal_size_gb ?? captureLimitDefaults.seal_size_gb,
    group_ids: value.group_ids ?? [],
    user_ids: value.user_scope === 'all' ? [] : value.user_ids ?? [],
  }
  modelText.value = (value.model_allowlist ?? []).join('\n')
  for (const { key } of s3TextFields) s3Form[key] = value.s3?.[key] ?? ''
  s3Form.force_path_style = value.s3?.force_path_style ?? false
  s3Form.secret_access_key = ''
  clearStoredSecret.value = false
  initialSnapshot.value = buildDraftSnapshot()
}

function storageInput(): RawdataS3Input {
  return {
    endpoint: s3Form.endpoint.trim().replace(/\/+$/, ''),
    region: s3Form.region.trim() || defaultS3Region.value,
    bucket: s3Form.bucket.trim(),
    prefix: s3Form.prefix.trim().replace(/^\/+|\/+$/g, ''),
    access_key_id: s3Form.access_key_id.trim(),
    secret_access_key: s3Form.secret_access_key || undefined,
    force_path_style: s3Form.force_path_style,
  }
}

function preventParentSubmit(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement && !['checkbox', 'radio'].includes(event.target.type)) event.preventDefault()
}

function removeGroup(id: number) {
  if (config.value) config.value.group_ids = config.value.group_ids.filter(groupId => groupId !== id)
}

function updateUserList(ids: number[]) {
  const draft = config.value
  if (!draft) return
  draft.user_ids = ids
  if (draft.user_scope !== 'selected') draft.user_scope = ids.length ? 'excluded' : 'all'
}

function startExclusionList() {
  const draft = config.value
  if (!draft || draft.user_scope !== 'selected') return
  draft.user_scope = 'all'
  draft.user_ids = []
}

function dropReason(reason: string) {
  const key = `admin.settings.rawdata.dropReasons.${reason}`
  return te(key) ? t(key) : reason
}

function localBatchStatus(batch: RawdataBatch) {
  if (batch.status === 'uploaded') return 'uploaded'
  const stats = status.value?.stats
  if (stats?.upload?.batch_id === batch.id || stats?.uploading_batch_id === batch.id) return 'uploading'
  if (stats?.upload_queue?.includes(batch.id)) return 'queued'
  if (stats?.upload_errors?.[batch.id]) return 'failed'
  return batch.status
}

function canUploadBatch(batch: RawdataBatch) {
  if (config.value?.storage_mode !== 's3') return false
  const value = localBatchStatus(batch)
  return value !== 'uploaded' && value !== 'uploading' && value !== 'queued'
}

function uploadPercent(progress: RawdataUploadProgress) {
  if (progress.total_bytes <= 0) return 0
  return Math.min(100, Math.floor((progress.sent_bytes / progress.total_bytes) * 100))
}

function formatDuration(seconds: number) {
  const total = Math.max(0, Math.ceil(seconds))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const pad = (value: number) => String(value).padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

function uploadSpeedText(progress: RawdataUploadProgress) {
  if (progress.bytes_per_second <= 0) return t('admin.settings.rawdata.uploadSpeedMeasuring')
  const remaining = Math.max(0, progress.total_bytes - progress.sent_bytes)
  return t('admin.settings.rawdata.uploadSpeed', {
    speed: formatBytes(progress.bytes_per_second),
    eta: formatDuration(remaining / progress.bytes_per_second),
  })
}

function uploadFailureReason(batch: RawdataBatch) {
  const reason = status.value?.stats.upload_errors?.[batch.id] ?? ''
  const key = `admin.settings.rawdata.uploadFailureReasons.${reason}`
  return te(key) ? t(key) : reason
}

async function uploadLocalBatch(batch: RawdataBatch) {
  if (requestingUpload.value || busy.value) return
  requestingUpload.value = batch.id
  try {
    await stepUp.run(() => rawdataAPI.uploadBatch(batch.id))
    appStore.showSuccess(t('admin.settings.rawdata.uploadQueued', { name: batch.filename }))
    // Always reload local/S3 lists: a fast upload can finish before status ever
    // shows uploading_batch_id, so refreshStatus alone would keep stale rows.
    await loadOperations()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.uploadRequestFailed')
  } finally {
    requestingUpload.value = null
  }
}

function uploadActivity(stats: RawdataStatus['stats'] | undefined) {
  return Boolean(stats?.upload || stats?.uploading_batch_id || stats?.upload_queue?.length)
}

// 只刷新状态（不重新拉文件列表）；上传活动结束或切换批次时再刷新列表。
async function refreshStatus() {
  const previousId = status.value?.stats.uploading_batch_id ?? ''
  const previouslyActive = uploadActivity(status.value?.stats)
  try {
    const next = await rawdataAPI.getStatus()
    status.value = next
    s3Capabilities.value = next.s3_capabilities ?? null
    const nextId = next.stats.uploading_batch_id ?? ''
    if ((previousId && previousId !== nextId) || (previouslyActive && !uploadActivity(next.stats))) {
      void loadOperations()
    }
  } catch {
    // 下一次轮询会重试
  }
}

let statusTimer: ReturnType<typeof setTimeout> | undefined
let pollingStopped = false

function scheduleStatusPoll() {
  clearTimeout(statusTimer)
  statusTimer = undefined
  if (pollingStopped || !uploadActive.value || !showBatchesSection.value) return
  statusTimer = setTimeout(async () => {
    statusTimer = undefined
    await refreshStatus()
    scheduleStatusPoll()
  }, 1000)
}

function stopStatusPoll() {
  pollingStopped = true
  clearTimeout(statusTimer)
  statusTimer = undefined
}

function batchStatus(value: string) {
  const key = `admin.settings.rawdata.batchStatuses.${value}`
  return te(key) ? t(key) : value
}

function batchStatusBadgeClass(value: string) {
  if (value === 'uploaded') {
    return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
  }
  if (value === 'uploading') {
    return 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300'
  }
  if (value === 'queued') {
    return 'bg-sky-50 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300'
  }
  if (value === 'failed') {
    return 'bg-red-50 text-red-700 dark:bg-red-500/15 dark:text-red-300'
  }
  if (value === 'pending') {
    return 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
}

function toggleBatchSelection(id: string) {
  if (selectedBatchIds.value.includes(id)) {
    selectedBatchIds.value = selectedBatchIds.value.filter(item => item !== id)
  } else {
    selectedBatchIds.value = [...selectedBatchIds.value, id]
  }
}

function toggleAllVisibleBatches() {
  const visibleIds = visibleBatches.value.map(batch => batch.id)
  if (allVisibleBatchesSelected.value) {
    selectedBatchIds.value = selectedBatchIds.value.filter(id => !visibleIds.includes(id))
  } else {
    selectedBatchIds.value = [...new Set([...selectedBatchIds.value, ...visibleIds])]
  }
}

function toggleS3Selection(filename: string) {
  if (!s3CanDelete.value) return
  if (selectedS3Filenames.value.includes(filename)) {
    selectedS3Filenames.value = selectedS3Filenames.value.filter(item => item !== filename)
  } else {
    selectedS3Filenames.value = [...selectedS3Filenames.value, filename]
  }
}

function toggleAllS3Objects() {
  if (!s3CanDelete.value) return
  if (allS3ObjectsSelected.value) {
    selectedS3Filenames.value = []
  } else {
    selectedS3Filenames.value = s3Objects.value.map(obj => obj.filename)
  }
}

function reportActionError(error: unknown, fallback: string) {
  if (isStepUpCancelled(error)) return
  if (isStepUpBlocked(error)) {
    const key = stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled'
    appStore.showError(t(key))
    return
  }
  if (extractApiErrorCode(error) === 'RAWDATA_CONFIG_CONFLICT') {
    conflict.value = true
    return
  }
  appStore.showError(extractApiErrorMessage(error, t(fallback)))
}

async function loadConfiguration() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const [settings, availableGroups] = await Promise.all([rawdataAPI.getConfig(), adminAPI.groups.getAll()])
    groups.value = availableGroups
    applyConfig(settings)
    conflict.value = false
    void loadOperations()
  } catch (error) {
    loadError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadOperations() {
  const revision = ++operationsRevision
  loadingBatches.value = true
  operationsError.value = ''
  try {
    const [currentStatus, fileList] = await Promise.all([rawdataAPI.getStatus(), rawdataAPI.listBatches()])
    if (revision !== operationsRevision) return
    status.value = currentStatus
    s3Capabilities.value = currentStatus.s3_capabilities ?? null
    batchNode.value = fileList.node
    batches.value = fileList.batches ?? []
    const validIds = new Set(batches.value.map(batch => batch.id))
    selectedBatchIds.value = selectedBatchIds.value.filter(id => validIds.has(id))
    if (config.value?.storage_mode === 's3') {
      void loadS3Objects()
    } else {
      s3Objects.value = []
      selectedS3Filenames.value = []
      s3ObjectsError.value = ''
    }
  } catch (error) {
    if (revision === operationsRevision) {
      operationsError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.batchesFailed'))
    }
  } finally {
    if (revision === operationsRevision) loadingBatches.value = false
  }
}

async function loadS3Objects() {
  if (config.value?.storage_mode !== 's3') return
  const revision = ++s3ObjectsRevision
  loadingS3Objects.value = true
  s3ObjectsError.value = ''
  try {
    const res = await rawdataAPI.listS3Objects(200)
    if (revision !== s3ObjectsRevision) return
    s3Capabilities.value = res.s3_capabilities
    s3Objects.value = res.objects ?? []
    const validNames = new Set(s3Objects.value.map(obj => obj.filename))
    selectedS3Filenames.value = selectedS3Filenames.value.filter(name => validNames.has(name))
  } catch (error) {
    if (revision === s3ObjectsRevision) {
      s3ObjectsError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.s3ObjectsFailed'))
    }
  } finally {
    if (revision === s3ObjectsRevision) loadingS3Objects.value = false
  }
}

async function save() {
  const draft = config.value
  if (!draft || busy.value || conflict.value || validationError.value || !isDirty.value) return
  saving.value = true
  const payload = {
    expected_version: draft.version,
    enabled: draft.enabled,
    group_ids: [...draft.group_ids],
    user_scope: draft.user_scope,
    user_ids: draft.user_scope === 'all' ? [] : [...draft.user_ids],
    model_allowlist: [...modelAllowlist.value],
    records_per_file: draft.records_per_file,
    archive_format: 'jsonl' as const,
    retention_hours: retentionHoursForSave.value,
    memory_limit_gb: draft.memory_limit_gb,
    disk_limit_gb: draft.disk_limit_gb,
    seal_size_gb: draft.seal_size_gb,
    storage_mode: draft.storage_mode,
    pause_upload: draft.pause_upload,
    clear_secret_access_key: draft.storage_mode === 'local' && clearStoredSecret.value ? true : undefined,
    s3: draft.storage_mode === 's3' ? storageInput() : undefined,
  }
  try {
    applyConfig(await stepUp.run(() => rawdataAPI.updateConfig(payload)))
    appStore.showSuccess(t('admin.settings.rawdata.saved'))
    void loadOperations()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.saveFailed')
  } finally {
    saving.value = false
  }
}

async function flushOpenBatch() {
  if (busy.value || openRecords.value <= 0) return
  flushing.value = true
  try {
    const res = await stepUp.run(() => rawdataAPI.flushBatch())
    if (res.flushed) {
      appStore.showSuccess(t('admin.settings.rawdata.flushed'))
    } else {
      appStore.showError(t('admin.settings.rawdata.nothingToFlush'))
    }
    void loadOperations()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.flushFailed')
  } finally {
    flushing.value = false
  }
}

async function testStorage() {
  if (!config.value || busy.value || conflict.value || !storageValid.value) return
  testingStorage.value = true
  const version = config.value.version
  const input = storageInput()
  try {
    const result = await stepUp.run(() => rawdataAPI.testStorage(version, input))
    if (result.ok) {
      if (result.s3_capabilities?.checked) {
        if (result.s3_capabilities.can_delete) {
          appStore.showSuccess(t('admin.settings.rawdata.s3TestSuccessFull'))
        } else {
          appStore.showSuccess(t('admin.settings.rawdata.s3TestSuccessNoDelete'))
        }
      } else {
        appStore.showSuccess(t('admin.backup.s3.testSuccess'))
      }
    } else {
      appStore.showError(t('admin.backup.s3.testFailed'))
    }
  } catch (error) {
    reportActionError(error, 'admin.backup.s3.testFailed')
  } finally {
    testingStorage.value = false
  }
}

function downloadLocalBatch(batch: RawdataBatch) {
  return download(batch.filename, () => rawdataAPI.prepareBatchDownload(batch.id))
}

function downloadS3Object(object: RawdataS3Object) {
  const filename = object.filename.split('/').pop() || object.filename
  return download(filename, () => rawdataAPI.prepareS3Download(object.filename))
}

async function download(filename: string, prepare: () => Promise<string>) {
  if (busy.value || preparingDownload.value) return
  preparingDownload.value = true
  try {
    const url = await stepUp.run(prepare)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    link.referrerPolicy = 'no-referrer'
    document.body.appendChild(link)
    try {
      link.click()
    } finally {
      link.remove()
    }
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.downloadFailed')
  } finally {
    preparingDownload.value = false
  }
}

function openSingleDeleteDialog(batch: RawdataBatch) {
  localDeleteDialog.ids = [batch.id]
  localDeleteDialog.singleFilename = batch.filename
  localDeleteDialog.title = t('admin.settings.rawdata.deleteTitle')
  localDeleteDialog.message = t('admin.settings.rawdata.deleteMessage', { name: batch.filename })
  localDeleteDialog.allowS3Option = config.value?.storage_mode === 's3' && batch.status === 'uploaded'
  localDeleteDialog.alsoDeleteS3 = false
  localDeleteDialog.open = true
}

function openBatchDeleteDialog() {
  if (selectedBatchIds.value.length === 0) return
  const targetBatches = batches.value.filter(batch => selectedBatchIds.value.includes(batch.id))
  localDeleteDialog.ids = targetBatches.map(batch => batch.id)
  localDeleteDialog.singleFilename = ''
  localDeleteDialog.title = t('admin.settings.rawdata.batchDeleteTitle')
  localDeleteDialog.message = t('admin.settings.rawdata.batchDeleteMessage', { count: targetBatches.length })
  localDeleteDialog.allowS3Option =
    config.value?.storage_mode === 's3' && targetBatches.some(batch => batch.status === 'uploaded')
  localDeleteDialog.alsoDeleteS3 = false
  localDeleteDialog.open = true
}

function openCleanUploadedDialog() {
  const targets = uploadedLocalBatches.value
  if (targets.length === 0) return
  localDeleteDialog.ids = targets.map(batch => batch.id)
  localDeleteDialog.singleFilename = ''
  localDeleteDialog.title = t('admin.settings.rawdata.cleanUploadedLocalTitle')
  localDeleteDialog.message = t('admin.settings.rawdata.cleanUploadedLocalMessage', { count: targets.length })
  localDeleteDialog.allowS3Option = false
  localDeleteDialog.alsoDeleteS3 = false
  localDeleteDialog.open = true
}

function closeLocalDeleteDialog() {
  localDeleteDialog.open = false
  localDeleteDialog.ids = []
  localDeleteDialog.alsoDeleteS3 = false
}

async function confirmLocalDelete() {
  const ids = [...localDeleteDialog.ids]
  const deleteS3 = localDeleteDialog.allowS3Option && localDeleteDialog.alsoDeleteS3 && s3CanDelete.value
  closeLocalDeleteDialog()
  if (!ids.length || busy.value) return
  workingOnBatch.value = true
  try {
    if (ids.length === 1 && !deleteS3) {
      await stepUp.run(() => rawdataAPI.deleteBatch(ids[0]))
      batches.value = batches.value.filter(item => item.id !== ids[0])
      selectedBatchIds.value = selectedBatchIds.value.filter(id => id !== ids[0])
    } else {
      const res = await stepUp.run(() => rawdataAPI.batchDeleteBatches(ids, deleteS3))
      if (res.s3_capabilities) s3Capabilities.value = res.s3_capabilities
      const deletedSet = new Set(res.deleted_ids)
      batches.value = batches.value.filter(item => !deletedSet.has(item.id))
      selectedBatchIds.value = selectedBatchIds.value.filter(id => !deletedSet.has(id))
      const failedCount = Object.keys(res.failed ?? {}).length + Object.keys(res.s3_failed ?? {}).length
      if (failedCount > 0) {
        appStore.showError(t('admin.settings.rawdata.batchDeletePartial', { local: res.deleted_ids.length, failed: failedCount }))
      } else if (res.s3_deleted.length > 0) {
        appStore.showSuccess(
          t('admin.settings.rawdata.batchDeleteWithS3Success', { local: res.deleted_ids.length, s3: res.s3_deleted.length }),
        )
      } else {
        appStore.showSuccess(t('admin.settings.rawdata.batchDeleteSuccess', { count: res.deleted_ids.length }))
      }
    }
    void loadOperations()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.deleteFailed')
  } finally {
    workingOnBatch.value = false
  }
}

function openS3SingleDeleteDialog(filename: string) {
  if (!s3CanDelete.value) return
  s3DeleteTargets.value = [filename]
}

function openS3BatchDeleteDialog() {
  if (!s3CanDelete.value || selectedS3Filenames.value.length === 0) return
  s3DeleteTargets.value = [...selectedS3Filenames.value]
}

async function confirmS3Delete() {
  const targets = [...s3DeleteTargets.value]
  s3DeleteTargets.value = []
  if (!targets.length || busy.value || !s3CanDelete.value) return
  workingOnBatch.value = true
  try {
    const res = await stepUp.run(() => rawdataAPI.deleteS3Objects(targets))
    s3Capabilities.value = res.s3_capabilities
    const deletedSet = new Set(res.deleted)
    s3Objects.value = s3Objects.value.filter(obj => !deletedSet.has(obj.filename))
    selectedS3Filenames.value = selectedS3Filenames.value.filter(name => !deletedSet.has(name))
    if (!res.s3_capabilities.can_delete) {
      selectedS3Filenames.value = []
      appStore.showError(t('admin.settings.rawdata.s3DeleteNoPermission'))
    } else if (Object.keys(res.failed ?? {}).length > 0) {
      appStore.showError(t('admin.settings.rawdata.s3DeleteFailed'))
    } else {
      appStore.showSuccess(t('admin.settings.rawdata.s3DeleteSuccess', { count: res.deleted.length }))
    }
  } catch (error) {
    if (extractApiErrorCode(error) === 'RAWDATA_S3_DELETE_FORBIDDEN' && s3Capabilities.value) {
      s3Capabilities.value = { ...s3Capabilities.value, checked: true, can_delete: false }
      selectedS3Filenames.value = []
    }
    reportActionError(error, 'admin.settings.rawdata.s3DeleteFailed')
  } finally {
    workingOnBatch.value = false
  }
}

onMounted(loadConfiguration)
watch(batchPages, pages => { batchPage.value = Math.min(batchPage.value, pages) })
watch(uploadActive, scheduleStatusPoll)
onActivated(() => {
  pollingStopped = false
  scheduleStatusPoll()
})
onBeforeUnmount(stopStatusPoll)
onDeactivated(() => {
  stopStatusPoll()
  s3Form.secret_access_key = ''
  clearStoredSecret.value = false
  closeLocalDeleteDialog()
  s3DeleteTargets.value = []
  stepUp.onCancel()
})
</script>
