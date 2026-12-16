<template>
  <!-- Rate Limit Cooldown (429) Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.rateLimit429Cooldown.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.rateLimit429Cooldown.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6" :inert="saving">
      <div
        v-if="loading"
        class="flex items-center gap-2 text-gray-500"
      >
        <div
          class="h-4 w-4 animate-spin rounded-full border-b-2 border-primary-600"
        ></div>
        {{ t("common.loading") }}
      </div>

      <SettingsLoadError v-else-if="!form" @retry="load" />
      <template v-else>
        <div class="flex items-center justify-between">
          <div>
            <label class="font-medium text-gray-900 dark:text-white">{{
              t("admin.settings.rateLimit429Cooldown.enabled")
            }}</label>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.rateLimit429Cooldown.enabledHint") }}
            </p>
          </div>
          <Toggle v-model="form.enabled" />
        </div>

        <div
          v-if="form.enabled"
          class="space-y-4 border-t border-gray-100 pt-4 dark:border-dark-700"
        >
          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{
                t(
                  "admin.settings.rateLimit429Cooldown.cooldownSeconds",
                )
              }}
            </label>
            <input
              v-model.number="form.cooldown_seconds"
              type="number"
              min="1"
              max="7200"
              class="input w-32"
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{
                t(
                  "admin.settings.rateLimit429Cooldown.cooldownSecondsHint",
                )
              }}
            </p>
          </div>
        </div>

        <div
          class="flex justify-end border-t border-gray-100 pt-4 dark:border-dark-700"
        >
          <button
            type="button"
            @click="save"
            :disabled="saving"
            class="btn btn-primary btn-sm"
          >
            <svg
              v-if="saving"
              class="mr-1 h-4 w-4 animate-spin"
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
            {{
              saving
                ? t("common.saving")
                : t("common.save")
            }}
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
  key: "rateLimit429Cooldown",
  read: () => adminAPI.settings.getRateLimit429CooldownSettings(),
  write: (data) => adminAPI.settings.updateRateLimit429CooldownSettings({
    enabled: data.enabled,
    cooldown_seconds: data.cooldown_seconds,
  }),
});
</script>
