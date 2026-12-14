<template>
  <div class="space-y-6">
          <!-- Site Settings -->
          <div class="card">
            <div
              class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
            >
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                {{ t("admin.settings.site.title") }}
              </h2>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.site.description") }}
              </p>
            </div>
            <div class="space-y-6 p-6">
              <!-- Backend Mode -->
              <div
                class="flex items-center justify-between rounded-lg border border-amber-200 bg-amber-50 p-4 dark:border-amber-800 dark:bg-amber-900/20"
              >
                <div>
                  <h3 class="text-sm font-medium text-gray-900 dark:text-white">
                    {{ t("admin.settings.site.backendMode") }}
                  </h3>
                  <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.site.backendModeDescription") }}
                  </p>
	                </div>
	                <Toggle v-model="form.backend_mode_enabled" />
	              </div>

	              <div class="grid grid-cols-1 gap-6 md:grid-cols-2">
                <div>
                  <label
                    class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                  >
                    {{ t("admin.settings.site.siteName") }}
                  </label>
                  <input
                    v-model="form.site_name"
                    type="text"
                    class="input"
                    :placeholder="t('admin.settings.site.siteNamePlaceholder')"
                  />
                  <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.site.siteNameHint") }}
                  </p>
                </div>
                <div>
                  <LocalizedField
                    v-model="form.site_subtitle"
                    :i18n="form.site_subtitle_i18n"
                    translate-context="site_subtitle"
                    :label="t('admin.settings.site.siteSubtitle')"
                    :placeholder="t('admin.settings.site.siteSubtitlePlaceholder')"
                    @update:i18n="form.site_subtitle_i18n = $event"
                  />
                  <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.site.siteSubtitleHint") }}
                  </p>
                </div>
              </div>

              <!-- API Base URL -->
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.site.apiBaseUrl") }}
                </label>
                <input
                  v-model="form.api_base_url"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.settings.site.apiBaseUrlPlaceholder')"
                />
                <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.apiBaseUrlHint") }}
                </p>
              </div>

              <!-- 充值跳转配置 -->
              <div
                data-testid="recharge-link-section"
                class="border-t border-gray-100 pt-4 dark:border-dark-700"
              >
                <h3 class="text-sm font-medium text-gray-900 dark:text-white">
                  {{ t("admin.settings.site.rechargeLinkTitle") }}
                </h3>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.rechargeLinkDescription") }}
                </p>

                <div class="mt-4 space-y-4">
                  <div>
                    <label
                      class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                    >
                      {{ t("admin.settings.site.rechargeLinkMode") }}
                    </label>
                    <div class="flex flex-wrap gap-2">
                      <button
                        type="button"
                        class="rounded-md border px-3 py-1.5 text-xs font-medium transition-colors"
                        :class="
                          (form.recharge_link_mode || 'internal') === 'internal'
                            ? 'border-primary-600 bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                            : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-300'
                        "
                        :aria-pressed="(form.recharge_link_mode || 'internal') === 'internal'"
                        @click="form.recharge_link_mode = 'internal'"
                      >
                        {{ t("admin.settings.site.rechargeLinkInternal") }}
                      </button>
                      <button
                        type="button"
                        class="rounded-md border px-3 py-1.5 text-xs font-medium transition-colors"
                        :class="
                          form.recharge_link_mode === 'custom'
                            ? 'border-primary-600 bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                            : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-300'
                        "
                        :aria-pressed="form.recharge_link_mode === 'custom'"
                        @click="form.recharge_link_mode = 'custom'"
                      >
                        {{ t("admin.settings.site.rechargeLinkCustom") }}
                      </button>
                    </div>
                    <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                      {{ t("admin.settings.site.rechargeLinkModeHint") }}
                    </p>
                  </div>

                  <div v-if="form.recharge_link_mode === 'custom'">
                    <label
                      for="recharge-custom-url"
                      class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                    >
                      {{ t("admin.settings.site.rechargeCustomUrl") }}
                    </label>
                    <input
                      id="recharge-custom-url"
                      v-model="form.recharge_custom_url"
                      type="text"
                      class="input font-mono text-sm"
                      :placeholder="t('admin.settings.site.rechargeCustomUrlPlaceholder')"
                    />
                    <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                      {{ t("admin.settings.site.rechargeCustomUrlHint") }}
                    </p>
                    <p
                      v-if="form.recharge_custom_url && !parseRechargeTarget(form.recharge_custom_url)"
                      class="mt-1.5 text-xs text-amber-600 dark:text-amber-400"
                    >
                      {{ t("admin.settings.site.rechargeCustomUrlInvalid") }}
                    </p>
                  </div>
                </div>
              </div>

              <!-- Global Table Preferences -->
              <div class="border-t border-gray-100 pt-4 dark:border-dark-700">
                <h3 class="text-sm font-medium text-gray-900 dark:text-white">
                  {{ t("admin.settings.site.tablePreferencesTitle") }}
                </h3>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.tablePreferencesDescription") }}
                </p>
                <div class="mt-4 grid grid-cols-1 gap-6 md:grid-cols-2">
                  <div>
                    <label
                      class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                    >
                      {{ t("admin.settings.site.tableDefaultPageSize") }}
                    </label>
                    <input
                      v-model.number="form.table_default_page_size"
                      type="number"
                      min="5"
                      max="1000"
                      step="1"
                      class="input w-40"
                    />
                    <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                      {{ t("admin.settings.site.tableDefaultPageSizeHint") }}
                    </p>
                  </div>
                  <div>
                    <label
                      class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                    >
                      {{ t("admin.settings.site.tablePageSizeOptions") }}
                    </label>
                    <input
                      v-model="tablePageSizeOptionsInput"
                      type="text"
                      class="input font-mono text-sm"
                      :placeholder="
                        t('admin.settings.site.tablePageSizeOptionsPlaceholder')
                      "
                    />
                    <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                      {{ t("admin.settings.site.tablePageSizeOptionsHint") }}
                    </p>
                  </div>
                </div>
              </div>

              <!-- Custom Endpoints -->
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.site.customEndpoints.title") }}
                </label>
                <p class="mb-3 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.customEndpoints.description") }}
                </p>

                <div class="space-y-3">
                  <div
                    v-for="(ep, index) in form.custom_endpoints"
                    :key="index"
                    class="rounded-lg border border-gray-200 p-4 dark:border-dark-600"
                  >
                    <div class="mb-3 flex items-center justify-between">
                      <span
                        class="text-sm font-medium text-gray-700 dark:text-gray-300"
                      >
                        {{
                          t("admin.settings.site.customEndpoints.itemLabel", {
                            n: index + 1,
                          })
                        }}
                      </span>
                      <button
                        type="button"
                        class="rounded p-1 text-red-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                        @click="removeEndpoint(index)"
                      >
                        <svg
                          class="h-4 w-4"
                          fill="none"
                          viewBox="0 0 24 24"
                          stroke="currentColor"
                          stroke-width="2"
                        >
                          <path
                            stroke-linecap="round"
                            stroke-linejoin="round"
                            d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                          />
                        </svg>
                      </button>
                    </div>
                    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div>
                        <label
                          class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                        >
                          {{ t("admin.settings.site.customEndpoints.name") }}
                        </label>
                        <input
                          v-model="ep.name"
                          type="text"
                          class="input text-sm"
                          :placeholder="
                            t(
                              'admin.settings.site.customEndpoints.namePlaceholder',
                            )
                          "
                        />
                      </div>
                      <div>
                        <label
                          class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                        >
                          {{
                            t("admin.settings.site.customEndpoints.endpointUrl")
                          }}
                        </label>
                        <input
                          v-model="ep.endpoint"
                          type="url"
                          class="input font-mono text-sm"
                          :placeholder="
                            t(
                              'admin.settings.site.customEndpoints.endpointUrlPlaceholder',
                            )
                          "
                        />
                      </div>
                      <div class="sm:col-span-2">
                        <label
                          class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                        >
                          {{
                            t(
                              "admin.settings.site.customEndpoints.descriptionLabel",
                            )
                          }}
                        </label>
                        <input
                          v-model="ep.description"
                          type="text"
                          class="input text-sm"
                          :placeholder="
                            t(
                              'admin.settings.site.customEndpoints.descriptionPlaceholder',
                            )
                          "
                        />
                      </div>
                    </div>
                  </div>
                </div>

                <button
                  type="button"
                  class="mt-3 flex w-full items-center justify-center gap-2 rounded-lg border-2 border-dashed border-gray-300 px-4 py-2.5 text-sm text-gray-500 transition-colors hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:text-gray-400 dark:hover:border-primary-500 dark:hover:text-primary-400"
                  @click="addEndpoint"
                >
                  <svg
                    class="h-4 w-4"
                    fill="none"
                    viewBox="0 0 24 24"
                    stroke="currentColor"
                    stroke-width="2"
                  >
                    <path
                      stroke-linecap="round"
                      stroke-linejoin="round"
                      d="M12 4v16m8-8H4"
                    />
                  </svg>
                  {{ t("admin.settings.site.customEndpoints.add") }}
                </button>
              </div>

              <!-- Contact Info -->
              <div>
                <LocalizedField
                  v-model="form.contact_info"
                  :i18n="form.contact_info_i18n"
                  translate-context="contact_info"
                  :label="t('admin.settings.site.contactInfo')"
                  :placeholder="t('admin.settings.site.contactInfoPlaceholder')"
                  @update:i18n="form.contact_info_i18n = $event"
                />
                <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.contactInfoHint") }}
                </p>
              </div>

              <!-- Doc URL -->
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.site.docUrl") }}
                </label>
                <input
                  v-model="form.doc_url"
                  type="url"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.settings.site.docUrlPlaceholder')"
                />
                <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.docUrlHint") }}
                </p>
              </div>

              <!-- Site Logo Upload -->
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.site.siteLogo") }}
                </label>
                <ImageUpload
                  v-model="form.site_logo"
                  mode="image"
                  :upload-label="t('admin.settings.site.uploadImage')"
                  :remove-label="t('admin.settings.site.remove')"
                  :hint="t('admin.settings.site.logoHint')"
                  :max-size="300 * 1024"
                />
              </div>

              <!-- Home Content -->
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.site.homeContent") }}
                </label>
                <textarea
                  v-model="form.home_content"
                  rows="6"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.settings.site.homeContentPlaceholder')"
                ></textarea>
                <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.site.homeContentHint") }}
                </p>
                <!-- iframe CSP Warning -->
                <p class="mt-2 text-xs text-amber-600 dark:text-amber-400">
                  {{ t("admin.settings.site.homeContentIframeWarning") }}
                </p>
              </div>

              <!-- Compact Home Page -->
              <div class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700">
                <div>
                  <label class="font-medium text-gray-900 dark:text-white">{{
                    t("admin.settings.site.compactHome")
                  }}</label>
                  <p class="text-sm text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.site.compactHomeHint") }}
                  </p>
                </div>
                <Toggle v-model="form.compact_home_enabled" data-testid="compact-home-toggle" />
              </div>

              <!-- Hide CCS Import Button -->
              <div
                class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
              >
                <div>
                  <label class="font-medium text-gray-900 dark:text-white">{{
                    t("admin.settings.site.hideCcsImportButton")
                  }}</label>
                  <p class="text-sm text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.site.hideCcsImportButtonHint") }}
                  </p>
                </div>
                <Toggle v-model="form.hide_ccs_import_button" />
              </div>
            </div>
          </div>

          <!-- Custom Menu Items -->
          <div class="card">
            <div
              class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
            >
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                {{ t("admin.settings.customMenu.title") }}
              </h2>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.customMenu.description") }}
              </p>
            </div>
            <div class="space-y-4 p-6">
              <!-- Existing menu items -->
              <div
                v-for="(item, index) in form.custom_menu_items"
                :key="item.id || index"
                class="rounded-lg border border-gray-200 p-4 dark:border-dark-600"
              >
                <div class="mb-3 flex items-center justify-between">
                  <span
                    class="text-sm font-medium text-gray-700 dark:text-gray-300"
                  >
                    {{
                      t("admin.settings.customMenu.itemLabel", { n: index + 1 })
                    }}
                  </span>
                  <div class="flex items-center gap-2">
                    <!-- Move up -->
                    <button
                      v-if="index > 0"
                      type="button"
                      class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700"
                      :title="t('admin.settings.customMenu.moveUp')"
                      @click="moveMenuItem(index, -1)"
                    >
                      <svg
                        class="h-4 w-4"
                        fill="none"
                        viewBox="0 0 24 24"
                        stroke="currentColor"
                        stroke-width="2"
                      >
                        <path
                          stroke-linecap="round"
                          stroke-linejoin="round"
                          d="M5 15l7-7 7 7"
                        />
                      </svg>
                    </button>
                    <!-- Move down -->
                    <button
                      v-if="index < form.custom_menu_items.length - 1"
                      type="button"
                      class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700"
                      :title="t('admin.settings.customMenu.moveDown')"
                      @click="moveMenuItem(index, 1)"
                    >
                      <svg
                        class="h-4 w-4"
                        fill="none"
                        viewBox="0 0 24 24"
                        stroke="currentColor"
                        stroke-width="2"
                      >
                        <path
                          stroke-linecap="round"
                          stroke-linejoin="round"
                          d="M19 9l-7 7-7-7"
                        />
                      </svg>
                    </button>
                    <!-- Delete -->
                    <button
                      type="button"
                      class="rounded p-1 text-red-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                      :title="t('admin.settings.customMenu.remove')"
                      @click="removeMenuItem(index)"
                    >
                      <svg
                        class="h-4 w-4"
                        fill="none"
                        viewBox="0 0 24 24"
                        stroke="currentColor"
                        stroke-width="2"
                      >
                        <path
                          stroke-linecap="round"
                          stroke-linejoin="round"
                          d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                        />
                      </svg>
                    </button>
                  </div>
                </div>

                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <!-- Label -->
                  <div>
                    <LocalizedField
                      v-model="item.label"
                      :i18n="item.i18n ?? {}"
                      translate-context="menu_label"
                      :label="t('admin.settings.customMenu.name')"
                      label-class="block text-xs font-medium text-gray-600 dark:text-gray-400"
                      input-class="input text-sm"
                      :placeholder="t('admin.settings.customMenu.namePlaceholder')"
                      @update:i18n="item.i18n = $event"
                    />
                  </div>

                  <!-- Visibility -->
                  <div>
                    <label
                      class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                    >
                      {{ t("admin.settings.customMenu.visibility") }}
                    </label>
                    <Select
                      v-model="item.visibility"
                      :options="[
                        { value: 'user', label: t('admin.settings.customMenu.visibilityUser') },
                        { value: 'admin', label: t('admin.settings.customMenu.visibilityAdmin') },
                      ]"
                    />
                  </div>

                  <!-- URL (full width) -->
                  <div class="sm:col-span-2">
                    <label
                      class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                    >
                      {{ t("admin.settings.customMenu.url") }}
                    </label>
                    <input
                      v-model="item.url"
                      type="url"
                      class="input font-mono text-sm"
                      :placeholder="
                        t('admin.settings.customMenu.urlPlaceholder')
                      "
                    />
                  </div>

                  <label class="flex items-center gap-2 sm:col-span-2">
                    <input
                      v-model="item.hide_open_button"
                      type="checkbox"
                      data-testid="custom-menu-hide-open-button"
                    />
                    <span class="text-sm text-gray-700 dark:text-gray-300">
                      {{ t("admin.settings.customMenu.hideOpenButton") }}
                    </span>
                  </label>

                  <!-- SVG Icon (full width) -->
                  <div class="sm:col-span-2">
                    <label
                      class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                    >
                      {{ t("admin.settings.customMenu.iconSvg") }}
                    </label>
                    <ImageUpload
                      :model-value="item.icon_svg"
                      mode="svg"
                      size="sm"
                      :upload-label="t('admin.settings.customMenu.uploadSvg')"
                      :remove-label="t('admin.settings.customMenu.removeSvg')"
                      @update:model-value="(v: string) => (item.icon_svg = v)"
                    />
                  </div>
                </div>
              </div>

              <!-- Add button -->
              <button
                type="button"
                class="flex w-full items-center justify-center gap-2 rounded-lg border-2 border-dashed border-gray-300 py-3 text-sm text-gray-500 transition-colors hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:text-gray-400 dark:hover:border-primary-500 dark:hover:text-primary-400"
                @click="addMenuItem"
              >
                <svg
                  class="h-4 w-4"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                  stroke-width="2"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="M12 4v16m8-8H4"
                  />
                </svg>
                {{ t("admin.settings.customMenu.add") }}
              </button>
            </div>
          </div>

          <div class="card" data-testid="media-bar-settings">
            <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                {{ t("admin.settings.mediaBar.title") }}
              </h2>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.mediaBar.description") }}
              </p>
            </div>
            <div class="space-y-4 p-6">
              <div class="flex items-center justify-between gap-4">
                <div>
                  <p class="text-sm font-medium text-gray-900 dark:text-white">
                    {{ t("admin.settings.mediaBar.enabled") }}
                  </p>
                  <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.mediaBar.enabledHint") }}
                  </p>
                </div>
                <Toggle v-model="form.media_bar_enabled" data-testid="media-bar-toggle" :aria-label="t('admin.settings.mediaBar.enabled')" />
              </div>

              <div
                v-for="(item, index) in form.media_bar_items"
                :key="item.id || index"
                class="rounded-lg border border-gray-200 p-4 dark:border-dark-600"
              >
                <div class="mb-3 flex items-center justify-between">
                  <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
                    {{ t("admin.settings.mediaBar.itemLabel", { n: index + 1 }) }}
                  </span>
                  <div class="flex items-center gap-2">
                    <button
                      v-if="index > 0"
                      type="button"
                      class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700"
                      :title="t('admin.settings.mediaBar.moveUp')"
                      @click="moveMediaItem(index, -1)"
                    >
                      <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M5 15l7-7 7 7" />
                      </svg>
                    </button>
                    <button
                      v-if="index < form.media_bar_items.length - 1"
                      type="button"
                      class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700"
                      :title="t('admin.settings.mediaBar.moveDown')"
                      @click="moveMediaItem(index, 1)"
                    >
                      <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M19 9l-7 7-7-7" />
                      </svg>
                    </button>
                    <button
                      type="button"
                      class="rounded p-1 text-red-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                      :title="t('admin.settings.mediaBar.remove')"
                      @click="removeMediaItem(index)"
                    >
                      <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
                      </svg>
                    </button>
                  </div>
                </div>

                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div class="sm:col-span-2">
                    <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                      {{ t("admin.settings.mediaBar.icon") }}
                    </label>
                    <div class="flex flex-wrap gap-2">
                      <button
                        v-for="icon in MEDIA_BAR_ICONS"
                        :key="icon"
                        type="button"
                        class="flex h-9 w-9 items-center justify-center rounded-lg border text-gray-700 transition-colors dark:text-gray-200"
                        :class="item.icon === icon
                          ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-200'
                          : 'border-gray-200 hover:border-gray-300 dark:border-dark-600'"
                        :aria-pressed="item.icon === icon"
                        :title="t(`common.mediaBarIcons.${icon}`)"
                        @click="item.icon = icon"
                      >
                        <MediaIcon :name="icon" class="h-4 w-4" />
                      </button>
                    </div>
                  </div>
                  <div>
                    <LocalizedField
                      :id="`media-bar-label-${index}`"
                      v-model="item.label"
                      :i18n="item.i18n ?? {}"
                      translate-context="media_label"
                      :label="t('admin.settings.mediaBar.name')"
                      label-class="block text-xs font-medium text-gray-600 dark:text-gray-400"
                      input-class="input text-sm"
                      :placeholder="t('admin.settings.mediaBar.namePlaceholder')"
                      @update:i18n="item.i18n = $event"
                    />
                  </div>
                  <div>
                    <label :for="`media-bar-url-${index}`" class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                      {{ t("admin.settings.mediaBar.url") }}
                    </label>
                    <input
                      :id="`media-bar-url-${index}`"
                      v-model="item.url"
                      type="url"
                      class="input font-mono text-sm"
                      maxlength="2048"
                      :placeholder="t('admin.settings.mediaBar.urlPlaceholder')"
                    />
                  </div>
                </div>
              </div>

              <button
                v-if="form.media_bar_items.length < 12"
                type="button"
                class="flex w-full items-center justify-center gap-2 rounded-lg border-2 border-dashed border-gray-300 py-3 text-sm text-gray-500 transition-colors hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:text-gray-400 dark:hover:border-primary-500 dark:hover:text-primary-400"
                data-testid="media-bar-add"
                @click="addMediaItem"
              >
                <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v16m8-8H4" />
                </svg>
                {{ t("admin.settings.mediaBar.add") }}
              </button>
            </div>
          </div>

          <!-- 站内内容 AI 翻译助手配置 -->
          <div class="card">
            <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                    {{ t("admin.settings.aiTranslate.title") }}
                  </h2>
                  <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                    {{ t("admin.settings.aiTranslate.description") }}
                  </p>
                </div>
                <Toggle v-model="aiTranslateForm.enabled" data-testid="ai-translate-enabled-toggle" />
              </div>
              <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.aiTranslate.enabledHint") }}
              </p>
            </div>

            <div class="space-y-4 p-6">
              <div>
                <label for="ai-translate-base-url" class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                  {{ t("admin.settings.aiTranslate.baseUrl") }}
                </label>
                <input
                  id="ai-translate-base-url"
                  v-model="aiTranslateForm.base_url"
                  type="url"
                  class="input font-mono text-sm"
                  :disabled="aiTranslateLoading"
                  :placeholder="t('admin.settings.aiTranslate.baseUrlPlaceholder')"
                />
                <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.aiTranslate.baseUrlHint") }}
                </p>
              </div>

              <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <div>
                  <div class="mb-1.5 flex items-center justify-between gap-2">
                    <label for="ai-translate-api-key" class="block text-sm font-medium text-gray-700 dark:text-gray-300">
                      {{ t("admin.settings.aiTranslate.apiKey") }}
                    </label>
                    <div class="flex items-center gap-2">
                      <span
                        v-if="aiTranslateForm.api_key_configured && !aiTranslateForm.clear_api_key"
                        class="inline-flex items-center rounded-md bg-emerald-50 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                      >
                        {{ t("admin.settings.aiTranslate.apiKeyConfiguredBadge") }}
                      </span>
                      <button
                        v-if="aiTranslateForm.api_key_configured && !aiTranslateForm.clear_api_key"
                        type="button"
                        class="text-xs text-red-500 hover:underline dark:text-red-400"
                        @click="clearAITranslateApiKey"
                      >
                        {{ t("admin.settings.aiTranslate.clearApiKey") }}
                      </button>
                    </div>
                  </div>
                  <input
                    id="ai-translate-api-key"
                    v-model="aiTranslateForm.api_key"
                    type="password"
                    autocomplete="new-password"
                    class="input font-mono text-sm"
                    :disabled="aiTranslateLoading"
                    :placeholder="
                      aiTranslateForm.api_key_configured && !aiTranslateForm.clear_api_key
                        ? t('admin.settings.aiTranslate.apiKeyKeepPlaceholder')
                        : t('admin.settings.aiTranslate.apiKeyPlaceholder')
                    "
                    @input="aiTranslateForm.clear_api_key = false"
                  />
                  <p v-if="aiTranslateForm.clear_api_key" class="mt-1 text-xs text-amber-600 dark:text-amber-400">
                    {{ t("admin.settings.aiTranslate.apiKeyClearedHint") }}
                  </p>
                </div>

                <div>
                  <div class="mb-1.5 flex items-center justify-between gap-2">
                    <label for="ai-translate-model" class="block text-sm font-medium text-gray-700 dark:text-gray-300">
                      {{ t("admin.settings.aiTranslate.model") }}
                    </label>
                    <button
                      type="button"
                      class="text-xs font-medium text-primary-600 hover:underline disabled:cursor-not-allowed disabled:opacity-50 dark:text-primary-400"
                      :disabled="aiTranslateLoading || aiTranslateModelsLoading"
                      data-testid="ai-translate-fetch-models-btn"
                      @click="fetchAITranslateModels"
                    >
                      {{ aiTranslateModelsLoading ? t("admin.settings.aiTranslate.fetchingModels") : t("admin.settings.aiTranslate.fetchModels") }}
                    </button>
                  </div>
                  <Select
                    id="ai-translate-model"
                    :model-value="aiTranslateForm.model"
                    :options="aiTranslateModelOptions"
                    searchable
                    creatable
                    clearable
                    :loading="aiTranslateModelsLoading"
                    :disabled="aiTranslateLoading"
                    :placeholder="t('admin.settings.aiTranslate.modelPlaceholder')"
                    :search-placeholder="t('admin.settings.aiTranslate.modelSearchPlaceholder')"
                    :empty-text="t('admin.settings.aiTranslate.modelEmptyText')"
                    @update:model-value="aiTranslateForm.model = typeof $event === 'string' ? $event : ''"
                  />
                </div>
              </div>

              <div class="flex flex-wrap items-center justify-end gap-2.5 pt-1">
                <button
                  type="button"
                  class="btn btn-secondary"
                  :disabled="!aiTranslateForm.enabled || aiTranslateSaving || aiTranslateTesting"
                  data-testid="ai-translate-test-btn"
                  @click="testAITranslateConfig"
                >
                  {{ aiTranslateTesting ? t("common.loading") : t("admin.settings.aiTranslate.test") }}
                </button>
                <button
                  type="button"
                  class="btn btn-primary"
                  :disabled="aiTranslateLoading || aiTranslateSaving || aiTranslateTesting"
                  data-testid="ai-translate-save-btn"
                  @click="saveAITranslateConfig()"
                >
                  {{ aiTranslateSaving ? t("common.saving") : t("admin.settings.aiTranslate.save") }}
                </button>
              </div>

              <p
                v-if="aiTranslateTestResult"
                class="rounded-lg border px-3 py-2 text-xs"
                :class="
                  aiTranslateTestResult.ok
                    ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800/50 dark:bg-emerald-900/20 dark:text-emerald-300'
                    : 'border-red-200 bg-red-50 text-red-700 dark:border-red-800/50 dark:bg-red-900/20 dark:text-red-300'
                "
              >
                {{ aiTranslateTestResult.message }}
              </p>
            </div>
          </div>
  </div>
</template>

<script setup lang="ts">
import Toggle from "@/components/common/Toggle.vue";
import Select from "@/components/common/Select.vue";
import LocalizedField from "@/components/common/LocalizedField.vue";
import MediaIcon from "@/components/layout/MediaIcon.vue";
import { MEDIA_BAR_ICONS } from "@/utils/mediaBar";
import ImageUpload from "@/components/common/ImageUpload.vue";
import { parseRechargeTarget } from "@/utils/rechargeTarget";
import { useSettingsContext } from "../settingsContext";

const {
  addEndpoint,
  addMediaItem,
  addMenuItem,
  aiTranslateForm,
  aiTranslateLoading,
  aiTranslateModelOptions,
  aiTranslateModelsLoading,
  aiTranslateSaving,
  aiTranslateTestResult,
  aiTranslateTesting,
  clearAITranslateApiKey,
  fetchAITranslateModels,
  form,
  moveMediaItem,
  moveMenuItem,
  removeEndpoint,
  removeMediaItem,
  removeMenuItem,
  saveAITranslateConfig,
  t,
  tablePageSizeOptionsInput,
  testAITranslateConfig,
} = useSettingsContext();
</script>
