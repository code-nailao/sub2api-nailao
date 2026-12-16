<template>
  <!-- Gateway Forwarding Behavior -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.gatewayForwarding.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.gatewayForwarding.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="grid gap-5 border-b border-gray-100 pb-5 dark:border-dark-700 md:grid-cols-[minmax(0,1fr)_auto] md:items-end">
        <div>
          <label
            for="grok-default-text-model"
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.gatewayForwarding.grokDefaultTextModel") }}
          </label>
          <input
            id="grok-default-text-model"
            v-model.trim="form.grok_default_text_model"
            type="text"
            class="input mt-2 w-full"
            list="grok-default-text-model-options"
            data-testid="grok-default-text-model"
            placeholder="grok-4.5"
          />
          <datalist id="grok-default-text-model-options">
            <option value="grok-4.5" />
            <option value="grok-4.1-fast" />
            <option value="grok-4" />
          </datalist>
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.grokDefaultTextModelHint") }}
          </p>
        </div>
        <div class="flex items-center justify-between gap-5 md:min-w-72">
          <div>
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.settings.gatewayForwarding.grokCrossClientMap") }}
            </label>
            <p class="mt-0.5 max-w-sm text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.gatewayForwarding.grokCrossClientMapHint") }}
            </p>
          </div>
          <Toggle
            v-model="form.grok_cross_client_model_map_enabled"
            data-testid="grok-cross-client-model-map-toggle"
          />
        </div>
        </div>
        <div class="md:col-span-2">
          <label
            for="grok-default-base-url-mode"
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.gatewayForwarding.grokDefaultBaseURLMode") }}
          </label>
          <select
            id="grok-default-base-url-mode"
            v-model="form.grok_default_base_url_mode"
            class="input mt-2 w-full"
            data-testid="grok-default-base-url-mode"
          >
            <option value="cli">{{ t("admin.settings.gatewayForwarding.grokBaseURLModeCLI") }}</option>
            <option value="api">{{ t("admin.settings.gatewayForwarding.grokBaseURLModeAPI") }}</option>
            <option value="us-east-1">{{ t("admin.settings.gatewayForwarding.grokBaseURLModeUSEast1") }}</option>
            <option value="us-west-2">{{ t("admin.settings.gatewayForwarding.grokBaseURLModeUSWest2") }}</option>
            <option value="eu-west-1">{{ t("admin.settings.gatewayForwarding.grokBaseURLModeEUWest1") }}</option>
          </select>
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.grokDefaultBaseURLModeHint") }}
          </p>
        </div>

      <!-- OpenAI Responses 首 token 统计 -->
      <div class="border-b border-gray-100 pb-5 dark:border-dark-700 md:col-span-2">
        <label
          for="openai-ttft-mode"
          class="text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{ t("admin.settings.gatewayForwarding.openaiTTFTMode") }}
        </label>
        <select
          id="openai-ttft-mode"
          v-model="form.openai_ttft_mode"
          class="input mt-2 w-full"
          data-testid="openai-ttft-mode"
        >
          <option value="semantic">
            {{ t("admin.settings.gatewayForwarding.openaiTTFTModeSemantic") }}
          </option>
          <option value="visible">
            {{ t("admin.settings.gatewayForwarding.openaiTTFTModeVisible") }}
          </option>
        </select>
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.gatewayForwarding.openaiTTFTModeHint") }}
        </p>
      </div>

      <!-- Fingerprint Unification -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t(
                "admin.settings.gatewayForwarding.fingerprintUnification",
              )
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.fingerprintUnificationHint",
              )
            }}
          </p>
        </div>
        <Toggle v-model="form.enable_fingerprint_unification" />
      </div>

      <!-- Metadata Passthrough -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t("admin.settings.gatewayForwarding.metadataPassthrough")
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.metadataPassthroughHint",
              )
            }}
          </p>
        </div>
        <Toggle v-model="form.enable_metadata_passthrough" />
      </div>

      <!-- CCH Signing -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.gatewayForwarding.cchSigning") }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.cchSigningHint") }}
          </p>
        </div>
        <Toggle v-model="form.enable_cch_signing" />
      </div>
      <SystemPromptSettings />

      <!-- Anthropic Cache TTL 1h Injection -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t(
                "admin.settings.gatewayForwarding.anthropicCacheTTL1hInjection",
              )
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.anthropicCacheTTL1hInjectionHint",
              )
            }}
          </p>
        </div>
        <Toggle
          v-model="form.enable_anthropic_cache_ttl_1h_injection"
        />
      </div>

      <!-- messages cache_control 改写 -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t(
                "admin.settings.gatewayForwarding.rewriteMessageCacheControl",
              )
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.rewriteMessageCacheControlHint",
              )
            }}
          </p>
        </div>
        <Toggle v-model="form.rewrite_message_cache_control" />
      </div>

      <!-- 客户端 dateline 归一化（仅 Anthropic OAuth/SetupToken） -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t(
                "admin.settings.gatewayForwarding.clientDatelineNormalization",
              )
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.clientDatelineNormalizationHint",
              )
            }}
          </p>
        </div>
        <Toggle
          v-model="form.enable_client_dateline_normalization"
        />
      </div>

      <!-- Antigravity UA 版本 -->
      <div>
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{
            t(
              "admin.settings.gatewayForwarding.antigravityUserAgentVersion",
            )
          }}
        </label>
        <input
          v-model="form.antigravity_user_agent_version"
          type="text"
          class="input max-w-xs font-mono text-sm"
          :placeholder="
            t(
              'admin.settings.gatewayForwarding.antigravityUserAgentVersionPlaceholder',
            )
          "
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{
            t(
              "admin.settings.gatewayForwarding.antigravityUserAgentVersionHint",
            )
          }}
        </p>
      </div>

      <!-- OpenAI Codex UA -->
      <div>
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{
            t(
              "admin.settings.gatewayForwarding.openaiCodexUserAgent",
            )
          }}
        </label>
        <input
          v-model="form.openai_codex_user_agent"
          type="text"
          class="input w-full font-mono text-sm"
          :placeholder="
            t(
              'admin.settings.gatewayForwarding.openaiCodexUserAgentPlaceholder',
            )
          "
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{
            t(
              "admin.settings.gatewayForwarding.openaiCodexUserAgentHint",
            )
          }}
        </p>
      </div>

      <!-- Codex 客户端版本号 -->
      <div>
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{
            t(
              "admin.settings.gatewayForwarding.openaiCodexClientVersion",
            )
          }}
        </label>
        <input
          v-model="form.openai_codex_client_version"
          type="text"
          class="input w-full font-mono text-sm"
          :placeholder="
            t(
              'admin.settings.gatewayForwarding.openaiCodexClientVersionPlaceholder',
            )
          "
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{
            t(
              "admin.settings.gatewayForwarding.openaiCodexClientVersionHint",
            )
          }}
        </p>
      </div>

      <!-- Codex 版本号自动同步 -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t(
                "admin.settings.gatewayForwarding.openaiCodexVersionAutoSync",
              )
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.openaiCodexVersionAutoSyncHint",
              )
            }}
          </p>
          <p
            v-if="codexSyncedVersionLabel"
            class="mt-0.5 text-xs text-gray-500 dark:text-gray-400"
          >
            {{ codexSyncedVersionLabel }}
          </p>
        </div>
        <Toggle v-model="form.openai_codex_version_auto_sync_enabled" />
      </div>

      <!-- Claude Code 客户端版本号 -->
      <div>
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{
            t(
              "admin.settings.gatewayForwarding.claudeCodeClientVersion",
            )
          }}
        </label>
        <input
          v-model="form.claude_code_client_version"
          type="text"
          class="input w-full font-mono text-sm"
          placeholder="2.1.280"
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{
            t(
              "admin.settings.gatewayForwarding.claudeCodeClientVersionHint",
            )
          }}
        </p>
      </div>

      <!-- Claude Code 版本号自动同步 -->
      <div class="flex items-center justify-between">
        <div>
          <label
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t(
                "admin.settings.gatewayForwarding.claudeCodeVersionAutoSync",
              )
            }}
          </label>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                "admin.settings.gatewayForwarding.claudeCodeVersionAutoSyncHint",
              )
            }}
          </p>
          <p
            v-if="claudeSyncedVersionLabel"
            class="mt-0.5 text-xs text-gray-500 dark:text-gray-400"
          >
            {{ claudeSyncedVersionLabel }}
          </p>
        </div>
        <Toggle v-model="form.claude_code_version_auto_sync_enabled" />
      </div>

    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive } from "vue";
