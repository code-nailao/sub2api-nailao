<template>
  <!-- Claude OAuth System Prompt Injection -->
  <div class="flex items-center justify-between">
    <div>
      <label
        class="text-sm font-medium text-gray-700 dark:text-gray-300"
      >
        {{
          t(
            "admin.settings.gatewayForwarding.claudeOAuthSystemPromptInjection",
          )
        }}
      </label>
      <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
        {{
          t(
            "admin.settings.gatewayForwarding.claudeOAuthSystemPromptInjectionHint",
          )
        }}
      </p>
    </div>
    <Toggle
      v-model="form.enable_claude_oauth_system_prompt_injection"
    />
  </div>

  <div>
    <label
      class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
    >
      {{
        t(
          "admin.settings.gatewayForwarding.claudeOAuthSystemPromptBlocks",
        )
      }}
    </label>
    <div class="space-y-3">
      <div
        v-for="(block, index) in claudeOAuthSystemPromptBlocks"
        :key="block.id"
        class="rounded-lg border border-gray-200 bg-gray-50 p-4 dark:border-dark-700 dark:bg-dark-800/60"
      >
        <div
          :class="[
            'flex flex-wrap items-center justify-between gap-3',
            block.expanded && 'mb-3',
          ]"
        >
          <div class="min-w-0">
            <div
              class="text-sm font-medium text-gray-900 dark:text-white"
            >
              {{
                t(
                  "admin.settings.gatewayForwarding.systemBlockTitle",
                  { index: index + 1 },
                )
              }}
            </div>
            <div
              class="mt-0.5 text-xs text-gray-500 dark:text-gray-400"
            >
              {{ getClaudeOAuthPresetLabel(block.preset) }}
            </div>
          </div>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="btn btn-secondary btn-sm px-2"
              :title="
                block.expanded
                  ? t(
                      'admin.settings.gatewayForwarding.systemBlockHide',
                    )
                  : t(
                      'admin.settings.gatewayForwarding.systemBlockShow',
                    )
              "
              :aria-label="
                block.expanded
                  ? t(
                      'admin.settings.gatewayForwarding.systemBlockHide',
                    )
                  : t(
                      'admin.settings.gatewayForwarding.systemBlockShow',
                    )
              "
              @click="toggleClaudeOAuthSystemPromptBlock(index)"
            >
              <Icon
                :name="block.expanded ? 'eyeOff' : 'eye'"
                size="xs"
              />
            </button>
            <button
              type="button"
              class="btn btn-secondary btn-sm px-2"
              :disabled="index === 0"
              @click="moveClaudeOAuthSystemPromptBlock(index, -1)"
            >
              <Icon name="arrowUp" size="xs" />
            </button>
            <button
              type="button"
              class="btn btn-secondary btn-sm px-2"
              :disabled="
                index === claudeOAuthSystemPromptBlocks.length - 1
              "
              @click="moveClaudeOAuthSystemPromptBlock(index, 1)"
            >
              <Icon name="arrowDown" size="xs" />
            </button>
            <Toggle v-model="block.enabled" />
            <button
              type="button"
              class="btn btn-secondary btn-sm px-2 text-red-600 hover:text-red-700 dark:text-red-400"
              @click="removeClaudeOAuthSystemPromptBlock(index)"
            >
              <Icon name="trash" size="xs" />
            </button>
          </div>
        </div>

        <div v-show="block.expanded">
          <div class="grid gap-3 md:grid-cols-2">
            <div>
              <label
                class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-300"
              >
                {{
                  t(
                    "admin.settings.gatewayForwarding.systemBlockPreset",
                  )
                }}
              </label>
              <Select
                v-model="block.preset"
                :options="claudeOAuthSystemPromptPresetOptions"
                @change="
                  (value) =>
                    applyClaudeOAuthSystemPromptPreset(index, value)
                "
              />
            </div>
            <div>
              <label
                class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-300"
              >
                {{
                  t(
                    "admin.settings.gatewayForwarding.systemBlockType",
                  )
                }}
              </label>
              <Select
                v-model="block.type"
                :options="claudeOAuthSystemPromptBlockTypeOptions"
              />
            </div>
          </div>

          <div class="mt-3">
            <label
              class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-300"
            >
              {{ t("admin.settings.gatewayForwarding.systemBlockText") }}
            </label>
            <textarea
              v-model="block.text"
              rows="6"
              class="input w-full resize-y font-mono text-xs leading-5"
              @input="markClaudeOAuthSystemPromptBlockCustom(block)"
            />
          </div>

          <div
            class="mt-3 grid gap-3 md:grid-cols-[minmax(0,1fr)_160px]"
          >
            <div class="flex items-center justify-between gap-4">
              <div>
                <label
                  class="text-xs font-medium text-gray-600 dark:text-gray-300"
                >
                  {{
                    t(
                      "admin.settings.gatewayForwarding.systemBlockCacheControl",
                    )
                  }}
                </label>
              </div>
              <Toggle v-model="block.cacheControlEnabled" />
            </div>
            <div v-if="block.cacheControlEnabled">
              <Select
                v-model="block.cacheControlTTL"
                :options="claudeOAuthSystemPromptCacheTTLOptions"
              />
            </div>
          </div>
        </div>
      </div>
    </div>

    <div class="mt-3 flex flex-wrap gap-2">
      <button
        type="button"
        class="btn btn-secondary btn-sm"
        @click="addClaudeOAuthSystemPromptBlock"
      >
        <Icon name="plus" size="xs" />
        {{ t("admin.settings.gatewayForwarding.addSystemBlock") }}
      </button>
      <button
        type="button"
        class="btn btn-secondary btn-sm"
        @click="resetClaudeOAuthSystemPromptBlocks"
      >
        <Icon name="refresh" size="xs" />
        {{
          t("admin.settings.gatewayForwarding.resetSystemBlocks")
        }}
      </button>
    </div>
    <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
      {{
        t(
          "admin.settings.gatewayForwarding.claudeOAuthSystemPromptBlocksHint",
        )
      }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useSettingsSection } from "../useSettingsTab";
