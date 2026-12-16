<template>
  <!-- OpenCode Go Usage Settings -->
  <div class="card" data-testid="opencode-go-usage-global-settings">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.opencodeGoUsage.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.opencodeGoUsage.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6" :inert="saving">
      <div v-if="loading" class="flex items-center gap-2 text-gray-500">
        <div class="h-4 w-4 animate-spin rounded-full border-b-2 border-primary-600"></div>
        {{ t("common.loading") }}
      </div>
      <SettingsLoadError v-else-if="!form" @retry="load" />
      <template v-else>
        <div class="flex items-center justify-between gap-4">
          <div>
            <label class="font-medium text-gray-900 dark:text-white">
              {{ t("admin.settings.opencodeGoUsage.enabled") }}
            </label>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.opencodeGoUsage.enabledHint") }}
            </p>
          </div>
          <Toggle
            v-model="form.enabled"
            :aria-label="t('admin.settings.opencodeGoUsage.enabled')"
            data-testid="opencode-go-usage-global-enabled"
          />
        </div>
        <div v-if="form.enabled" class="space-y-4 border-t border-gray-100 pt-4 dark:border-dark-700">
          <div>
            <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300" for="opencode-go-usage-debounce">
              {{ t("admin.settings.opencodeGoUsage.debounceMinutes") }}
            </label>
            <input
              id="opencode-go-usage-debounce"
              v-model.number="form.debounce_minutes"
              type="number"
              min="1"
              max="60"
              class="input w-32"
              data-testid="opencode-go-usage-global-debounce"
              @keydown.enter.prevent="save"
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.opencodeGoUsage.debounceHint") }}
            </p>
          </div>
          <div>
            <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300" for="opencode-go-usage-interval">
              {{ t("admin.settings.opencodeGoUsage.intervalMinutes") }}
            </label>
            <input
              id="opencode-go-usage-interval"
              v-model.number="form.interval_minutes"
              type="number"
              min="5"
              max="1440"
              class="input w-32"
              data-testid="opencode-go-usage-global-interval"
              @keydown.enter.prevent="save"
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.opencodeGoUsage.intervalHint") }}
            </p>
          </div>
        </div>
        <div class="flex justify-end border-t border-gray-100 pt-4 dark:border-dark-700">
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="saving"
            data-testid="opencode-go-usage-global-save"
            @click="save"
          >
            {{ saving ? t("common.saving") : t("common.save") }}
          </button>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useIndependentSettings } from "../useIndependentSettings";
import { adminAPI } from "@/api";
import SettingsLoadError from "../SettingsLoadError.vue";
import Toggle from "@/components/common/Toggle.vue";
import { useSettingsText } from "../useSettingsPage";

const { t } = useSettingsText();

const { form, loading, saving, load, save } = useIndependentSettings({
  key: "opencodeGoUsage",
  read: () => adminAPI.accounts.getOpenCodeGoUsageSettings(),
  write: (data) => adminAPI.accounts.updateOpenCodeGoUsageSettings(data),
});
</script>
