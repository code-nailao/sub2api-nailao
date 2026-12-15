<template>
  <!-- Claude Code Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.claudeCode.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.claudeCode.description") }}
      </p>
    </div>
    <div class="p-6">
      <div>
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{ t("admin.settings.claudeCode.minVersion") }}
        </label>
        <input
          v-model="form.min_claude_code_version"
          type="text"
          class="input max-w-xs font-mono text-sm"
          :placeholder="
            t('admin.settings.claudeCode.minVersionPlaceholder')
          "
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.claudeCode.minVersionHint") }}
        </p>
      </div>
      <div class="mt-4">
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{ t("admin.settings.claudeCode.maxVersion") }}
        </label>
        <input
          v-model="form.max_claude_code_version"
          type="text"
          class="input max-w-xs font-mono text-sm"
          :placeholder="
            t('admin.settings.claudeCode.maxVersionPlaceholder')
          "
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.claudeCode.maxVersionHint") }}
        </p>
      </div>
    </div>
  </div>

  <!-- Codex Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.gatewayForwarding.codexHardeningTitle") }}
      </h2>
    </div>
    <div class="p-6 space-y-4">
        <div>
          <h3 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ t("admin.settings.gatewayForwarding.codexClientRestrictionTitle") }}
          </h3>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.codexHardeningDesc") }}
          </p>
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.gatewayForwarding.minCodexVersion") }}
            </label>
            <input
              v-model="form.min_codex_version"
              type="text"
              class="input w-full font-mono text-sm"
              :placeholder="
                t(
                  'admin.settings.gatewayForwarding.minCodexVersionPlaceholder',
                )
              "
            />
          </div>
          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.gatewayForwarding.maxCodexVersion") }}
            </label>
            <input
              v-model="form.max_codex_version"
              type="text"
              class="input w-full font-mono text-sm"
              :placeholder="
                t(
                  'admin.settings.gatewayForwarding.maxCodexVersionPlaceholder',
                )
              "
            />
          </div>
        </div>
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.gatewayForwarding.codexVersionHint") }}
        </p>

        <div>
          <label class="block text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t("admin.settings.gatewayForwarding.codexFingerprintSignals") }}
          </label>
          <p class="mb-2 mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.codexFingerprintSignalsDesc") }}
          </p>
          <div
            v-for="(row, i) in codexFingerprintRows"
            :key="`codex-fp-${i}`"
            class="mb-2 flex flex-wrap items-center gap-2"
          >
            <select v-model="row.type" class="input text-sm sm:w-36">
              <option value="header_exact">{{ t("admin.settings.gatewayForwarding.codexFpTypeHeaderExact") }}</option>
              <option value="header_prefix">{{ t("admin.settings.gatewayForwarding.codexFpTypeHeaderPrefix") }}</option>
              <option value="body_path">{{ t("admin.settings.gatewayForwarding.codexFpTypeBodyPath") }}</option>
            </select>
            <input
              v-model="row.match"
              type="text"
              class="input min-w-0 font-mono text-sm sm:flex-1"
              :placeholder="t('admin.settings.gatewayForwarding.codexFpMatchPlaceholder')"
            />
            <label class="flex shrink-0 items-center gap-1 text-xs text-gray-600 dark:text-gray-400">
              <input v-model="row.required" type="checkbox" />
              {{ t("admin.settings.gatewayForwarding.codexFpRequired") }}
            </label>
            <button
              type="button"
              class="btn btn-secondary btn-sm shrink-0 text-red-600 hover:text-red-700 dark:text-red-400"
              @click="removeCodexFingerprintRow(i)"
            >
              {{ t("admin.settings.gatewayForwarding.codexRemoveRow") }}
            </button>
          </div>
          <button type="button" class="btn btn-secondary btn-sm" @click="addCodexFingerprintRow">
            {{ t("admin.settings.gatewayForwarding.codexAddRow") }}
          </button>
          <p
            v-if="codexFingerprintNoRequired"
            class="mt-2 text-xs text-amber-600 dark:text-amber-500"
          >
            {{ t("admin.settings.gatewayForwarding.codexFingerprintNoRequiredWarn") }}
          </p>
        </div>

        <div class="flex items-center justify-between">
          <div class="pr-4">
            <label
              class="block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{
                t("admin.settings.gatewayForwarding.codexAllowAppServer")
              }}
            </label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{
                t(
                  "admin.settings.gatewayForwarding.codexAllowAppServerDesc",
                )
              }}
            </p>
          </div>
          <Toggle
            v-model="form.codex_cli_only_allow_app_server_clients"
          />
        </div>

        <div>
          <label
            class="block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.gatewayForwarding.codexBlacklist") }}
          </label>
          <p class="mb-2 mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.codexBlacklistDesc") }}
          </p>
          <div
            v-for="(row, i) in codexBlacklistRows"
            :key="`codex-bl-${i}`"
            class="mb-2 flex gap-2"
          >
            <input
              v-model="row.originator"
              type="text"
              class="input w-1/3 font-mono text-sm"
              :placeholder="
                t(
                  'admin.settings.gatewayForwarding.codexOriginatorPlaceholder',
                )
              "
            />
            <input
              v-model="row.uaContains"
              type="text"
              class="input flex-1 font-mono text-sm"
              :placeholder="
                t(
                  'admin.settings.gatewayForwarding.codexUaContainsPlaceholder',
                )
              "
            />
            <button
              type="button"
              class="btn btn-secondary btn-sm shrink-0 text-red-600 hover:text-red-700 dark:text-red-400"
              @click="removeCodexBlacklistRow(i)"
            >
              {{ t("admin.settings.gatewayForwarding.codexRemoveRow") }}
            </button>
          </div>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            @click="addCodexBlacklistRow"
          >
            {{ t("admin.settings.gatewayForwarding.codexAddRow") }}
          </button>
        </div>

        <div>
          <label
            class="block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.gatewayForwarding.codexWhitelist") }}
          </label>
          <p class="mb-2 mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.gatewayForwarding.codexWhitelistDesc") }}
          </p>
          <div
            v-for="(row, i) in codexWhitelistRows"
            :key="`codex-wl-${i}`"
            class="mb-2 flex gap-2"
          >
            <input
              v-model="row.originator"
              type="text"
              class="input w-1/3 font-mono text-sm"
              :placeholder="
                t(
                  'admin.settings.gatewayForwarding.codexOriginatorPlaceholder',
                )
              "
            />
            <input
              v-model="row.uaContains"
              type="text"
              class="input flex-1 font-mono text-sm"
              :placeholder="
                t(
                  'admin.settings.gatewayForwarding.codexUaContainsPlaceholder',
                )
              "
            />
            <label
              class="flex shrink-0 items-center gap-1 text-xs text-gray-600 dark:text-gray-400"
              :title="
                t(
                  'admin.settings.gatewayForwarding.codexWhitelistSkipFingerprintTooltip',
                )
              "
            >
              <input
                v-model="row.skipEngineFingerprint"
                type="checkbox"
              />
              {{
                t(
                  'admin.settings.gatewayForwarding.codexWhitelistSkipFingerprint',
                )
              }}
            </label>
            <button
              type="button"
              class="btn btn-secondary btn-sm shrink-0 text-red-600 hover:text-red-700 dark:text-red-400"
              @click="removeCodexWhitelistRow(i)"
            >
              {{ t("admin.settings.gatewayForwarding.codexRemoveRow") }}
            </button>
          </div>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            @click="addCodexWhitelistRow"
          >
            {{ t("admin.settings.gatewayForwarding.codexAddRow") }}
          </button>
        </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useSettingsSection } from "../useSettingsTab";