import { useSettingsSection } from "../useSettingsTab";
import Toggle from "@/components/common/Toggle.vue";
import SystemPromptSettings from "./SystemPromptSettings.vue";
import { useSettingsText } from "../useSettingsPage";

const { t } = useSettingsText();

const form = reactive({
  grok_default_text_model: "grok-4.5",
  grok_cross_client_model_map_enabled: false,
  grok_default_base_url_mode: "cli",
  // Gateway forwarding behavior
  openai_ttft_mode: "semantic",
  enable_fingerprint_unification: true,
  enable_metadata_passthrough: false,
  enable_cch_signing: false,
  enable_anthropic_cache_ttl_1h_injection: false,
  rewrite_message_cache_control: false,
  enable_client_dateline_normalization: true,
  antigravity_user_agent_version: "",
  openai_codex_user_agent: "",
  openai_codex_client_version: "",
  // 只读展示：自动同步任务写入的官方最新稳定版，不参与提交（提交载荷按字段显式构造）
  openai_codex_client_version_synced: "",
  openai_codex_version_auto_sync_enabled: true,
  claude_code_client_version: "",
  // 只读展示：自动同步任务写入的官方最新稳定版，不参与提交（提交载荷按字段显式构造）
  claude_code_client_version_synced: "",
  claude_code_version_auto_sync_enabled: true,
});

