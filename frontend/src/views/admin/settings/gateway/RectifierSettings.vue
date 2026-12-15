<template>
  <!-- Request Rectifier Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.rectifier.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.rectifier.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6" :inert="saving">
      <!-- Loading State -->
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
        <!-- Master Toggle -->
        <div class="flex items-center justify-between">
          <div>
            <label class="font-medium text-gray-900 dark:text-white">{{
              t("admin.settings.rectifier.enabled")
            }}</label>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.rectifier.enabledHint") }}
            </p>
          </div>
          <Toggle v-model="form.enabled" />
        </div>

        <!-- Sub-toggles (only show when master is enabled) -->
        <div
          v-if="form.enabled"
          class="space-y-4 border-t border-gray-100 pt-4 dark:border-dark-700"
        >
          <!-- Thinking Signature Rectifier -->
          <div class="flex items-center justify-between">
            <div>
              <label
                class="text-sm font-medium text-gray-700 dark:text-gray-300"
                >{{
                  t("admin.settings.rectifier.thinkingSignature")
                }}</label
              >
              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{
                  t("admin.settings.rectifier.thinkingSignatureHint")
                }}
              </p>
            </div>
            <Toggle
              v-model="form.thinking_signature_enabled"
            />
          </div>

          <!-- Thinking Budget Rectifier -->
          <div class="flex items-center justify-between">
            <div>
              <label
                class="text-sm font-medium text-gray-700 dark:text-gray-300"
                >{{
                  t("admin.settings.rectifier.thinkingBudget")
                }}</label
              >
              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.rectifier.thinkingBudgetHint") }}
              </p>
            </div>
            <Toggle v-model="form.thinking_budget_enabled" />
          </div>

          <!-- API Key Signature Rectifier -->
          <div class="flex items-center justify-between">
            <div>
              <label
                class="text-sm font-medium text-gray-700 dark:text-gray-300"
                >{{
                  t("admin.settings.rectifier.apikeySignature")
                }}</label
              >
              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.rectifier.apikeySignatureHint") }}
              </p>
            </div>
            <Toggle v-model="form.apikey_signature_enabled" />
          </div>

          <!-- Custom Patterns (only when apikey_signature_enabled) -->
          <div
            v-if="form.apikey_signature_enabled"
            class="ml-4 space-y-3 border-l-2 border-gray-200 pl-4 dark:border-dark-600"
          >
            <div>
              <label
                class="text-sm font-medium text-gray-700 dark:text-gray-300"
                >{{
                  t("admin.settings.rectifier.apikeyPatterns")
                }}</label
              >
              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.rectifier.apikeyPatternsHint") }}
              </p>
            </div>
            <div
              v-for="(
                _, index
              ) in form.apikey_signature_patterns"
              :key="index"
              class="flex items-center gap-2"
            >
              <input
                v-model="form.apikey_signature_patterns[index]"
                type="text"
                class="input input-sm flex-1"
                :placeholder="
                  t('admin.settings.rectifier.apikeyPatternPlaceholder')
                "
              />
              <button
                type="button"
                @click="
                  form.apikey_signature_patterns.splice(
                    index,
                    1,
                  )
                "
                class="btn btn-ghost btn-xs text-red-500 hover:text-red-700"
              >
                <svg
                  class="h-4 w-4"
                  fill="none"
                  stroke="currentColor"
                  viewBox="0 0 24 24"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M6 18L18 6M6 6l12 12"
                  />
                </svg>
              </button>
            </div>
            <button
              type="button"
              @click="form.apikey_signature_patterns.push('')"
              class="btn btn-ghost btn-xs text-primary-600 dark:text-primary-400"
            >
              + {{ t("admin.settings.rectifier.addPattern") }}
            </button>
          </div>
        </div>

        <!-- Save Button -->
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
              saving ? t("common.saving") : t("common.save")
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
  key: "rectifier",
  read: () => adminAPI.settings.getRectifierSettings(),
  normalize: (data) => ({
    ...data,
    apikey_signature_patterns: Array.isArray(data.apikey_signature_patterns) ? data.apikey_signature_patterns : [],
  }),
  write: (data) => adminAPI.settings.updateRectifierSettings({
    enabled: data.enabled,
    thinking_signature_enabled: data.thinking_signature_enabled,
    thinking_budget_enabled: data.thinking_budget_enabled,
    apikey_signature_enabled: data.apikey_signature_enabled,
    apikey_signature_patterns: data.apikey_signature_patterns.filter((pattern) => pattern.trim() !== ""),
  }),
});
</script>
