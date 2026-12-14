<template>
    <BaseDialog
      :show="props.show"
      :title="isEdit ? t('admin.groups.editGroup') : t('admin.groups.createGroup')"
      width="wide"
      @close="closeModal"
    >
      <form
        v-if="!isEdit || editingGroup"
        :id="isEdit ? 'edit-group-form' : 'create-group-form'"
        @submit.prevent="handleSubmit"
        class="space-y-5"
      >
        <div>
          <GroupI18nField
            v-model="form.name"
            v-model:i18n="form.i18n"
            :label="t('admin.groups.form.name')"
            field="name"
            translate-context="group_name"
            required
            :placeholder="isEdit ? undefined : t('admin.groups.enterGroupName')"
            :data-tour="isEdit ? 'edit-group-form-name' : 'group-form-name'"
          />
        </div>
        <div>
          <GroupI18nField
            v-model="form.description"
            v-model:i18n="form.i18n"
            :label="t('admin.groups.form.description')"
            field="description"
            translate-context="group_description"
            multiline
            rows="3"
          />
        </div>
        <div>
          <label class="input-label">{{
            t("admin.groups.form.platform")
          }}</label>
          <Select
            v-model="form.platform"
            :options="platformOptions"
            :disabled="isEdit"
            data-tour="group-form-platform"
            @change="!isEdit && (form.copy_accounts_from_group_ids = [])"
          />
          <p class="input-hint">{{ t(isEdit ? "admin.groups.platformNotEditable" : "admin.groups.platformHint") }}</p>
        </div>
        <template v-if="!authStore.isSimpleMode">
        <!-- 从分组复制账号（编辑时） -->
        <div v-if="copyAccountsOptions.length > 0">
          <div class="mb-1.5 flex items-center gap-1">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.copyAccounts.title") }}
            </label>
            <HelpTooltip :content="isEdit ? t('admin.groups.copyAccounts.tooltipEdit') : t('admin.groups.copyAccounts.tooltip')" width-class="w-72">
              <template #trigger>
                <Icon
                  name="questionCircle"
                  size="sm"
                  :stroke-width="2"
                  class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
                />
              </template>
            </HelpTooltip>
          </div>
          <!-- 已选分组标签 -->
          <div
            v-if="form.copy_accounts_from_group_ids.length > 0"
            class="flex flex-wrap gap-1.5 mb-2"
          >
            <span
              v-for="groupId in form.copy_accounts_from_group_ids"
              :key="groupId"
              class="inline-flex items-center gap-1 rounded-full bg-primary-100 px-2.5 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
            >
              {{
                copyAccountsOptions.find((o: any) => o.value === groupId)
                  ?.label || `#${groupId}`
              }}
              <button
                type="button"
                @click="
                  form.copy_accounts_from_group_ids =
                    form.copy_accounts_from_group_ids.filter(
                      (id: any) => id !== groupId,
                    )
                "
                class="ml-0.5 text-primary-500 hover:text-primary-700 dark:hover:text-primary-200"
              >
                <Icon name="x" size="xs" />
              </button>
            </span>
          </div>
          <!-- 分组选择下拉 -->
          <select
            class="input"
            @change="
              (e) => {
                const val = Number((e.target as HTMLSelectElement).value);
                if (
                  val &&
                  !form.copy_accounts_from_group_ids.includes(val)
                ) {
                  form.copy_accounts_from_group_ids.push(val);
                }
                (e.target as HTMLSelectElement).value = '';
              }
            "
          >
            <option value="">
              {{ t("admin.groups.copyAccounts.selectPlaceholder") }}
            </option>
            <option
              v-for="opt in copyAccountsOptions"
              :key="opt.value"
              :value="opt.value"
              :disabled="
                form.copy_accounts_from_group_ids.includes(opt.value)
              "
            >
              {{ opt.label }}
            </option>
          </select>
          <p class="input-hint">
            {{ t(isEdit ? "admin.groups.copyAccounts.hintEdit" : "admin.groups.copyAccounts.hint") }}
          </p>
        </div>
        <div>
          <label class="input-label">{{
            t("admin.groups.form.rateMultiplier")
          }}</label>
          <input
            v-model.number="form.rate_multiplier"
            type="number"
            step="0.001"
            min="0.001"
            required
            class="input"
            data-tour="group-form-multiplier"
          />
          <p v-if="!isEdit" class="input-hint">{{ t("admin.groups.rateMultiplierHint") }}</p>
        </div>
        <div>
          <label class="input-label">{{ t("admin.groups.form.rpmLimit") }}</label>
          <input
            v-model.number="form.rpm_limit"
            type="number"
            min="0"
            step="1"
            class="input"
            :placeholder="t('admin.groups.form.rpmLimitPlaceholder')"
          />
          <p class="input-hint">{{ t("admin.groups.form.rpmLimitHint") }}</p>
        </div>
        <ReasoningEffortPolicyFields
          v-if="supportsReasoningEffortPolicyPlatform(form.platform)"
          :ref="bindReasoningEffortPolicyRef"
          :id-prefix="isEdit ? 'edit-group-reasoning' : 'create-group-reasoning'"
          :platform="form.platform"
          v-model:max-effort="form.max_reasoning_effort"
          v-model:over-limit="form.max_reasoning_effort_over_limit"
          v-model:mappings="form.reasoning_effort_mappings"
        />
        <div v-if="form.subscription_type !== 'subscription'" :data-tour="isEdit ? undefined : 'group-form-exclusive'">
          <div class="mb-1.5 flex items-center gap-1">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.form.exclusive") }}
            </label>
            <!-- Help Tooltip -->
            <HelpTooltip width-class="w-72">
              <template #trigger>
                <Icon
                  name="questionCircle"
                  size="sm"
                  :stroke-width="2"
                  class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
                />
              </template>
              <p class="mb-2 text-xs font-medium">
                {{ t("admin.groups.exclusiveTooltip.title") }}
              </p>
              <p class="mb-2 text-xs leading-relaxed text-gray-300">
                {{ t("admin.groups.exclusiveTooltip.description") }}
              </p>
              <div class="rounded bg-gray-800 p-2 dark:bg-gray-700">
                <p class="text-xs leading-relaxed text-gray-300">
                  <span
                    class="inline-flex items-center gap-1 text-primary-400"
                    ><Icon name="lightbulb" size="xs" />
                    {{ t("admin.groups.exclusiveTooltip.example") }}</span
                  >
                  {{ t("admin.groups.exclusiveTooltip.exampleContent") }}
                </p>
              </div>
            </HelpTooltip>
          </div>
          <div class="flex items-center gap-3">
            <Toggle v-model="form.is_exclusive" />
            <span class="text-sm text-gray-500 dark:text-gray-400">
              {{
                form.is_exclusive
                  ? t("admin.groups.exclusive")
                  : t("admin.groups.public")
              }}
            </span>
          </div>
        </div>
        <div v-if="isEdit">
          <label class="input-label">{{ t("admin.groups.form.status") }}</label>
          <Select v-model="form.status" :options="editStatusOptions" />
        </div>

        <!-- Subscription Configuration -->
        <div class="mt-4 border-t pt-4">
          <div>
            <label class="input-label">{{
              t("admin.groups.subscription.type")
            }}</label>
            <Select
              v-model="form.subscription_type"
              :options="subscriptionTypeOptions"
              :disabled="isEdit"
            />
            <p class="input-hint">
              {{ t(isEdit ? "admin.groups.subscription.typeNotEditable" : "admin.groups.subscription.typeHint") }}
            </p>
          </div>

          <!-- Subscription limits (only show when subscription type is selected) -->
          <div
            v-if="form.subscription_type === 'subscription'"
            class="space-y-4 border-l-2 border-primary-200 pl-4 dark:border-primary-800"
          >
            <div>
              <label class="input-label">{{
                t("admin.groups.subscription.dailyLimit")
              }}</label>
              <input
                v-model.number="form.daily_limit_usd"
                type="number"
                step="0.01"
                min="0"
                class="input"
                :placeholder="t('admin.groups.subscription.noLimit')"
              />
            </div>
            <div>
              <label class="input-label">{{
                t("admin.groups.subscription.weeklyLimit")
              }}</label>
              <input
                v-model.number="form.weekly_limit_usd"
                type="number"
                step="0.01"
                min="0"
                class="input"
                :placeholder="t('admin.groups.subscription.noLimit')"
              />
            </div>
            <div>
              <label class="input-label">{{
                t("admin.groups.subscription.monthlyLimit")
              }}</label>
              <input
                v-model.number="form.monthly_limit_usd"
                type="number"
                step="0.01"
                min="0"
                class="input"
                :placeholder="t('admin.groups.subscription.noLimit')"
              />
            </div>
          </div>
        </div>

        <div class="border-t pt-4">
          <div class="mb-3 flex items-center justify-between gap-3">
            <div>
              <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t("admin.groups.modelAllowlist.title") }}
              </label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t("admin.groups.modelAllowlist.hint") }}
              </p>
            </div>
            <Toggle v-model="modelAllowlistState.enabled" />
          </div>
          <div
            v-if="modelAllowlistState.enabled"
            class="overflow-hidden rounded-lg border border-gray-200 bg-gray-50/50 dark:border-dark-600 dark:bg-dark-800/40"
          >
            <div
              v-if="!modelAllowlistLoading && modelAllowlistState.items.length > 0"
              class="flex items-center justify-between gap-2 border-b border-gray-200 bg-gray-50 px-3 py-2 text-xs dark:border-dark-600 dark:bg-dark-800"
            >
              <span class="text-gray-500 dark:text-gray-400">
                {{
                  t("admin.groups.modelAllowlist.selectedSummary", {
                    selected: modelAllowlistSelectedCount,
                    total: modelAllowlistState.items.length,
                  })
                }}
              </span>
              <div class="flex items-center gap-1.5">
                <button
                  type="button"
                  class="rounded px-2 py-1 font-medium text-primary-600 transition-colors hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                  @click="selectAllModelAllowlistItems(modelAllowlistState)"
                >
                  {{ t("admin.groups.modelAllowlist.selectAll") }}
                </button>
                <button
                  type="button"
                  class="rounded px-2 py-1 font-medium text-gray-600 transition-colors hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
                  @click="invertModelAllowlistSelection(modelAllowlistState)"
                >
                  {{ t("admin.groups.modelAllowlist.invertSelection") }}
                </button>
              </div>
            </div>
            <div
              class="max-h-64 space-y-2 overflow-y-auto p-2"
            >
              <p v-if="modelAllowlistLoading" class="text-xs text-gray-500 dark:text-gray-400">
                {{ t("admin.groups.modelAllowlist.loading") }}
              </p>
              <p
                v-else-if="modelAllowlistState.items.length === 0"
                class="text-xs text-gray-500 dark:text-gray-400"
              >
                {{ t("admin.groups.modelAllowlist.empty") }}
              </p>
              <div
                v-for="(item, index) in modelAllowlistState.items"
                :key="item.id"
                class="flex items-center gap-2 rounded border border-gray-200 bg-white px-3 py-2 dark:border-dark-600 dark:bg-dark-800"
              >
                <input
                  v-model="item.selected"
                  type="checkbox"
                  class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                />
                <span class="min-w-0 flex-1 break-all text-sm text-gray-700 dark:text-gray-300">
                  {{ item.id }}
                  <span
                    v-if="item.id.includes('*')"
                    class="ml-1 rounded bg-primary-50 px-1.5 py-0.5 text-[10px] font-medium text-primary-600 dark:bg-primary-900/30 dark:text-primary-400"
                  >
                    {{ t("admin.groups.modelAllowlist.wildcardTag") }}
                  </span>
                </span>
                <button
                  type="button"
                  :disabled="index === 0"
                  class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700 disabled:opacity-40 dark:hover:bg-dark-600 dark:hover:text-gray-200"
                  @click="moveModelAllowlistItemForMode(index, index - 1)"
                >
                  <Icon name="arrowUp" size="sm" />
                </button>
                <button
                  type="button"
                  :disabled="index === modelAllowlistState.items.length - 1"
                  class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700 disabled:opacity-40 dark:hover:bg-dark-600 dark:hover:text-gray-200"
                  @click="moveModelAllowlistItemForMode(index, index + 1)"
                >
                  <Icon name="arrowDown" size="sm" />
                </button>
              </div>
            </div>
            <div class="border-t border-gray-200 px-3 py-2 dark:border-dark-600">
              <div class="flex items-center gap-2">
                <input
                  v-model="allowlistCustomEntry"
                  type="text"
                  :placeholder="t('admin.groups.modelAllowlist.customPlaceholder')"
                  class="min-w-0 flex-1 rounded border border-gray-300 bg-white px-2 py-1.5 text-sm text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-500 dark:bg-dark-700 dark:text-gray-200"
                  @keydown.enter.prevent="submitAllowlistCustomEntry"
                />
                <button
                  type="button"
                  class="rounded bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700"
                  @click="submitAllowlistCustomEntry"
                >
                  {{ t("admin.groups.modelAllowlist.addCustom") }}
                </button>
              </div>
              <p
                v-if="allowlistCustomErrorKey"
                class="mt-1 text-xs text-red-500"
              >
                {{ t(allowlistCustomErrorKey) }}
              </p>
            </div>
          </div>
        </div>

        <!-- 图片生成计费配置 -->
        <div
          v-if="supportsImagePricingPlatform(form.platform)"
          class="border-t pt-4"
        >
          <label
            class="block mb-2 font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t(imagePricingI18nKey(form.platform, "title")) }}
          </label>
          <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">
            {{ t(imagePricingI18nKey(form.platform, "description")) }}
          </p>
          <div class="mb-4 grid grid-cols-1 gap-3 md:grid-cols-2">
            <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
              <input
                v-model="form.allow_image_generation"
                type="checkbox"
                class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              {{ t(imagePricingI18nKey(form.platform, "allowImageGeneration")) }}
            </label>
            <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
              <input
                v-model="form.image_rate_independent"
                type="checkbox"
                class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              {{ t(imagePricingI18nKey(form.platform, "independentMultiplier")) }}
            </label>
            <label
              v-if="
                form.allow_image_generation &&
                (form.platform === 'composite' || form.platform === 'openai')
              "
              class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300"
            >
              <input
                v-model="form.image_count_billing"
                type="checkbox"
                class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              {{ t("admin.groups.imagePricing.perImageBilling") }}
            </label>
          </div>
          <div
            v-if="form.image_rate_independent"
            class="mb-4"
          >
            <label class="input-label">{{
              t(imagePricingI18nKey(form.platform, "imageMultiplier"))
            }}</label>
            <input
              v-model.number="form.image_rate_multiplier"
              type="number"
              step="0.0001"
              min="0"
              class="input"
              placeholder="1"
            />
          </div>
          <div class="grid grid-cols-3 gap-3">
            <div>
              <label class="input-label">1K ($)</label>
              <input
                v-model.number="form.image_price_1k"
                type="number"
                step="0.001"
                min="0"
                class="input"
                :placeholder="getImagePricePlaceholder(form.platform, 'image_price_1k')"
              />
            </div>
            <div>
              <label class="input-label">2K ($)</label>
              <input
                v-model.number="form.image_price_2k"
                type="number"
                step="0.001"
                min="0"
                class="input"
                :placeholder="getImagePricePlaceholder(form.platform, 'image_price_2k')"
              />
            </div>
            <div>
              <label class="input-label">4K ($)</label>
              <input
                v-model.number="form.image_price_4k"
                type="number"
                step="0.001"
                min="0"
                class="input"
                :placeholder="getImagePricePlaceholder(form.platform, 'image_price_4k')"
              />
            </div>
          </div>
          <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">
            {{ t(imagePricingI18nKey(form.platform, "modeHint")) }}
          </p>
          <div class="mt-2 rounded-lg bg-gray-50 p-3 text-xs text-gray-700 dark:bg-gray-800 dark:text-gray-300">
            <div class="mb-1 font-medium">
              {{ t(imagePricingI18nKey(form.platform, "finalPricePreview")) }}
            </div>
            <div class="grid grid-cols-3 gap-2">
              <div
                v-for="item in imageFinalPricePreview"
                :key="item.label"
              >
                {{ item.label }}: {{ item.value }}
              </div>
            </div>
          </div>
          <div v-if="form.platform === 'gemini' && form.allow_image_generation" class="mt-4 border-t border-dashed border-gray-200 pt-4 dark:border-dark-700">
            <label
              class="flex items-center gap-2 text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              <input
                v-model="form.allow_batch_image_generation"
                type="checkbox"
                class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              {{ t("admin.groups.imagePricing.allowBatchImageGeneration") }}
            </label>
            <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.groups.imagePricing.batchSectionHint") }}
            </p>
            <div
              v-if="form.allow_batch_image_generation"
              class="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2"
            >
              <div>
                <label class="input-label">{{
                  t("admin.groups.imagePricing.batchDiscountMultiplier")
                }}</label>
                <input
                  v-model.number="form.batch_image_discount_multiplier"
                  type="number"
                  step="0.0001"
                  min="0"
                  class="input"
                  placeholder="0.5"
                />
              </div>
              <div>
                <label class="input-label">{{
                  t("admin.groups.imagePricing.batchHoldMultiplier")
                }}</label>
                <input
                  v-model.number="form.batch_image_hold_multiplier"
                  type="number"
                  step="0.0001"
                  min="0"
                  class="input"
                  placeholder="0.6"
                />
              </div>
            </div>
          </div>
          <p
            v-else-if="form.platform !== 'gemini'"
            class="mt-4 border-t border-dashed border-gray-200 pt-4 text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400"
          >
            {{ t("admin.groups.imagePricing.batchGeminiOnlyHint") }}
          </p>
        </div>

        <!-- 视频生成计费配置（仅 Grok 平台） -->
        <div
          v-if="supportsVideoPricingPlatform(form.platform)"
          class="border-t pt-4"
        >
          <label
            class="block mb-2 font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t(videoPricingI18nKey("title")) }}
          </label>
          <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">
            {{ t(videoPricingI18nKey("description")) }}
          </p>
          <div class="mb-4">
            <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
              <input
                v-model="form.video_rate_independent"
                type="checkbox"
                class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              {{ t(videoPricingI18nKey("independentMultiplier")) }}
            </label>
          </div>
          <div
            v-if="form.video_rate_independent"
            class="mb-4"
          >
            <label class="input-label">{{
              t(videoPricingI18nKey("videoMultiplier"))
            }}</label>
            <input
              v-model.number="form.video_rate_multiplier"
              type="number"
              step="0.0001"
              min="0"
              class="input"
              placeholder="1"
            />
          </div>
          <div class="grid grid-cols-3 gap-3">
            <div>
              <label class="input-label">480p ($/s)</label>
              <input
                v-model.number="form.video_price_480p"
                type="number"
                step="0.001"
                min="0"
                class="input"
                :placeholder="getVideoPricePlaceholder(form.platform, 'video_price_480p')"
              />
            </div>
            <div>
              <label class="input-label">720p ($/s)</label>
              <input
                v-model.number="form.video_price_720p"
                type="number"
                step="0.001"
                min="0"
                class="input"
                :placeholder="getVideoPricePlaceholder(form.platform, 'video_price_720p')"
              />
            </div>
            <div>
              <label class="input-label">1080p ($/s)</label>
              <input
                v-model.number="form.video_price_1080p"
                type="number"
                step="0.001"
                min="0"
                class="input"
                :placeholder="getVideoPricePlaceholder(form.platform, 'video_price_1080p')"
              />
            </div>
          </div>
          <div
            class="mt-4 border-t border-dashed border-gray-200 pt-4 dark:border-dark-700"
            :data-testid="`${props.mode}-grok-video-model-prices`"
          >
            <p class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.videoPricing.modelOverridesTitle") }}
            </p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.groups.videoPricing.modelOverridesDescription") }}
            </p>
            <div class="mt-3 space-y-3">
              <div
                v-for="family in videoModelPriceFamilyRows(form.video_model_prices)"
                :key="family.key"
                class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_repeat(3,minmax(0,7rem))] sm:items-end"
              >
                <div class="min-w-0 pb-1 font-mono text-xs text-gray-700 dark:text-gray-300">
                  {{ family.label }}
                </div>
                <label
                  v-for="resolution in grokVideoPriceResolutions"
                  :key="resolution.key"
                  class="block"
                >
                  <span class="mb-1 block text-xs text-gray-500 dark:text-gray-400">
                    {{ resolution.label }} ($/s)
                  </span>
                  <input
                    v-model.number="form.video_model_prices[family.key][resolution.key]"
                    type="number"
                    step="0.001"
                    min="0"
                    class="input"
                    :data-testid="`${props.mode}-grok-video-price-${family.key}-${resolution.key}`"
                  />
                </label>
              </div>
            </div>
          </div>
          <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">
            {{ t(videoPricingI18nKey("modeHint")) }}
          </p>
          <div class="mt-2 rounded-lg bg-gray-50 p-3 text-xs text-gray-700 dark:bg-gray-800 dark:text-gray-300">
            <div class="mb-1 font-medium">
              {{ t(videoPricingI18nKey("finalPricePreview")) }}
            </div>
            <div class="grid grid-cols-3 gap-2">
              <div
                v-for="item in videoFinalPricePreview"
                :key="item.label"
              >
                {{ item.label }}: {{ item.value }}
              </div>
            </div>
          </div>
        </div>

        <!-- 高峰时段倍率配置（仅订阅类型分组） -->
        <div v-if="form.subscription_type === 'subscription'" class="border-t pt-4">
          <div class="mb-4 grid grid-cols-1 gap-3 md:grid-cols-2">
            <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
              <input
                v-model="form.peak_rate_enabled"
                type="checkbox"
                class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              />
              <span>{{ t("admin.groups.peakRate.enable") }}</span>
            </label>
          </div>
          <div
            v-if="form.peak_rate_enabled"
            class="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3"
          >
            <div>
              <label class="input-label">{{ t("admin.groups.peakRate.peakStart") }}</label>
              <input
                v-model="form.peak_start"
                type="time"
                class="input"
              />
            </div>
            <div>
              <label class="input-label">{{ t("admin.groups.peakRate.peakEnd") }}</label>
              <input
                v-model="form.peak_end"
                type="time"
                class="input"
              />
            </div>
            <div>
              <label class="input-label">{{ t("admin.groups.peakRate.peakMultiplier") }}</label>
              <input
                v-model.number="form.peak_rate_multiplier"
                type="number"
                step="0.001"
                min="0"
                class="input"
                placeholder="1"
                :title="t('admin.groups.peakRate.multiplierHint')"
              />
            </div>
          </div>
        </div>

        <!-- 分组利润控制（五个平台 token 请求） -->
        <div v-if="isProfitControlPlatform(form.platform)" class="border-t pt-4">
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input
              v-model="form.profit_control_enabled"
              type="checkbox"
              class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
            />
            <span>{{ t("admin.groups.profitControl.enable") }}</span>
          </label>
          <p class="mb-3 mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              form.profit_control_enabled
                ? t("admin.groups.profitControl.enabledHint")
                : t("admin.groups.profitControl.disabledHint")
            }}
          </p>
          <div
            v-if="form.profit_control_enabled"
            class="mb-3 grid grid-cols-1 gap-3 sm:grid-cols-2"
          >
            <div>
              <label class="input-label">{{ t("admin.groups.profitControl.minMargin") }}</label>
              <input
                v-model.number="form.profit_min_margin_percent"
                type="number"
                step="0.1"
                min="0"
                max="99.99"
                class="input"
                placeholder="0"
                :title="t('admin.groups.profitControl.minMarginHint')"
              />
            </div>
            <div>
              <label class="input-label">{{ t("admin.groups.profitControl.safetyBuffer") }}</label>
              <input
                v-model.number="form.profit_safety_buffer_percent"
                type="number"
                step="0.1"
                min="0"
                max="99.99"
                class="input"
                placeholder="0"
                :title="t('admin.groups.profitControl.safetyBufferHint')"
              />
            </div>
          </div>
        </div>

        <!-- 支持的模型系列（仅 antigravity 平台） -->
        <div v-if="form.platform === 'antigravity'" class="border-t pt-4">
          <div class="mb-1.5 flex items-center gap-1">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.supportedScopes.title") }}
            </label>
            <!-- Help Tooltip -->
            <HelpTooltip :content="t('admin.groups.supportedScopes.tooltip')" width-class="w-72">
              <template #trigger>
                <Icon
                  name="questionCircle"
                  size="sm"
                  :stroke-width="2"
                  class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
                />
              </template>
            </HelpTooltip>
          </div>
          <div class="space-y-2">
            <label class="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                :checked="form.supported_model_scopes.includes('claude')"
                @change="toggleScope('claude')"
                class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-700"
              />
              <span class="text-sm text-gray-700 dark:text-gray-300">{{
                t("admin.groups.supportedScopes.claude")
              }}</span>
            </label>
            <label class="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                :checked="
                  form.supported_model_scopes.includes('gemini_text')
                "
                @change="toggleScope('gemini_text')"
                class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-700"
              />
              <span class="text-sm text-gray-700 dark:text-gray-300">{{
                t("admin.groups.supportedScopes.geminiText")
              }}</span>
            </label>
            <label class="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                :checked="
                  form.supported_model_scopes.includes('gemini_image')
                "
                @change="toggleScope('gemini_image')"
                class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-700"
              />
              <span class="text-sm text-gray-700 dark:text-gray-300">{{
                t("admin.groups.supportedScopes.geminiImage")
              }}</span>
            </label>
          </div>
          <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.groups.supportedScopes.hint") }}
          </p>
        </div>

        <!-- MCP XML 协议注入（仅 antigravity 平台） -->
        <div v-if="form.platform === 'antigravity'" class="border-t pt-4">
          <div class="mb-1.5 flex items-center gap-1">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.mcpXml.title") }}
            </label>
            <HelpTooltip :content="t('admin.groups.mcpXml.tooltip')" width-class="w-72">
              <template #trigger>
                <Icon
                  name="questionCircle"
                  size="sm"
                  :stroke-width="2"
                  class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
                />
              </template>
            </HelpTooltip>
          </div>
          <div class="flex items-center gap-3">
            <Toggle v-model="form.mcp_xml_inject" />
            <span class="text-sm text-gray-500 dark:text-gray-400">
              {{
                form.mcp_xml_inject
                  ? t("admin.groups.mcpXml.enabled")
                  : t("admin.groups.mcpXml.disabled")
              }}
            </span>
          </div>
        </div>

        <!-- Claude Code 客户端限制（仅 anthropic 平台） -->
        <div v-if="form.platform === 'anthropic'" class="border-t pt-4">
          <div class="mb-1.5 flex items-center gap-1">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.claudeCode.title") }}
            </label>
            <!-- Help Tooltip -->
            <HelpTooltip :content="t('admin.groups.claudeCode.tooltip')" width-class="w-72">
              <template #trigger>
                <Icon
                  name="questionCircle"
                  size="sm"
                  :stroke-width="2"
                  class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
                />
              </template>
            </HelpTooltip>
          </div>
          <div class="flex items-center gap-3">
            <Toggle v-model="form.claude_code_only" />
            <span class="text-sm text-gray-500 dark:text-gray-400">
              {{
                form.claude_code_only
                  ? t("admin.groups.claudeCode.enabled")
                  : t("admin.groups.claudeCode.disabled")
              }}
            </span>
          </div>
          <!-- 降级分组选择（仅当启用 claude_code_only 时显示） -->
          <div v-if="form.claude_code_only" class="mt-3">
            <label class="input-label">{{
              t("admin.groups.claudeCode.fallbackGroup")
            }}</label>
            <Select
              v-model="form.fallback_group_id"
              :options="activeFallbackGroupOptions"
              :placeholder="t('admin.groups.claudeCode.noFallback')"
            />
            <p class="input-hint">
              {{ t("admin.groups.claudeCode.fallbackHint") }}
            </p>
          </div>
        </div>

        <!-- Codex 网页搜索按次计费（仅 openai 平台） -->
        <div
          v-if="form.platform === 'openai'"
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
            {{ t("admin.groups.webSearchPricing.title") }}
          </h4>
          <div>
            <label class="input-label">{{
              t("admin.groups.webSearchPricing.pricePerCall")
            }}</label>
            <input
              v-model.number="form.web_search_price_per_call"
              type="number"
              step="0.001"
              min="0"
              placeholder="0.01"
              class="input"
            />
            <p class="input-hint">
              {{ t("admin.groups.webSearchPricing.pricePerCallHint") }}
            </p>
            <div
              class="mt-2 rounded-lg bg-gray-50 p-3 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300"
            >
              {{
                t("admin.groups.webSearchPricing.finalPricePreview", {
                  price: webSearchFinalPricePreview,
                })
              }}
            </div>
          </div>
        </div>

        <!-- 固定账号获取 Codex Model Manifest（仅 openai 平台，仅编辑对话框） -->
        <CodexManifestAccountsField
          v-if="isEdit && form.platform === 'openai' && editingGroup"
          :ref="bindCodexManifestRef"
          :group-id="editingGroup.id"
          :model-value="editCodexManifestConfig"
          @update:model-value="Object.assign(editCodexManifestConfig, $event)"
          :account-names="editCodexManifestAccountNames"
        />


        <div class="border-t border-gray-200 pt-4 mt-4 dark:border-dark-400">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0 flex-1">
              <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t("admin.groups.modelPricing.title") }}</h4>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t("admin.groups.modelPricing.description") }}</p>
            </div>
            <button type="button" class="btn btn-secondary shrink-0 whitespace-nowrap" @click="addGroupPricing(form.model_pricing)">
              <Icon name="plus" size="sm" class="mr-1" />{{ t("admin.groups.modelPricing.add") }}
            </button>
          </div>
          <label class="mt-3 flex items-start gap-2">
            <input v-model="form.long_context_pricing_enabled" type="checkbox" class="mt-0.5" />
            <span><span class="block text-sm text-gray-700 dark:text-gray-300">{{ t("admin.groups.modelPricing.longContext") }}</span><span class="block text-xs text-gray-500">{{ t("admin.groups.modelPricing.longContextHint") }}</span></span>
          </label>
          <div class="mt-3 space-y-2">
            <PricingEntryCard v-for="(entry, index) in form.model_pricing" :key="index" :entry="entry" :platform="form.platform" hide-token-intervals @update="form.model_pricing[index] = $event" @remove="form.model_pricing.splice(index, 1)" />
          </div>
        </div>

        <!-- Grok Voice 显式定价（仅 grok 平台） -->
        <div
          v-if="form.platform === 'grok'"
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-1">
            {{ t("admin.groups.explicitPricing.title") }}
          </h4>
          <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">
            {{ t("admin.groups.explicitPricing.description") }}
          </p>
          <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
            <div>
              <label class="input-label">{{ t("admin.groups.explicitPricing.searchPricePer1k") }}</label>
              <input
                v-model.number="form.search_price_per_1k"
                type="number"
                step="0.000001"
                min="0"
                class="input"
                :placeholder="t('admin.groups.explicitPricing.pricePlaceholder')"
                :data-testid="`${props.mode}-search-price`"
              />
            </div>
            <div>
              <label class="input-label">{{ t("admin.groups.voicePricing.audioRealtimePerMin") }}</label>
              <input
                v-model.number="form.audio_realtime_price_per_min"
                type="number"
                step="0.000001"
                min="0"
                class="input"
                :placeholder="t('admin.groups.voicePricing.pricePlaceholder')"
                :data-testid="`${props.mode}-audio-realtime-price`"
              />
            </div>
            <div>
              <label class="input-label">{{ t("admin.groups.voicePricing.audioTtsPerMillionChars") }}</label>
              <input
                v-model.number="form.audio_tts_price_per_million_chars"
                type="number"
                step="0.000001"
                min="0"
                class="input"
                :placeholder="t('admin.groups.voicePricing.pricePlaceholder')"
                :data-testid="`${props.mode}-audio-tts-price`"
              />
            </div>
            <div>
              <label class="input-label">{{ t("admin.groups.voicePricing.audioSttPerHour") }}</label>
              <input
                v-model.number="form.audio_stt_price_per_hour"
                type="number"
                step="0.000001"
                min="0"
                class="input"
                :placeholder="t('admin.groups.voicePricing.pricePlaceholder')"
                :data-testid="`${props.mode}-audio-stt-price`"
              />
            </div>
          </div>
        </div>
        <!-- OpenAI Fast 开关（OpenAI 与 Composite 平台） -->
        <div
          v-if="supportsGroupOpenAIFast(form.platform)"
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
            {{ t("admin.groups.openaiFast.title") }}
          </h4>
          <div class="flex items-center justify-between gap-4">
            <label class="text-sm text-gray-600 dark:text-gray-400">
              {{ t("admin.groups.openaiFast.force") }}
            </label>
            <Toggle
              :data-testid="`${props.mode}-force-openai-fast`"
              :aria-label="t('admin.groups.openaiFast.force')"
              v-model="form.force_openai_fast"
            />
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
            {{ t("admin.groups.openaiFast.hint") }}
          </p>
          <div class="flex items-center justify-between gap-4 mt-4">
            <label class="text-sm text-gray-600 dark:text-gray-400">
              {{ t("admin.groups.openaiFast.forceUltrafast") }}
            </label>
            <Toggle
              :data-testid="`${props.mode}-force-openai-ultrafast`"
              :aria-label="t('admin.groups.openaiFast.forceUltrafast')"
              v-model="form.force_openai_ultrafast"
            />
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
            {{ t("admin.groups.openaiFast.ultrafastHint") }}
          </p>
          <div class="flex items-center justify-between gap-4 mt-4">
            <label class="text-sm text-gray-600 dark:text-gray-400">
              {{ t("admin.groups.openaiFast.free") }}
            </label>
            <Toggle
              :data-testid="`${props.mode}-free-openai-fast`"
              :aria-label="t('admin.groups.openaiFast.free')"
              v-model="form.free_openai_fast"
            />
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
            {{ t("admin.groups.openaiFast.freeHint") }}
          </p>
        </div>

        <!-- Codex Live 开关（OpenAI 与 Composite 平台） -->
        <div
          v-if="supportsLivePlatform(form.platform)"
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
            {{ t("admin.groups.openaiLive.title") }}
          </h4>
          <div class="flex items-center justify-between">
            <label class="text-sm text-gray-600 dark:text-gray-400">{{
              t("admin.groups.openaiLive.allow")
            }}</label>
            <Toggle
              :model-value="form.allow_live"
              @update:model-value="toggleLive(props.mode)"
            />
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
            {{ t("admin.groups.openaiLive.hint") }}
          </p>
        </div>

        <!-- OpenAI Messages 调度配置（OpenAI 与 Composite 平台） -->
        <div
          v-if="supportsMessagesDispatchPlatform(form.platform)"
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
            {{ t("admin.groups.openaiMessages.title") }}
          </h4>

          <!-- 允许 Messages 调度开关 -->
          <div class="flex items-center justify-between">
            <label class="text-sm text-gray-600 dark:text-gray-400">{{
              t("admin.groups.openaiMessages.allowDispatch")
            }}</label>
            <Toggle v-model="form.allow_messages_dispatch" />
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
            {{ t("admin.groups.openaiMessages.allowDispatchHint") }}
          </p>

          <div
            v-if="
              form.platform === 'openai' && form.allow_messages_dispatch
            "
            class="mt-3"
          >
            <div
              class="relative overflow-hidden rounded-xl border border-gray-200 bg-white shadow-sm dark:border-dark-600 dark:bg-dark-800"
            >
              <div
                class="border-b border-gray-100 bg-gray-50/80 px-4 py-3 dark:border-dark-700 dark:bg-dark-700/50"
              >
                <div class="flex items-center gap-2">
                  <div class="h-2 w-2 rounded-full bg-blue-500"></div>
                  <label
                    class="text-sm font-medium text-gray-900 dark:text-white"
                    >{{
                      t("admin.groups.openaiMessages.familyMappingTitle")
                    }}</label
                  >
                </div>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.groups.openaiMessages.familyMappingHint") }}
                </p>
              </div>
              <div class="p-4">
                <div class="grid gap-4 md:grid-cols-3">
                  <div>
                    <label class="input-label">{{
                      t("admin.groups.openaiMessages.opusModel")
                    }}</label>
                    <input
                      v-model="form.opus_mapped_model"
                      type="text"
                      :placeholder="
                        t('admin.groups.openaiMessages.opusModelPlaceholder')
                      "
                      class="input"
                    />
                  </div>
                  <div>
                    <label class="input-label">{{
                      t("admin.groups.openaiMessages.sonnetModel")
                    }}</label>
                    <input
                      v-model="form.sonnet_mapped_model"
                      type="text"
                      :placeholder="
                        t('admin.groups.openaiMessages.sonnetModelPlaceholder')
                      "
                      class="input"
                    />
                  </div>
                  <div>
                    <label class="input-label">{{
                      t("admin.groups.openaiMessages.haikuModel")
                    }}</label>
                    <input
                      v-model="form.haiku_mapped_model"
                      type="text"
                      :placeholder="
                        t('admin.groups.openaiMessages.haikuModelPlaceholder')
                      "
                      class="input"
                    />
                  </div>
                </div>
              </div>
            </div>

            <div
              class="mt-5 relative overflow-hidden rounded-xl border border-primary-200 bg-white shadow-sm dark:border-primary-900/50 dark:bg-dark-800"
            >
              <div
                class="border-b border-primary-100 bg-primary-50/80 px-4 py-3 dark:border-primary-900/40 dark:bg-primary-900/20"
              >
                <div class="flex items-start justify-between gap-3">
                  <div>
                    <div class="flex items-center gap-2">
                      <div class="h-2 w-2 rounded-full bg-primary-500"></div>
                      <label
                        class="text-sm font-medium text-primary-900 dark:text-primary-100"
                        >{{
                          t("admin.groups.openaiMessages.exactMappingTitle")
                        }}</label
                      >
                    </div>
                    <p
                      class="mt-1 text-xs text-primary-600/90 dark:text-primary-400/90"
                    >
                      {{ t("admin.groups.openaiMessages.exactMappingHint") }}
                    </p>
                  </div>
                </div>
              </div>

              <div class="p-4 bg-gray-50/30 dark:bg-dark-800/30">
                <div
                  v-if="form.exact_model_mappings.length === 0"
                  class="flex items-center justify-between gap-3 rounded-xl border-2 border-dashed border-primary-200 bg-white px-5 py-4 text-sm text-primary-700 transition-colors hover:border-primary-300 dark:border-primary-900/40 dark:bg-dark-800 dark:text-primary-300 dark:hover:border-primary-800"
                >
                  <span>{{
                    t("admin.groups.openaiMessages.noExactMappings")
                  }}</span>
                  <button
                    type="button"
                    @click="addMessagesDispatchMapping"
                    class="flex items-center gap-1.5 text-sm font-medium text-primary-600 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
                  >
                    <Icon name="plus" size="sm" />
                    {{ t("admin.groups.openaiMessages.addExactMapping") }}
                  </button>
                </div>

                <div v-else class="space-y-3">
                  <div
                    v-for="row in form.exact_model_mappings"
                    :key="getMessagesDispatchRowKey(row)"
                    class="group relative rounded-xl border border-gray-200 bg-white p-4 shadow-sm transition-all hover:border-primary-300 hover:shadow-md dark:border-dark-600 dark:bg-dark-700 dark:hover:border-primary-700"
                  >
                    <div class="flex items-center gap-4">
                      <div
                        class="grid flex-1 gap-4 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] md:items-start"
                      >
                        <div>
                          <label class="input-label">{{
                            t("admin.groups.openaiMessages.claudeModel")
                          }}</label>
                          <input
                            v-model="row.claude_model"
                            type="text"
                            :placeholder="
                              t(
                                'admin.groups.openaiMessages.claudeModelPlaceholder',
                              )
                            "
                            class="input bg-gray-50 focus:bg-white dark:bg-dark-800 dark:focus:bg-dark-900"
                          />
                        </div>
                        <div
                          class="hidden md:flex md:justify-center md:pt-7 text-primary-300 dark:text-primary-700"
                        >
                          <Icon
                            name="arrowRight"
                            size="sm"
                            class="transition-transform group-hover:translate-x-1"
                          />
                        </div>
                        <div>
                          <label class="input-label">{{
                            t("admin.groups.openaiMessages.targetModel")
                          }}</label>
                          <input
                            v-model="row.target_model"
                            type="text"
                            :placeholder="
                              t(
                                'admin.groups.openaiMessages.targetModelPlaceholder',
                              )
                            "
                            class="input bg-gray-50 focus:bg-white dark:bg-dark-800 dark:focus:bg-dark-900"
                          />
                        </div>
                      </div>
                      <button
                        type="button"
                        @click="removeMessagesDispatchMapping(row)"
                        class="mt-6 flex h-9 w-9 items-center justify-center rounded-lg text-gray-400 transition-colors hover:bg-red-50 hover:text-red-500 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                        :title="
                          t('admin.groups.openaiMessages.removeExactMapping')
                        "
                      >
                        <Icon name="trash" size="sm" />
                      </button>
                    </div>
                  </div>

                  <button
                    type="button"
                    @click="addMessagesDispatchMapping"
                    class="flex w-full items-center justify-center gap-2 rounded-xl border-2 border-dashed border-gray-300 bg-white py-3 text-sm font-medium text-gray-500 transition-all hover:border-primary-300 hover:bg-primary-50/50 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-400 dark:hover:border-primary-800 dark:hover:bg-primary-900/20 dark:hover:text-primary-400"
                  >
                    <Icon name="plus" size="sm" />
                    {{ t("admin.groups.openaiMessages.addExactMapping") }}
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- 账号过滤控制 (OpenAI/Antigravity/Anthropic/Gemini) -->
        <div
          v-if="
            ['openai', 'antigravity', 'anthropic', 'gemini'].includes(
              form.platform,
            )
          "
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4 space-y-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
            {{ t("admin.groups.accountFilters.title") }}
          </h4>

          <!-- require_oauth_only toggle -->
          <div class="flex items-center justify-between">
            <div>
              <label class="text-sm text-gray-600 dark:text-gray-400"
                >{{ t("admin.groups.accountFilters.oauthOnly") }}</label
              >
              <p class="text-xs text-gray-500 dark:text-gray-400 mt-0.5">
                {{
                  form.require_oauth_only
                    ? t("admin.groups.accountFilters.oauthOnlyEnabled")
                    : t("admin.groups.accountFilters.disabled")
                }}
              </p>
            </div>
            <Toggle v-model="form.require_oauth_only" />
          </div>

          <!-- require_privacy_set toggle -->
          <div class="flex items-center justify-between">
            <div>
              <label class="text-sm text-gray-600 dark:text-gray-400"
                >{{ t("admin.groups.accountFilters.privacySetOnly") }}</label
              >
              <p class="text-xs text-gray-500 dark:text-gray-400 mt-0.5">
                {{
                  form.require_privacy_set
                    ? t("admin.groups.accountFilters.privacySetOnlyEnabled")
                    : t("admin.groups.accountFilters.disabled")
                }}
              </p>
            </div>
            <Toggle v-model="form.require_privacy_set" />
          </div>
        </div>

        <!-- 无效请求兜底（仅 anthropic/antigravity 平台，且非订阅分组） -->
        <div
          v-if="
            ['anthropic', 'antigravity'].includes(form.platform) &&
            form.subscription_type !== 'subscription'
          "
          class="border-t pt-4"
        >
          <label class="input-label">{{
            t("admin.groups.invalidRequestFallback.title")
          }}</label>
          <Select
            v-model="form.fallback_group_id_on_invalid_request"
            :options="activeInvalidRequestFallbackOptions"
            :placeholder="t('admin.groups.invalidRequestFallback.noFallback')"
          />
          <p class="input-hint">
            {{ t("admin.groups.invalidRequestFallback.hint") }}
          </p>
        </div>

        <!-- 模型路由配置（仅 anthropic 平台） -->
        <div v-if="form.platform === 'anthropic'" class="border-t pt-4">
          <div class="mb-1.5 flex items-center gap-1">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.groups.modelRouting.title") }}
            </label>
            <!-- Help Tooltip -->
            <HelpTooltip :content="t('admin.groups.modelRouting.tooltip')" width-class="w-80">
              <template #trigger>
                <Icon
                  name="questionCircle"
                  size="sm"
                  :stroke-width="2"
                  class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
                />
              </template>
            </HelpTooltip>
          </div>
          <!-- 启用开关 -->
          <div class="flex items-center gap-3 mb-3">
            <Toggle v-model="form.model_routing_enabled" />
            <span class="text-sm text-gray-500 dark:text-gray-400">
              {{
                form.model_routing_enabled
                  ? t("admin.groups.modelRouting.enabled")
                  : t("admin.groups.modelRouting.disabled")
              }}
            </span>
          </div>
          <p
            v-if="!form.model_routing_enabled"
            class="text-xs text-gray-500 dark:text-gray-400 mb-3"
          >
            {{ t("admin.groups.modelRouting.disabledHint") }}
          </p>
          <p v-else class="text-xs text-gray-500 dark:text-gray-400 mb-3">
            {{ t("admin.groups.modelRouting.noRulesHint") }}
          </p>
          <!-- 路由规则列表（仅在启用时显示） -->
          <div v-if="form.model_routing_enabled" class="space-y-3">
            <div
              v-for="rule in modelRoutingRules"
              :key="getRuleRenderKey(rule)"
              class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
            >
              <div class="flex items-start gap-3">
                <div class="flex-1 space-y-2">
                  <div>
                    <label class="input-label text-xs">{{
                      t("admin.groups.modelRouting.modelPattern")
                    }}</label>
                    <input
                      v-model="rule.pattern"
                      type="text"
                      class="input text-sm"
                      :placeholder="
                        t('admin.groups.modelRouting.modelPatternPlaceholder')
                      "
                    />
                  </div>
                  <div>
                    <label class="input-label text-xs">{{
                      t("admin.groups.modelRouting.accounts")
                    }}</label>
                    <!-- 已选账号标签 -->
                    <div
                      v-if="rule.accounts.length > 0"
                      class="flex flex-wrap gap-1.5 mb-2"
                    >
                      <span
                        v-for="account in rule.accounts"
                        :key="account.id"
                        class="inline-flex items-center gap-1 rounded-full bg-primary-100 px-2.5 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                      >
                        {{ account.name }}
                        <button
                          type="button"
                          @click="removeSelectedAccount(rule, account.id, isEdit)"
                          class="ml-0.5 text-primary-500 hover:text-primary-700 dark:hover:text-primary-200"
                        >
                          <Icon name="x" size="xs" />
                        </button>
                      </span>
                    </div>
                    <!-- 账号搜索输入框 -->
                    <div class="relative account-search-container">
                      <input
                        v-model="
                          accountSearchKeyword[getRuleSearchKey(rule)]
                        "
                        type="text"
                        class="input text-sm"
                        :placeholder="
                          t(
                            'admin.groups.modelRouting.searchAccountPlaceholder',
                          )
                        "
                        @input="searchAccountsByRule(rule, isEdit)"
                        @focus="onAccountSearchFocus(rule, isEdit)"
                      />
                      <!-- 搜索结果下拉框 -->
                      <div
                        v-if="
                          showAccountDropdown[getRuleSearchKey(rule)] &&
                          accountSearchResults[getRuleSearchKey(rule)]
                            ?.length > 0
                        "
                        class="absolute z-50 mt-1 max-h-48 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:border-dark-600 dark:bg-dark-800"
                      >
                        <button
                          v-for="account in accountSearchResults[
                            getRuleSearchKey(rule)
                          ]"
                          :key="account.id"
                          type="button"
                          @click="selectAccount(rule, account, isEdit)"
                          class="w-full px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
                          :class="{
                            'opacity-50': rule.accounts.some(
                              (a: any) => a.id === account.id,
                            ),
                          }"
                          :disabled="
                            rule.accounts.some((a: any) => a.id === account.id)
                          "
                        >
                          <span>{{ account.name }}</span>
                          <span class="ml-2 text-xs text-gray-400"
                            >#{{ account.id }}</span
                          >
                        </button>
                      </div>
                    </div>
                    <p class="text-xs text-gray-400 mt-1">
                      {{ t("admin.groups.modelRouting.accountsHint") }}
                    </p>
                  </div>
                </div>
                <button
                  type="button"
                  @click="removeRoutingRule(rule)"
                  class="mt-5 p-1.5 text-gray-400 hover:text-red-500 transition-colors"
                  :title="t('admin.groups.modelRouting.removeRule')"
                >
                  <Icon name="trash" size="sm" />
                </button>
              </div>
            </div>
          </div>
          <!-- 添加规则按钮（仅在启用时显示） -->
          <button
            v-if="form.model_routing_enabled"
            type="button"
            @click="addRoutingRule"
            class="mt-3 flex items-center gap-1.5 text-sm text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
          >
            <Icon name="plus" size="sm" />
            {{ t("admin.groups.modelRouting.addRule") }}
          </button>
        </div>
        </template>
      </form>

      <template #footer>
        <div class="flex justify-end gap-3 pt-4">
          <button
            @click="closeEditModal"
            type="button"
            class="btn btn-secondary"
          >
            {{ t("common.cancel") }}
          </button>
          <button
            type="submit"
            :form="isEdit ? 'edit-group-form' : 'create-group-form'"
            :disabled="submitting"
            class="btn btn-primary"
            data-tour="group-form-submit"
          >
            <svg
              v-if="submitting"
              class="-ml-1 mr-2 h-4 w-4 animate-spin"
              fill="none"
              viewBox="0 0 24 24"
            >
              <circle
                class="opacity-25"
                cx="12"
                cy="12"
                r="10"
                stroke="currentColor"
                stroke-width="4"
              ></circle>
              <path
                class="opacity-75"
                fill="currentColor"
                d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
              ></path>
            </svg>
            {{ submitting ? t(isEdit ? "admin.groups.updating" : "admin.groups.creating") : t(isEdit ? "common.update" : "common.create") }}
          </button>
        </div>
      </template>
    </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from "vue";