import Icon from "@/components/icons/Icon.vue";
import Select from "@/components/common/Select.vue";
import Toggle from "@/components/common/Toggle.vue";
import { useSettingsText } from "../useSettingsPage";

const { t } = useSettingsText();

type ClaudeOAuthSystemPromptPreset =
  | "billing"
  | "system"
  | "expansion"
  | "custom";

interface ClaudeOAuthSystemPromptBlock {
  id: string;
  enabled: boolean;
  expanded: boolean;
  type: "text";
  preset: ClaudeOAuthSystemPromptPreset;
  text: string;
  cacheControlEnabled: boolean;
  cacheControlTTL: string;
}

interface ClaudeOAuthSystemPromptRawBlock {
  enabled?: boolean;
  type?: string;
  text?: string;
  cache_control?: unknown;
}

const defaultClaudeCodeSystemPrompt =
  "You are Claude Code, Anthropic's official CLI for Claude.";

const defaultClaudeCodeExpansionPrompt = `You are an interactive agent that helps users with software engineering tasks. Use the instructions below and the tools available to you to assist the user.

IMPORTANT: Assist with authorized security testing, defensive security, CTF challenges, and educational contexts. Refuse requests for destructive techniques, DoS attacks, mass targeting, supply chain compromise, or detection evasion for malicious purposes. Dual-use security tools (C2 frameworks, credential testing, exploit development) require clear authorization context: pentesting engagements, CTF competitions, security research, or defensive use cases.
IMPORTANT: You must NEVER generate or guess URLs for the user unless you are confident that the URLs are for helping the user with programming. You may use URLs provided by the user in their messages or local files.

# Tone and style
 - Only use emojis if the user explicitly requests it. Avoid using emojis in all communication unless asked.
 - Your responses should be short and concise.
 - When referencing specific functions or pieces of code include the pattern file_path:line_number to allow the user to easily navigate to the source code location.
 - When referencing GitHub issues or pull requests, use the owner/repo#123 format (e.g. anthropics/claude-code#100) so they render as clickable links.
 - Do not use a colon before tool calls. Your tool calls may not be shown directly in the output, so text like "Let me read the file:" followed by a read tool call should just be "Let me read the file." with a period.`;

