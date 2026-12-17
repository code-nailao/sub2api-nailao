<template>
  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.channelMonitor.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.channelMonitor.description') }}
      </p>
      <p class="mt-1.5 text-xs">
        <router-link
          to="/admin/channels/monitor"
          class="inline-flex items-center gap-1 text-primary-600 hover:underline dark:text-primary-400"
        >
          {{ t('admin.settings.features.channelMonitor.configureLink') }}
          <span aria-hidden="true">→</span>
        </router-link>
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.channelMonitor.enabled') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.channelMonitor.enabledHint') }}
          </p>
        </div>
        <Toggle v-model="form.channel_monitor_enabled" />
      </div>

      <div v-if="form.channel_monitor_enabled" class="space-y-5">
        <div>
          <label class="input-label">
            {{ t('admin.settings.features.channelMonitor.mode') }}
          </label>
          <div class="mt-1.5 inline-flex w-full max-w-md rounded-lg border border-gray-200 bg-gray-50 p-1 dark:border-dark-600 dark:bg-dark-900/40">
            <button
              type="button"
              class="inline-flex flex-1 items-center justify-center gap-2 rounded-md px-3 py-2 text-sm font-medium transition"
              :class="
                form.channel_monitor_mode === 'v2'
                  ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-800 dark:text-primary-300'
                  : 'text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'
              "
              @click="form.channel_monitor_mode = 'v2'"
            >
              {{ t('admin.settings.features.channelMonitor.modeV2') }}
            </button>
            <button
              type="button"
              class="inline-flex flex-1 items-center justify-center gap-2 rounded-md px-3 py-2 text-sm font-medium transition"
              :class="
                form.channel_monitor_mode === 'v1'
                  ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-800 dark:text-primary-300'
                  : 'text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'
              "
              @click="form.channel_monitor_mode = 'v1'"
            >
              {{ t('admin.settings.features.channelMonitor.modeV1') }}
            </button>
          </div>
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              form.channel_monitor_mode === 'v1'
                ? t('admin.settings.features.channelMonitor.modeV1Hint')
                : t('admin.settings.features.channelMonitor.modeV2Hint')
            }}
          </p>
          <p class="mt-1 text-xs text-gray-400 dark:text-gray-500">
            {{ t('admin.settings.features.channelMonitor.modeHint') }}
          </p>
        </div>

        <div v-if="form.channel_monitor_mode === 'v1'">
          <label class="input-label">
            {{ t('admin.settings.features.channelMonitor.defaultInterval') }}
            <span class="text-red-500">*</span>
          </label>
          <input
            v-model.number="form.channel_monitor_default_interval_seconds"
            type="number"
            min="15"
            max="3600"
            class="input"
          />
          <p class="mt-1 text-xs text-gray-400">
            {{ t('admin.settings.features.channelMonitor.defaultIntervalHint') }}
          </p>
        </div>

        <div v-if="form.channel_monitor_mode === 'v1'" class="space-y-3">
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label for="channel-monitor-degraded-seconds" class="input-label">
                {{ t('admin.settings.features.channelMonitor.degradedThreshold') }}
              </label>
              <input
                id="channel-monitor-degraded-seconds"
                v-model.number="form.channel_monitor_degraded_threshold_seconds"
                type="number" min="1" max="299" step="1" class="input"
              />
            </div>
            <div>
              <label for="channel-monitor-timeout-seconds" class="input-label">
                {{ t('admin.settings.features.channelMonitor.requestTimeout') }}
              </label>
              <input
                id="channel-monitor-timeout-seconds"
                v-model.number="form.channel_monitor_request_timeout_seconds"
                type="number" min="2" max="300" step="1" class="input"
              />
            </div>
          </div>
          <p class="text-xs text-gray-400 dark:text-gray-500">
            {{ t('admin.settings.features.channelMonitor.timingHint') }}
          </p>
        </div>

        <div v-if="form.channel_monitor_mode === 'v2'" class="space-y-4">
          <div class="flex items-start justify-between gap-4">
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.settings.features.channelMonitor.hideThroughput') }}
              </p>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.settings.features.channelMonitor.hideThroughputHint') }}
              </p>
            </div>
            <Toggle v-model="form.channel_monitor_hide_throughput" />
          </div>
          <div class="flex items-start justify-between gap-4">
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.settings.features.channelMonitor.hideUserRanking') }}
              </p>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.settings.features.channelMonitor.hideUserRankingHint') }}
              </p>
            </div>
            <Toggle v-model="form.channel_monitor_hide_user_ranking" />
          </div>
        </div>

        <div v-if="form.channel_monitor_mode === 'v1'" class="flex items-start justify-between gap-4">
          <div class="min-w-0">
            <p class="text-sm font-medium text-gray-900 dark:text-white">
              {{ t('admin.settings.features.channelMonitor.showQuota') }}
            </p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.settings.features.channelMonitor.showQuotaHint') }}
            </p>
          </div>
          <Toggle v-model="form.channel_monitor_show_quota" />
        </div>
      </div>
    </div>
  </div>

  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.availableChannels.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.availableChannels.description') }}
      </p>
      <p class="mt-1.5 text-xs">
        <router-link
          to="/admin/channels/pricing"
          class="inline-flex items-center gap-1 text-primary-600 hover:underline dark:text-primary-400"
        >
          {{ t('admin.settings.features.availableChannels.configureLink') }}
          <span aria-hidden="true">→</span>
        </router-link>
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.availableChannels.enabled') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.availableChannels.enabledHint') }}
          </p>
        </div>
        <Toggle v-model="form.available_channels_enabled" />
      </div>
    </div>
  </div>

  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.modelPlaza.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.modelPlaza.description') }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.modelPlaza.enabled') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.modelPlaza.enabledHint') }}
          </p>
        </div>
        <Toggle v-model="form.model_plaza_enabled" />
      </div>

      <div v-if="form.model_plaza_enabled" class="flex items-center justify-between">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.modelPlaza.requireAuth') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.modelPlaza.requireAuthHint') }}
          </p>
        </div>
        <Toggle v-model="form.model_plaza_require_auth" />
      </div>

      <PlazaReferencePricesEditor v-if="form.model_plaza_enabled" />

      <div v-if="form.model_plaza_enabled">
        <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.features.modelPlaza.priceDescription') }}
        </label>
        <p class="mb-2 mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.features.modelPlaza.priceDescriptionHint') }}
        </p>
        <textarea
          v-model="form.model_plaza_description"
          rows="6"
          class="input font-mono text-sm"
        ></textarea>
      </div>

      <div v-if="form.model_plaza_enabled">
        <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.features.modelPlaza.cnNote') }}
        </label>
        <p class="mb-2 mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.features.modelPlaza.cnNoteHint') }}
        </p>
        <input
          v-model="form.model_plaza_cn_note"
          type="text"
          class="input text-sm"
          :placeholder="t('admin.settings.features.modelPlaza.cnNotePlaceholder')"
        />
      </div>

      <div v-if="form.model_plaza_enabled">
        <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.features.modelPlaza.cnPrefixes') }}
        </label>
        <p class="mb-2 mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.features.modelPlaza.cnPrefixesHint') }}
        </p>
        <input
          v-model="form.model_plaza_cn_prefixes"
          type="text"
          class="input font-mono text-sm"
          :placeholder="domesticPrefixPlaceholder"
        />
      </div>
    </div>
  </div>

  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.keyRecommendedGroups.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.keyRecommendedGroups.description') }}
      </p>
    </div>
    <div class="space-y-5 p-6" data-test="key-recommended-settings">
      <div class="flex items-center justify-between gap-4">
        <div>
          <label for="key-recommended-enabled" class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.keyRecommendedGroups.enabled') }}
          </label>
          <p id="key-recommended-enabled-hint" class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.keyRecommendedGroups.enabledHint') }}
          </p>
        </div>
        <Toggle
          id="key-recommended-enabled"
          v-model="form.key_recommended_enabled"
          aria-describedby="key-recommended-enabled-hint"
        />
      </div>
      <div v-if="form.key_recommended_enabled">
        <SettingsLoadError v-if="groupsFailed" @retry="loadGroups" />
        <span v-else-if="groupsLoading" role="status">{{ t("common.loading") }}</span>
        <RecommendedGroupPicker v-else v-model="form.key_recommended_group_ids" :groups="recommendedPickerGroups" />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.features.keyRecommendedGroups.groupsHint') }}
        </p>
      </div>
      <div v-if="form.key_recommended_enabled">
        <label for="key-recommended-label" class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.features.keyRecommendedGroups.label') }}
        </label>
        <p id="key-recommended-label-hint" class="mb-2 mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.features.keyRecommendedGroups.labelHint') }}
        </p>
        <input
          id="key-recommended-label"
          v-model="form.key_recommended_label"
          aria-describedby="key-recommended-label-hint"
          type="text"
          maxlength="20"
          class="input"
          :placeholder="t('admin.settings.features.keyRecommendedGroups.labelPlaceholder')"
        />
      </div>
    </div>
  </div>

  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.siteBillingMode.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.siteBillingMode.description') }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div class="min-w-0">
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.siteBillingMode.label') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ siteBillingModeHint }}
          </p>
        </div>
        <div class="w-full shrink-0 sm:w-56">
          <Select
            :modelValue="siteBillingMode"
            :options="siteBillingModeOptions"
            @update:modelValue="siteBillingMode = $event as SiteBillingMode"
          />
        </div>
      </div>
    </div>
  </div>

  <div
    v-for="{ field, id, label, hint } in supportModeRows"
    :key="field"
    class="card flex flex-col gap-3 px-6 py-5 sm:flex-row sm:items-center sm:justify-between"
  >
    <div>
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        <label :for="id">{{ label }}</label>
      </h2>
      <p :id="`${id}-hint`" class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ hint }}
      </p>
    </div>
    <Select
      :id="id"
      :model-value="form[field]"
      :options="supportModeOptions"
      :aria-label="`${label} ${supportModeLabels[form[field]]}`"
      :aria-describedby="`${id}-hint`"
      class="w-full shrink-0 sm:w-48"
      @update:model-value="form[field] = $event as SupportMode"
    />
  </div>

  <div class="card flex flex-col gap-3 px-6 py-5 sm:flex-row sm:items-center sm:justify-between">
    <div>
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        <label for="ticket-daily-limit">{{ t('admin.settings.features.ticketDailyLimit.label') }}</label>
      </h2>
      <p id="ticket-daily-limit-hint" class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.ticketDailyLimit.hint') }}
      </p>
    </div>
    <UInput
      id="ticket-daily-limit"
      v-model.number="form.ticket_daily_limit"
      type="number"
      inputmode="numeric"
      min="0"
      max="100"
      step="1"
      required
      aria-describedby="ticket-daily-limit-hint"
      :aria-invalid="!ticketDailyLimitValid"
      class="w-full shrink-0 sm:w-28"
      :ui="{ base: 'tabular-nums' }"
    />
  </div>

  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.pluginManagement.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.pluginManagement.description') }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between gap-4">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.pluginManagement.enabled') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.pluginManagement.enabledHint') }}
          </p>
        </div>
        <Toggle v-model="form.plugin_management_enabled" />
      </div>
    </div>
  </div>

  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.features.riskControl.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.features.riskControl.description') }}
      </p>
      <p class="mt-1.5 text-xs">
        <router-link
          to="/admin/risk-control"
          class="inline-flex items-center gap-1 text-primary-600 hover:underline dark:text-primary-400"
        >
          {{ t('admin.settings.features.riskControl.configureLink') }}
          <span aria-hidden="true">→</span>
        </router-link>
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.riskControl.enabled') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.riskControl.enabledHint') }}
          </p>
        </div>
        <Toggle v-model="form.risk_control_enabled" />
      </div>

      <div>
        <label class="input-label">
          {{ t('admin.settings.features.riskControl.riskControlUserAllowlist') }}
        </label>
        <OpenAIFastPolicyUserSelector
          v-model="riskControlAllowlistedUserIds"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.features.riskControl.riskControlUserAllowlistHint') }}
        </p>
      </div>

      <div class="flex items-center justify-between">
        <div>
          <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.features.riskControl.cyberSessionBlock') }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.features.riskControl.cyberSessionBlockHint') }}
          </p>
        </div>
        <Toggle v-model="form.cyber_session_block_enabled" />
      </div>

      <div v-if="form.cyber_session_block_enabled">
        <label class="input-label">
          {{ t('admin.settings.features.riskControl.cyberSessionBlockTTL') }}
          <span class="text-red-500">*</span>
        </label>
        <input
          v-model.number="form.cyber_session_block_ttl_seconds"
          type="number"
          min="1"
          class="input"
        />
      </div>
    </div>
  </div>

  <AffiliateSettings />