import BaseDialog from "@/components/common/BaseDialog.vue";
import Select from "@/components/common/Select.vue";
import Toggle from "@/components/common/Toggle.vue";
import HelpTooltip from "@/components/common/HelpTooltip.vue";
import Icon from "@/components/icons/Icon.vue";
import GroupI18nField from "@/components/admin/group/GroupI18nField.vue";
import ReasoningEffortPolicyFields from "@/components/admin/group/ReasoningEffortPolicyFields.vue";
import CodexManifestAccountsField from "@/components/admin/group/CodexManifestAccountsField.vue";
import PricingEntryCard from "@/components/admin/channel/PricingEntryCard.vue";
import {
  invertModelAllowlistSelection,
  selectAllModelAllowlistItems,
} from "@/views/admin/groupModelAllowlist";
import { supportsReasoningEffortPolicyPlatform } from "@/views/admin/groupsReasoningEffort";
import { supportsMessagesDispatchPlatform } from "@/views/admin/groupsMessagesDispatch";
import { supportsGroupOpenAIFast } from "@/views/admin/groupsOpenAIFast";
import { isProfitControlPlatform } from "@/views/admin/groupsProfitControl";
import {
  getImagePricePlaceholder,
  getVideoPricePlaceholder,
  imagePricingI18nKey,
  supportsImagePricingPlatform,
  supportsVideoPricingPlatform,
  videoPricingI18nKey,
} from "@/views/admin/groupsImagePricing";
import {
  grokVideoPriceResolutions,
  videoModelPriceFamilyRows,
} from "@/views/admin/groupsVideoModelPricing";
import { useGroupFormContext } from "./groupFormContext";