import Toggle from "@/components/common/Toggle.vue";
import {
  parseFingerprintSignalsToRows,
  serializeFingerprintRowsToJSON,
  defaultFingerprintSignalRows,
  type FingerprintSignalRow,
} from "../../codexFingerprintSignals";
import { useSettingsText } from "../useSettingsPage";

const { t } = useSettingsText();

const form = reactive({
  // Claude Code version check
  min_claude_code_version: "",
  max_claude_code_version: "",
  // codex_cli_only 加固
  min_codex_version: "",
  max_codex_version: "",
  codex_cli_only_blacklist: "",
  codex_cli_only_whitelist: "",
  codex_cli_only_allow_app_server_clients: false,
  codex_cli_only_engine_fingerprint_signals: "",
});

// ── codex_cli_only 黑/白名单结构化编辑（行 ↔ JSON）──
interface CodexClientRow {
  originator: string;
  uaContains: string; // 逗号分隔，序列化时拆成 ua_contains 数组
  skipEngineFingerprint?: boolean; // 仅白名单：命中即跳过引擎指纹门
}
const codexBlacklistRows = ref<CodexClientRow[]>([]);
const codexWhitelistRows = ref<CodexClientRow[]>([]);
const codexFingerprintRows = ref<FingerprintSignalRow[]>([]);
const codexFingerprintNoRequired = computed(
  () => !codexFingerprintRows.value.some((r) => r.required),
);
function addCodexFingerprintRow(): void {
  codexFingerprintRows.value.push({ type: "header_exact", match: "", required: false });
}
function removeCodexFingerprintRow(i: number): void {
  codexFingerprintRows.value.splice(i, 1);
}