</template>

<script setup lang="ts">
import { computed, reactive, watch } from "vue";
import UInput from "@nuxt/ui/components/Input.vue";
import type { SupportMode } from "@/api/admin/settings";
import { useSettingsPage, useSettingsText } from "./useSettingsPage";
import { useSettingsTab } from "./useSettingsTab";
import { DEFAULT_DOMESTIC_PREFIXES } from "@/features/sources/model-plaza/plazaDisplay";
import {
  SITE_BILLING_MODES,
  SITE_BILLING_MODE_I18N_KEYS,
  billingModeToSettings,
  resolveSiteBillingMode,
  type SiteBillingMode,
} from "@/utils/siteBillingMode";
import SettingsLoadError from "./SettingsLoadError.vue";
import Select, { type SelectOption } from "@/components/common/Select.vue";
import RecommendedGroupPicker from "@/components/common/RecommendedGroupPicker.vue";
import Toggle from "@/components/common/Toggle.vue";
import OpenAIFastPolicyUserSelector from "@/views/admin/settings/OpenAIFastPolicyUserSelector.vue";
import PlazaReferencePricesEditor from "@/features/sources/model-plaza/PlazaReferencePricesEditor.vue";
import AffiliateSettings from "./AffiliateSettings.vue";
import { useAppStore } from "@/stores";