const props = defineProps<{
  mode: "create" | "edit";
  show: boolean;
}>();

const isEdit = computed(() => props.mode === "edit");

const {
  accountSearchKeyword,
  accountSearchResults,
  addCreateMessagesDispatchMapping,
  addCreateRoutingRule,
  addEditMessagesDispatchMapping,
  addEditRoutingRule,
  addGroupPricing,
  authStore,
  closeCreateModal,
  closeEditModal,
  copyAccountsGroupOptions,
  copyAccountsGroupOptionsForEdit,
  createAllowlistCustomEntry,
  createAllowlistCustomErrorKey,
  createForm,
  createImageFinalPricePreview,
  createModelAllowlistLoading,
  createModelAllowlistSelectedCount,
  createModelAllowlistState,
  createModelRoutingRules,
  createReasoningEffortPolicyRef,
  createVideoFinalPricePreview,
  createWebSearchFinalPricePreview,
  editAllowlistCustomEntry,
  editAllowlistCustomErrorKey,
  editCodexManifestAccountNames,
  editCodexManifestConfig,
  editCodexManifestRef,
  editForm,
  editImageFinalPricePreview,
  editModelAllowlistLoading,
  editModelAllowlistSelectedCount,
  editModelAllowlistState,
  editModelRoutingRules,
  editReasoningEffortPolicyRef,
  editStatusOptions,
  editVideoFinalPricePreview,
  editWebSearchFinalPricePreview,
  editingGroup,
  fallbackGroupOptions,
  fallbackGroupOptionsForEdit,
  getCreateMessagesDispatchRowKey,
  getCreateRuleRenderKey,
  getCreateRuleSearchKey,
  getEditMessagesDispatchRowKey,
  getEditRuleRenderKey,
  getEditRuleSearchKey,
  handleCreateGroup,
  handleUpdateGroup,
  invalidRequestFallbackOptions,
  invalidRequestFallbackOptionsForEdit,
  moveCreateModelAllowlistItem,
  moveEditModelAllowlistItem,
  onAccountSearchFocus,
  platformOptions,
  removeCreateMessagesDispatchMapping,
  removeCreateRoutingRule,
  removeEditMessagesDispatchMapping,
  removeEditRoutingRule,
  removeSelectedAccount,
  searchAccountsByRule,
  selectAccount,
  showAccountDropdown,
  submitCreateAllowlistCustomEntry,
  submitEditAllowlistCustomEntry,
  submitting,
  subscriptionTypeOptions,
  supportsLivePlatform,
  t,
  toggleCreateScope,
  toggleEditScope,
  toggleLive,
} = useGroupFormContext();