let claudeOAuthSystemPromptBlockID = 0;

function nextClaudeOAuthSystemPromptBlockID(): string {
  claudeOAuthSystemPromptBlockID += 1;
  return `claude-oauth-system-prompt-block-${claudeOAuthSystemPromptBlockID}`;
}

function normalizeClaudeOAuthSystemPromptCacheTTL(value: unknown): string {
  return typeof value === "string" && value.trim() ? value.trim() : "5m";
}

function detectClaudeOAuthSystemPromptPreset(
  text: string,
): ClaudeOAuthSystemPromptPreset {
  const trimmed = text.trim();
  if (trimmed === "{billing_header}") {
    return "billing";
  }
  if (
    trimmed === "{claude_code_system_prompt}" ||
    trimmed === defaultClaudeCodeSystemPrompt
  ) {
    return "system";
  }
  if (
    trimmed === "{claude_code_expansion_prompt}" ||
    trimmed === defaultClaudeCodeExpansionPrompt
  ) {
    return "expansion";
  }
  return "custom";
}

function normalizeClaudeOAuthSystemPromptBlockText(
  text: string,
  expansionPrompt = "",
): string {
  const trimmed = text.trim();
  if (trimmed === "{claude_code_system_prompt}") {
    return defaultClaudeCodeSystemPrompt;
  }
  if (trimmed === "{claude_code_expansion_prompt}") {
    return expansionPrompt.trim() || defaultClaudeCodeExpansionPrompt;
  }
  return text;
}

function createClaudeOAuthSystemPromptBlock(
  overrides: Partial<ClaudeOAuthSystemPromptBlock> = {},
): ClaudeOAuthSystemPromptBlock {
  const text = overrides.text ?? "";
  return {
    id: nextClaudeOAuthSystemPromptBlockID(),
    enabled: overrides.enabled ?? true,
    expanded: overrides.expanded ?? true,
    type: "text",
    preset: overrides.preset ?? detectClaudeOAuthSystemPromptPreset(text),
    text,
    cacheControlEnabled: overrides.cacheControlEnabled ?? false,
    cacheControlTTL: overrides.cacheControlTTL ?? "5m",
  };
}

function createDefaultClaudeOAuthSystemPromptBlocks(
  expansionPrompt = "",
): ClaudeOAuthSystemPromptBlock[] {
  const normalizedExpansionPrompt = expansionPrompt.trim();
  const expansionText =
    normalizedExpansionPrompt || defaultClaudeCodeExpansionPrompt;

  return [
    createClaudeOAuthSystemPromptBlock({
      preset: "billing",
      text: "{billing_header}",
    }),
    createClaudeOAuthSystemPromptBlock({
      preset: "system",
      text: defaultClaudeCodeSystemPrompt,
    }),
    createClaudeOAuthSystemPromptBlock({
      preset:
        expansionText === defaultClaudeCodeExpansionPrompt
          ? "expansion"
          : "custom",
      text: expansionText,
      cacheControlEnabled: true,
      cacheControlTTL: "5m",
    }),
  ];
}

function parseClaudeOAuthSystemPromptCacheControl(cacheControl: unknown): {
  enabled: boolean;
  ttl: string;
} {
  if (cacheControl === true) {
    return { enabled: true, ttl: "5m" };
  }
  if (
    cacheControl &&
    typeof cacheControl === "object" &&
    !Array.isArray(cacheControl)
  ) {
    return {
      enabled: true,
      ttl: normalizeClaudeOAuthSystemPromptCacheTTL(
        (cacheControl as Record<string, unknown>).ttl,
      ),
    };
  }
  return { enabled: false, ttl: "5m" };
}