const { t } = useSettingsText();
const appStore = useAppStore();

const { groups: recommendedPickerGroups, groupsFailed, groupsLoading, loadGroups } = useSettingsPage();

const domesticPrefixPlaceholder = DEFAULT_DOMESTIC_PREFIXES.join(", ");

const form = reactive({
  risk_control_enabled: false,
  cyber_policy_user_allowlist: "",
  cyber_session_block_enabled: false,
  cyber_session_block_ttl_seconds: 3600,
  payment_balance_disabled: false,
  // Channel Monitor feature switch
  channel_monitor_enabled: true,
  channel_monitor_mode: 'v1' as 'v1' | 'v2',
  channel_monitor_default_interval_seconds: 60,
  channel_monitor_degraded_threshold_seconds: 20,
  channel_monitor_request_timeout_seconds: 60,
  channel_monitor_hide_throughput: false,
  channel_monitor_show_quota: false,
  channel_monitor_hide_user_ranking: false,
  // Available Channels feature switch
  available_channels_enabled: false,
  // Subscription feature switch (user sidebar "My Subscriptions" entry)
  subscription_enabled: true,
  // Model Plaza feature switches + description
  model_plaza_enabled: false,
  model_plaza_require_auth: false,
  model_plaza_description: '',
  model_plaza_cn_note: '',
  model_plaza_cn_prefixes: '',
  invoice_mode: 'enabled' as SupportMode,
  ticket_mode: 'enabled' as SupportMode,
  ticket_daily_limit: 1,
  // Group recommendations
  key_recommended_enabled: true,
  key_recommended_group_ids: [] as number[],
  key_recommended_label: '',
  // Plugin management menu visibility; plugin runtime is unaffected.
  plugin_management_enabled: false,
});