const form = computed(() => (isEdit.value ? editForm : createForm));
const copyAccountsOptions = computed(() =>
  isEdit.value ? copyAccountsGroupOptionsForEdit.value : copyAccountsGroupOptions.value,
);
const modelAllowlistState = computed(() =>
  isEdit.value ? editModelAllowlistState : createModelAllowlistState,
);
const modelAllowlistLoading = computed(() =>
  isEdit.value ? editModelAllowlistLoading.value : createModelAllowlistLoading.value,
);
const modelAllowlistSelectedCount = computed(() =>
  isEdit.value ? editModelAllowlistSelectedCount.value : createModelAllowlistSelectedCount.value,
);
const allowlistCustomEntry = computed({
  get: () => (isEdit.value ? editAllowlistCustomEntry.value : createAllowlistCustomEntry.value),
  set: (value: string) => {
    if (isEdit.value) {
      editAllowlistCustomEntry.value = value;
    } else {
      createAllowlistCustomEntry.value = value;
    }
  },
});
const allowlistCustomErrorKey = computed(() =>
  isEdit.value ? editAllowlistCustomErrorKey.value : createAllowlistCustomErrorKey.value,
);
const activeFallbackGroupOptions = computed(() =>
  isEdit.value ? fallbackGroupOptionsForEdit.value : fallbackGroupOptions.value,
);
const activeInvalidRequestFallbackOptions = computed(() =>
  isEdit.value ? invalidRequestFallbackOptionsForEdit.value : invalidRequestFallbackOptions.value,
);
const imageFinalPricePreview = computed(() =>
  isEdit.value ? editImageFinalPricePreview.value : createImageFinalPricePreview.value,
);
const videoFinalPricePreview = computed(() =>
  isEdit.value ? editVideoFinalPricePreview.value : createVideoFinalPricePreview.value,
);
const webSearchFinalPricePreview = computed(() =>
  isEdit.value ? editWebSearchFinalPricePreview.value : createWebSearchFinalPricePreview.value,
);
const modelRoutingRules = computed(() =>
  isEdit.value ? editModelRoutingRules.value : createModelRoutingRules.value,
);