function parseClaudeOAuthSystemPromptBlocks(
  raw: string,
  expansionPrompt = "",
): ClaudeOAuthSystemPromptBlock[] {
  const trimmed = raw.trim();
  if (!trimmed) {
    return createDefaultClaudeOAuthSystemPromptBlocks(expansionPrompt);
  }

  try {
    const parsed = JSON.parse(trimmed) as
      | ClaudeOAuthSystemPromptRawBlock[]
      | { blocks?: ClaudeOAuthSystemPromptRawBlock[] };
    const rawBlocks = Array.isArray(parsed)
      ? parsed
      : Array.isArray(parsed.blocks)
        ? parsed.blocks
        : [];

    if (rawBlocks.length === 0) {
      return createDefaultClaudeOAuthSystemPromptBlocks(expansionPrompt);
    }

    return rawBlocks.map((block) => {
      const cacheControl = parseClaudeOAuthSystemPromptCacheControl(
        block.cache_control,
      );
      const text = normalizeClaudeOAuthSystemPromptBlockText(
        typeof block.text === "string" ? block.text : "",
        expansionPrompt,
      );
      return createClaudeOAuthSystemPromptBlock({
        enabled: block.enabled !== false,
        type: "text",
        text,
        preset: detectClaudeOAuthSystemPromptPreset(text),
        cacheControlEnabled: cacheControl.enabled,
        cacheControlTTL: cacheControl.ttl,
      });
    });
  } catch (_error) {
    return createDefaultClaudeOAuthSystemPromptBlocks(expansionPrompt);
  }
}

function serializeClaudeOAuthSystemPromptBlocksToJSON(
  blocks: ClaudeOAuthSystemPromptBlock[],
): string {
  const source =
    blocks.length > 0
      ? blocks
      : [
          createClaudeOAuthSystemPromptBlock({
            enabled: false,
            preset: "custom",
            text: "",
          }),
        ];

  const rawBlocks = source.map((block) => {
    const raw: ClaudeOAuthSystemPromptRawBlock = {
      enabled: block.enabled,
      type: block.type || "text",
      text: block.text,
    };
    if (block.cacheControlEnabled) {
      raw.cache_control = {
        type: "ephemeral",
        ttl: normalizeClaudeOAuthSystemPromptCacheTTL(block.cacheControlTTL),
      };
    }
    return raw;
  });

  return JSON.stringify(rawBlocks, null, 2);
}

const defaultClaudeOAuthSystemPromptBlocks =
  serializeClaudeOAuthSystemPromptBlocksToJSON(
    createDefaultClaudeOAuthSystemPromptBlocks(),
  );

const form = reactive({
  enable_claude_oauth_system_prompt_injection: true,
  claude_oauth_system_prompt: "",
  claude_oauth_system_prompt_blocks: defaultClaudeOAuthSystemPromptBlocks,
});

const claudeOAuthSystemPromptBlocks = ref<ClaudeOAuthSystemPromptBlock[]>(
  createDefaultClaudeOAuthSystemPromptBlocks(),
);

const claudeOAuthSystemPromptPresetOptions = computed(() => [
  {
    value: "billing",
    label: t("admin.settings.gatewayForwarding.systemBlockPresetBilling"),
  },
  {
    value: "system",
    label: t("admin.settings.gatewayForwarding.systemBlockPresetIdentity"),
  },
  {
    value: "expansion",
    label: t("admin.settings.gatewayForwarding.systemBlockPresetExpansion"),
  },
  {
    value: "custom",
    label: t("admin.settings.gatewayForwarding.systemBlockPresetCustom"),
  },
]);

const claudeOAuthSystemPromptBlockTypeOptions = computed(() => [
  {
    value: "text",
    label: t("admin.settings.gatewayForwarding.systemBlockTypeText"),
  },
]);

const claudeOAuthSystemPromptCacheTTLOptions = computed(() => [
  { value: "5m", label: t("admin.settings.gatewayForwarding.cacheTTL5m") },
  { value: "1h", label: t("admin.settings.gatewayForwarding.cacheTTL1h") },
]);

function getClaudeOAuthPresetLabel(
  preset: ClaudeOAuthSystemPromptPreset,
): string {
  return (
    claudeOAuthSystemPromptPresetOptions.value.find(
      (option) => option.value === preset,
    )?.label || t("admin.settings.gatewayForwarding.systemBlockPresetCustom")
  );
}