const supportModeLabels = computed<Record<SupportMode, string>>(() => ({
  enabled: t("admin.settings.features.supportMode.options.enabled"),
  paused: t("admin.settings.features.supportMode.options.paused"),
  disabled: t("admin.settings.features.supportMode.options.disabled"),
}));
const supportModeOptions = computed(() =>
  Object.entries(supportModeLabels.value).map(([value, label]) => ({ value, label })),
);
const supportModeRows = computed(() => [
  {
    field: "invoice_mode",
    id: "invoice-mode",
    label: t("admin.settings.features.supportMode.invoice.label"),
    hint: t(`admin.settings.features.supportMode.invoice.${form.invoice_mode}`),
  },
  {
    field: "ticket_mode",
    id: "ticket-mode",
    label: t("admin.settings.features.supportMode.ticket.label"),
    hint: t(`admin.settings.features.supportMode.ticket.${form.ticket_mode}`),
  },
] as const);

const ticketDailyLimitValid = computed(() =>
  Number.isInteger(form.ticket_daily_limit) && form.ticket_daily_limit >= 0 && form.ticket_daily_limit <= 100,
);

// Keep the settings API representation as user IDs; the selector displays emails.
const riskControlAllowlistedUserIds = computed<number[]>({
  get: () => Array.from(new Set(
    form.cyber_policy_user_allowlist
      .split(/[,\s]+/)
      .map(Number)
      .filter((id) => Number.isSafeInteger(id) && id > 0),
  )),
  set: (ids) => {
    form.cyber_policy_user_allowlist = ids.join(",");
  },
});