const bindReasoningEffortPolicyRef = (el: unknown) => {
  if (isEdit.value) {
    editReasoningEffortPolicyRef.value = el ?? null;
  } else {
    createReasoningEffortPolicyRef.value = el ?? null;
  }
};

const bindCodexManifestRef = (el: unknown) => {
  editCodexManifestRef.value = el ?? null;
};

const closeModal = () => {
  if (isEdit.value) {
    closeEditModal();
  } else {
    closeCreateModal();
  }
};

const handleSubmit = () => {
  if (isEdit.value) {
    return handleUpdateGroup();
  }
  return handleCreateGroup();
};

const moveModelAllowlistItemForMode = (from: number, to: number) => {
  if (isEdit.value) {
    moveEditModelAllowlistItem(from, to);
  } else {
    moveCreateModelAllowlistItem(from, to);
  }
};

const submitAllowlistCustomEntry = () => {
  if (isEdit.value) {
    submitEditAllowlistCustomEntry();
  } else {
    submitCreateAllowlistCustomEntry();
  }
};

const toggleScope = (scope: string) => {
  if (isEdit.value) {
    toggleEditScope(scope);
  } else {
    toggleCreateScope(scope);
  }
};

const addMessagesDispatchMapping = () => {
  if (isEdit.value) {
    addEditMessagesDispatchMapping();
  } else {
    addCreateMessagesDispatchMapping();
  }
};

const removeMessagesDispatchMapping = (row: unknown) => {
  if (isEdit.value) {
    removeEditMessagesDispatchMapping(row);
  } else {
    removeCreateMessagesDispatchMapping(row);
  }
};

const getMessagesDispatchRowKey = (row: object) =>
  isEdit.value ? getEditMessagesDispatchRowKey(row) : getCreateMessagesDispatchRowKey(row);

const getRuleRenderKey = (rule: object) =>
  isEdit.value ? getEditRuleRenderKey(rule) : getCreateRuleRenderKey(rule);

const getRuleSearchKey = (rule: object) =>
  isEdit.value ? getEditRuleSearchKey(rule) : getCreateRuleSearchKey(rule);

const addRoutingRule = () => {
  if (isEdit.value) {
    addEditRoutingRule();
  } else {
    addCreateRoutingRule();
  }
};

const removeRoutingRule = (rule: unknown) => {
  if (isEdit.value) {
    removeEditRoutingRule(rule);
  } else {
    removeCreateRoutingRule(rule);
  }
};
</script>