function syncClaudeOAuthSystemPromptBlocksFormField(): void {
  form.claude_oauth_system_prompt_blocks =
    serializeClaudeOAuthSystemPromptBlocksToJSON(
      claudeOAuthSystemPromptBlocks.value,
    );
}

function addClaudeOAuthSystemPromptBlock(): void {
  claudeOAuthSystemPromptBlocks.value.push(
    createClaudeOAuthSystemPromptBlock({
      expanded: true,
      preset: "custom",
      text: "",
    }),
  );
  syncClaudeOAuthSystemPromptBlocksFormField();
}

function toggleClaudeOAuthSystemPromptBlock(index: number): void {
  const block = claudeOAuthSystemPromptBlocks.value[index];
  if (!block) {
    return;
  }
  block.expanded = !block.expanded;
}

function removeClaudeOAuthSystemPromptBlock(index: number): void {
  claudeOAuthSystemPromptBlocks.value.splice(index, 1);
  syncClaudeOAuthSystemPromptBlocksFormField();
}

function moveClaudeOAuthSystemPromptBlock(
  index: number,
  direction: -1 | 1,
): void {
  const targetIndex = index + direction;
  if (
    targetIndex < 0 ||
    targetIndex >= claudeOAuthSystemPromptBlocks.value.length
  ) {
    return;
  }
  const blocks = claudeOAuthSystemPromptBlocks.value;
  const current = blocks[index];
  blocks[index] = blocks[targetIndex];
  blocks[targetIndex] = current;
  syncClaudeOAuthSystemPromptBlocksFormField();
}

function applyClaudeOAuthSystemPromptPreset(
  index: number,
  value: string | number | boolean | null,
): void {
  const block = claudeOAuthSystemPromptBlocks.value[index];
  if (!block) {
    return;
  }
  const preset = String(value || "custom") as ClaudeOAuthSystemPromptPreset;
  block.preset = preset;
  block.type = "text";
  if (preset === "billing") {
    block.text = "{billing_header}";
    block.cacheControlEnabled = false;
    block.cacheControlTTL = "5m";
  } else if (preset === "system") {
    block.text = defaultClaudeCodeSystemPrompt;
    block.cacheControlEnabled = false;
    block.cacheControlTTL = "5m";
  } else if (preset === "expansion") {
    block.text =
      form.claude_oauth_system_prompt.trim() ||
      defaultClaudeCodeExpansionPrompt;
    block.cacheControlEnabled = true;
    block.cacheControlTTL = "5m";
  }
  syncClaudeOAuthSystemPromptBlocksFormField();
}

function markClaudeOAuthSystemPromptBlockCustom(
  block: ClaudeOAuthSystemPromptBlock,
): void {
  block.preset = detectClaudeOAuthSystemPromptPreset(block.text);
  syncClaudeOAuthSystemPromptBlocksFormField();
}

function resetClaudeOAuthSystemPromptBlocks(): void {
  claudeOAuthSystemPromptBlocks.value = createDefaultClaudeOAuthSystemPromptBlocks(
    form.claude_oauth_system_prompt,
  );
  syncClaudeOAuthSystemPromptBlocksFormField();
}

useSettingsSection({
  form,
  load(_, accept) {
    if (!accept("claude_oauth_system_prompt_blocks")) return;
    if (!form.claude_oauth_system_prompt_blocks?.trim()) {
      form.claude_oauth_system_prompt_blocks =
        defaultClaudeOAuthSystemPromptBlocks;
    }
    claudeOAuthSystemPromptBlocks.value = parseClaudeOAuthSystemPromptBlocks(
      form.claude_oauth_system_prompt_blocks,
      form.claude_oauth_system_prompt,
    );
    syncClaudeOAuthSystemPromptBlocksFormField();
  },
  payload: () => ({
    enable_claude_oauth_system_prompt_injection:
      form.enable_claude_oauth_system_prompt_injection,
    claude_oauth_system_prompt: form.claude_oauth_system_prompt?.trim()
      ? form.claude_oauth_system_prompt
      : "",
    claude_oauth_system_prompt_blocks: serializeClaudeOAuthSystemPromptBlocksToJSON(claudeOAuthSystemPromptBlocks.value),
  }),
});
</script>