// 站点类型：由 subscription_enabled 与 payment_balance_disabled 两个开关派生的单选，
// 保存时同时写回两者，避免出现「既无充值也无订阅」的组合。
const siteBillingModeOptions = computed<SelectOption[]>(() =>
  SITE_BILLING_MODES.map((mode) => ({
    value: mode,
    label: t(`admin.settings.features.siteBillingMode.options.${SITE_BILLING_MODE_I18N_KEYS[mode]}`),
  })),
);
const siteBillingMode = computed<SiteBillingMode>({
  get: () => resolveSiteBillingMode(form),
  set: (mode) => {
    Object.assign(form, billingModeToSettings(mode));
  },
});
const siteBillingModeHint = computed(() =>
  t(`admin.settings.features.siteBillingMode.hints.${SITE_BILLING_MODE_I18N_KEYS[siteBillingMode.value]}`),
);

const tab = useSettingsTab({
  form,
  include: (key, changed) =>
    (key === "payment_balance_disabled" || key === "subscription_enabled")
      && (changed.has("payment_balance_disabled") || changed.has("subscription_enabled")),
  load(settings, accept) {
    if (accept("channel_monitor_mode")) {
      form.channel_monitor_mode = settings.channel_monitor_mode === "v2" ? "v2" : "v1";
    }
  },
  validate(edited) {
    if (edited.has("ticket_daily_limit") && !ticketDailyLimitValid.value) {
      appStore.showError(t("admin.settings.features.ticketDailyLimit.rangeError"));
      return false;
    }
    const monitorDegradedSeconds = Number(form.channel_monitor_degraded_threshold_seconds);
    const monitorTimeoutSeconds = Number(form.channel_monitor_request_timeout_seconds);
    if (!Number.isInteger(monitorDegradedSeconds) || !Number.isInteger(monitorTimeoutSeconds) ||
        monitorDegradedSeconds < 1 || monitorTimeoutSeconds < 2 || monitorTimeoutSeconds > 300 ||
        monitorDegradedSeconds >= monitorTimeoutSeconds) {
      appStore.showError(t("admin.settings.features.channelMonitor.timingRangeError"));
      return false;
    }
    return true;
  },
  payload: () => ({
    risk_control_enabled: form.risk_control_enabled,
    cyber_policy_user_allowlist: form.cyber_policy_user_allowlist,
    cyber_session_block_enabled: form.cyber_session_block_enabled,
    cyber_session_block_ttl_seconds:
      Number(form.cyber_session_block_ttl_seconds) || 3600,
    payment_balance_disabled: form.payment_balance_disabled,
    subscription_enabled: form.subscription_enabled,
    // Channel Monitor feature switch
    channel_monitor_enabled: form.channel_monitor_enabled,
    channel_monitor_mode: form.channel_monitor_mode === 'v1' ? 'v1' : 'v2',
    channel_monitor_default_interval_seconds:
      Number(form.channel_monitor_default_interval_seconds) || 60,
    channel_monitor_degraded_threshold_seconds: Number(form.channel_monitor_degraded_threshold_seconds),
    channel_monitor_request_timeout_seconds: Number(form.channel_monitor_request_timeout_seconds),
    channel_monitor_hide_throughput: Boolean(form.channel_monitor_hide_throughput),
    channel_monitor_show_quota: Boolean(form.channel_monitor_show_quota),
    channel_monitor_hide_user_ranking: Boolean(form.channel_monitor_hide_user_ranking),
    // Available Channels feature switch
    available_channels_enabled: form.available_channels_enabled,
    // Model Plaza feature switches + description
    model_plaza_enabled: form.model_plaza_enabled,
    model_plaza_require_auth: form.model_plaza_require_auth,
    model_plaza_description: form.model_plaza_description,
    model_plaza_cn_note: form.model_plaza_cn_note,
    model_plaza_cn_prefixes: form.model_plaza_cn_prefixes,
    invoice_mode: form.invoice_mode,
    ticket_mode: form.ticket_mode,
    ticket_daily_limit: form.ticket_daily_limit,
    key_recommended_enabled: form.key_recommended_enabled,
    key_recommended_group_ids: form.key_recommended_group_ids,
    key_recommended_label: form.key_recommended_label,
    plugin_management_enabled: form.plugin_management_enabled,
  }),
});

watch(() => form.key_recommended_enabled, (enabled) => {
  if (enabled) void loadGroups();
}, { immediate: true });

defineExpose(tab);
</script>