function parseCodexEntriesToRows(raw: string): CodexClientRow[] {
  if (!raw || !raw.trim()) return [];
  try {
    const arr = JSON.parse(raw);
    if (!Array.isArray(arr)) return [];
    return arr.map((e) => ({
      originator: typeof e?.originator === "string" ? e.originator : "",
      uaContains: Array.isArray(e?.ua_contains)
        ? e.ua_contains
            .filter((x: unknown) => typeof x === "string")
            .join(", ")
        : "",
      skipEngineFingerprint: e?.skip_engine_fingerprint === true,
    }));
  } catch {
    return [];
  }
}

function serializeCodexRowsToJSON(rows: CodexClientRow[]): string {
  const entries = rows
    .map((r) => {
      const entry: {
        originator: string;
        ua_contains: string[];
        skip_engine_fingerprint?: boolean;
      } = {
        originator: r.originator.trim(),
        ua_contains: r.uaContains
          .split(",")
          .map((s) => s.trim())
          .filter((s) => s.length > 0),
      };
      if (r.skipEngineFingerprint) entry.skip_engine_fingerprint = true;
      return entry;
    })
    .filter((e) => e.originator !== "" || e.ua_contains.length > 0);
  return entries.length > 0 ? JSON.stringify(entries) : "";
}

function addCodexBlacklistRow(): void {
  codexBlacklistRows.value.push({ originator: "", uaContains: "" });
}
function removeCodexBlacklistRow(i: number): void {
  codexBlacklistRows.value.splice(i, 1);
}
function addCodexWhitelistRow(): void {
  codexWhitelistRows.value.push({
    originator: "",
    uaContains: "",
    skipEngineFingerprint: false,
  });
}
function removeCodexWhitelistRow(i: number): void {
  codexWhitelistRows.value.splice(i, 1);
}

useSettingsSection({
  form,
  // Version range validation compares both ends of the same client range.
  include: (key, changed, loaded) => loaded && (
    ((key === "min_codex_version" || key === "max_codex_version")
      && (changed.has("min_codex_version") || changed.has("max_codex_version")))
    || ((key === "min_claude_code_version" || key === "max_claude_code_version")
      && (changed.has("min_claude_code_version") || changed.has("max_claude_code_version")))
  ),
  load(_, accept) {
    if (accept("codex_cli_only_blacklist")) {
      codexBlacklistRows.value = parseCodexEntriesToRows(form.codex_cli_only_blacklist);
    }
    if (accept("codex_cli_only_whitelist")) {
      codexWhitelistRows.value = parseCodexEntriesToRows(form.codex_cli_only_whitelist);
    }
    if (accept("codex_cli_only_engine_fingerprint_signals")) {
      codexFingerprintRows.value = form.codex_cli_only_engine_fingerprint_signals
        ? parseFingerprintSignalsToRows(form.codex_cli_only_engine_fingerprint_signals)
        : defaultFingerprintSignalRows();
    }
  },
  payload: () => ({
    min_claude_code_version: form.min_claude_code_version,
    max_claude_code_version: form.max_claude_code_version,
    min_codex_version: form.min_codex_version?.trim() || "",
    max_codex_version: form.max_codex_version?.trim() || "",
    codex_cli_only_allow_app_server_clients:
      form.codex_cli_only_allow_app_server_clients,
    codex_cli_only_engine_fingerprint_signals: serializeFingerprintRowsToJSON(
      codexFingerprintRows.value,
    ),
    codex_cli_only_blacklist: serializeCodexRowsToJSON(
      codexBlacklistRows.value,
    ),
    codex_cli_only_whitelist: serializeCodexRowsToJSON(
      codexWhitelistRows.value,
    ),
  }),
});
</script>