const codexSyncedVersionLabel = computed(() => {
  const synced = form.openai_codex_client_version_synced?.trim();
  if (!synced) return "";
  return t("admin.settings.gatewayForwarding.openaiCodexVersionSyncedValue", {
    version: synced,
  });
});

const claudeSyncedVersionLabel = computed(() => {
  const synced = form.claude_code_client_version_synced?.trim();
  if (!synced) return "";
  return t("admin.settings.gatewayForwarding.claudeCodeVersionSyncedValue", {
    version: synced,
  });
});

useSettingsSection({
  form,
  payload: () => ({
    grok_default_text_model:
      form.grok_default_text_model.trim() || "grok-4.5",
    grok_cross_client_model_map_enabled:
      form.grok_cross_client_model_map_enabled,
    grok_default_base_url_mode: form.grok_default_base_url_mode,
    openai_ttft_mode:
      form.openai_ttft_mode === "visible" ? "visible" : "semantic",
    enable_fingerprint_unification: form.enable_fingerprint_unification,
    enable_metadata_passthrough: form.enable_metadata_passthrough,
    enable_cch_signing: form.enable_cch_signing,
    enable_anthropic_cache_ttl_1h_injection:
      form.enable_anthropic_cache_ttl_1h_injection,
    rewrite_message_cache_control: form.rewrite_message_cache_control,
    enable_client_dateline_normalization:
      form.enable_client_dateline_normalization,
    antigravity_user_agent_version:
      form.antigravity_user_agent_version?.trim() || "",
    openai_codex_user_agent:
      form.openai_codex_user_agent?.trim() || "",
    openai_codex_client_version:
      form.openai_codex_client_version?.trim() || "",
    openai_codex_version_auto_sync_enabled:
      form.openai_codex_version_auto_sync_enabled,
    claude_code_client_version: form.claude_code_client_version?.trim() || "",
    claude_code_version_auto_sync_enabled:
      form.claude_code_version_auto_sync_enabled,
  }),
});

// These legacy fields have no visible editor. Keep programmatic access on
// the gateway draft without re-submitting them on a normal forwarding save.
const legacy = reactive({
  enable_model_fallback: false,
  fallback_model_anthropic: "",
  fallback_model_openai: "",
  fallback_model_gemini: "",
  fallback_model_antigravity: "",
  enable_identity_patch: false,
  identity_patch_prompt: "",
});
useSettingsSection({
  form: legacy,
  payload: () => ({ ...legacy }),
});
</script>
