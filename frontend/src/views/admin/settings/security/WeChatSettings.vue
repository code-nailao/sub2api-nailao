<template>
  <!-- WeChat Connect OAuth 登录 -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.wechatConnect.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.wechatConnect.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.wechatConnect.enabledLabel")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.wechatConnect.enabledHint") }}
          </p>
        </div>
        <Toggle
          v-model="form.wechat_connect_enabled"
          data-testid="wechat-connect-enabled"
        />
      </div>

      <div
        v-if="form.wechat_connect_enabled"
        class="space-y-6 border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div class="space-y-4">
          <div
            class="rounded-lg border border-gray-200 p-4 dark:border-dark-700"
          >
            <div class="flex items-start justify-between gap-4">
              <div>
                <h3 class="font-medium text-gray-900 dark:text-white">
                  {{ localText("PC 应用", "PC App") }}
                </h3>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                  {{
                    localText(
                      "桌面浏览器通过微信开放平台扫码登录。可与公众号或移动应用同时存在。",
                      "Desktop browsers sign in through WeChat Open Platform QR login. This can coexist with Official Account or Mobile App.",
                    )
                  }}
                </p>
              </div>
              <Toggle
                :model-value="form.wechat_connect_open_enabled"
                data-testid="wechat-connect-open-enabled"
                @update:model-value="handleWeChatOpenEnabledChange"
              />
            </div>
            <div
              v-if="form.wechat_connect_open_enabled"
              class="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-2"
            >
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ localText("PC AppID", "PC App ID") }}
                </label>
                <input
                  v-model="form.wechat_connect_open_app_id"
                  data-testid="wechat-connect-open-app-id"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="
                    localText(
                      '微信开放平台 PC 应用 AppID',
                      'WeChat Open Platform PC App ID',
                    )
                  "
                />
              </div>
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ localText("PC AppSecret", "PC App Secret") }}
                </label>
                <input
                  v-model="form.wechat_connect_open_app_secret"
                  data-testid="wechat-connect-open-app-secret"
                  type="password"
                  class="input font-mono text-sm"
                  :placeholder="
                    form.wechat_connect_open_app_secret_configured
                      ? localText(
                          '密钥已配置，留空以保留当前值。',
                          'Secret configured. Leave empty to keep the current value.',
                        )
                      : localText(
                          '微信开放平台 PC 应用 AppSecret',
                          'WeChat Open Platform PC App Secret',
                        )
                  "
                />
              </div>
            </div>
          </div>

          <div
            class="rounded-lg border border-gray-200 p-4 dark:border-dark-700"
          >
            <div class="flex items-start justify-between gap-4">
              <div>
                <h3 class="font-medium text-gray-900 dark:text-white">
                  {{ localText("公众号", "Official Account") }}
                </h3>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                  {{
                    localText(
                      "仅在微信内浏览器可用；非微信环境下会显示不可用。",
                      "Only available inside the WeChat browser. It is shown as unavailable outside WeChat.",
                    )
                  }}
                </p>
              </div>
              <Toggle
                :model-value="form.wechat_connect_mp_enabled"
                data-testid="wechat-connect-mp-enabled"
                @update:model-value="handleWeChatMPEnabledChange"
              />
            </div>
            <div
              v-if="form.wechat_connect_mp_enabled"
              class="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-2"
            >
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ localText("公众号 AppID", "Official Account App ID") }}
                </label>
                <input
                  v-model="form.wechat_connect_mp_app_id"
                  data-testid="wechat-connect-mp-app-id"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="
                    localText(
                      '公众号 AppID',
                      'Official Account App ID',
                    )
                  "
                />
              </div>
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{
                    localText(
                      "公众号 AppSecret",
                      "Official Account App Secret",
                    )
                  }}
                </label>
                <input
                  v-model="form.wechat_connect_mp_app_secret"
                  data-testid="wechat-connect-mp-app-secret"
                  type="password"
                  class="input font-mono text-sm"
                  :placeholder="
                    form.wechat_connect_mp_app_secret_configured
                      ? localText(
                          '密钥已配置，留空以保留当前值。',
                          'Secret configured. Leave empty to keep the current value.',
                        )
                      : localText(
                          '公众号 AppSecret',
                          'Official Account App Secret',
                        )
                  "
                />
              </div>
            </div>
          </div>

          <div
            class="rounded-lg border border-gray-200 p-4 dark:border-dark-700"
          >
            <div class="flex items-start justify-between gap-4">
              <div>
                <h3 class="font-medium text-gray-900 dark:text-white">
                  {{ localText("移动应用", "Mobile App") }}
                </h3>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                  {{
                    localText(
                      "原生移动端通过微信 SDK 唤起授权，网页端不会直接发起该流程。",
                      "Native mobile clients start authorization through the WeChat SDK. The web UI does not launch this flow directly.",
                    )
                  }}
                </p>
              </div>
              <Toggle
                :model-value="form.wechat_connect_mobile_enabled"
                data-testid="wechat-connect-mobile-enabled"
                @update:model-value="handleWeChatMobileEnabledChange"
              />
            </div>
            <div
              v-if="form.wechat_connect_mobile_enabled"
              class="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-2"
            >
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ localText("移动应用 AppID", "Mobile App ID") }}
                </label>
                <input
                  v-model="form.wechat_connect_mobile_app_id"
                  data-testid="wechat-connect-mobile-app-id"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="
                    localText(
                      '移动应用 AppID',
                      'Mobile App ID',
                    )
                  "
                />
              </div>
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ localText("移动应用 AppSecret", "Mobile App Secret") }}
                </label>
                <input
                  v-model="form.wechat_connect_mobile_app_secret"
                  data-testid="wechat-connect-mobile-app-secret"
                  type="password"
                  class="input font-mono text-sm"
                  :placeholder="
                    form.wechat_connect_mobile_app_secret_configured
                      ? localText(
                          '密钥已配置，留空以保留当前值。',
                          'Secret configured. Leave empty to keep the current value.',
                        )
                      : localText(
                          '移动应用 AppSecret',
                          'Mobile App Secret',
                        )
                  "
                />
              </div>
            </div>
          </div>
        </div>

        <div
          v-if="
            form.wechat_connect_open_enabled &&
            (form.wechat_connect_mp_enabled ||
              form.wechat_connect_mobile_enabled)
          "
          class="rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-700 dark:border-amber-900/40 dark:bg-amber-900/10 dark:text-amber-300"
        >
          {{
            localText(
              "如果同时启用 PC 应用和公众号/移动应用，这些应用需要挂在同一个微信开放平台主体下，否则 UnionID 无法稳定归并账号。",
              "When PC App is enabled together with Official Account or Mobile App, they should belong to the same WeChat Open Platform account so UnionID can merge identities reliably.",
            )
          }}
        </div>

        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{
                localText(
                  "浏览器回调地址",
                  "Browser Redirect URL",
                )
              }}
            </label>
            <input
              data-testid="wechat-connect-redirect-url"
              v-model="form.wechat_connect_redirect_url"
              type="url"
              class="input font-mono text-sm"
              :placeholder="t('admin.settings.wechatConnect.redirectUrlPlaceholder')"
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{
                localText(
                  "用于 PC 应用和公众号的网页回调。移动应用走原生 SDK 时不直接使用这个浏览器回调。",
                  "Used by PC App and Official Account browser callbacks. Native mobile SDK flows do not start from this browser callback directly.",
                )
              }}
            </p>
            <div
              class="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-3"
            >
              <button
                type="button"
                class="btn btn-secondary btn-sm w-fit"
                @click="setAndCopyWeChatRedirectUrl"
              >
                {{ t("admin.settings.wechatConnect.generateAndCopy") }}
              </button>
              <code
                v-if="wechatRedirectUrlSuggestion"
                class="select-all break-all rounded bg-gray-50 px-2 py-1 font-mono text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300"
              >
                {{ wechatRedirectUrlSuggestion }}
              </code>
            </div>
          </div>
        </div>

        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.wechatConnect.frontendRedirectUrlLabel") }}
          </label>
          <input
            data-testid="wechat-connect-frontend-redirect-url"
            v-model="form.wechat_connect_frontend_redirect_url"
            type="text"
            class="input font-mono text-sm"
            :placeholder="t('admin.settings.wechatConnect.frontendRedirectUrlPlaceholder')"
          />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.wechatConnect.frontendRedirectUrlHint") }}
          </p>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useClipboard } from "@/composables/useClipboard";
import { computed, reactive } from "vue";
import { useSettingsSection } from "../useSettingsTab";
import {
  defaultWeChatConnectScopesForMode,
  deriveWeChatConnectStoredMode,
  resolveWeChatConnectModeCapabilities,
  type WeChatConnectMode,
} from "@/api/admin/settings";
import Toggle from "@/components/common/Toggle.vue";
import { useCallbackUrl } from "./useCallbackUrl";
import { useSettingsText } from "../useSettingsPage";
import { useAppStore } from "@/stores";

const { t, localText } = useSettingsText();
const appStore = useAppStore();
const { copyToClipboard } = useClipboard();

const buildApiCallbackUrl = useCallbackUrl();

const form = reactive({
  wechat_connect_enabled: false,
  wechat_connect_app_id: "",
  wechat_connect_app_secret: "",
  wechat_connect_app_secret_configured: false,
  wechat_connect_open_app_id: "",
  wechat_connect_open_app_secret: "",
  wechat_connect_open_app_secret_configured: false,
  wechat_connect_mp_app_id: "",
  wechat_connect_mp_app_secret: "",
  wechat_connect_mp_app_secret_configured: false,
  wechat_connect_mobile_app_id: "",
  wechat_connect_mobile_app_secret: "",
  wechat_connect_mobile_app_secret_configured: false,
  wechat_connect_open_enabled: false,
  wechat_connect_mp_enabled: false,
  wechat_connect_mobile_enabled: false,
  wechat_connect_mode: "open" as WeChatConnectMode,
  wechat_connect_scopes: "snsapi_login",
  wechat_connect_redirect_url: "",
  wechat_connect_frontend_redirect_url: "/auth/wechat/callback",
});

const wechatRedirectUrlSuggestion = computed(() => {
  return buildApiCallbackUrl("/auth/oauth/wechat/callback");
});

function syncWeChatConnectMode(preferredMode?: WeChatConnectMode) {
  if (form.wechat_connect_mp_enabled && form.wechat_connect_mobile_enabled) {
    if (preferredMode === "mobile") {
      form.wechat_connect_mp_enabled = false;
    } else {
      form.wechat_connect_mobile_enabled = false;
    }
  }

  const capabilities = resolveWeChatConnectModeCapabilities(
    form.wechat_connect_open_enabled,
    form.wechat_connect_mp_enabled,
    form.wechat_connect_mobile_enabled,
    form.wechat_connect_mode,
  );
  form.wechat_connect_open_enabled = capabilities.openEnabled;
  form.wechat_connect_mp_enabled = capabilities.mpEnabled;
  form.wechat_connect_mobile_enabled = capabilities.mobileEnabled;
  form.wechat_connect_mode = deriveWeChatConnectStoredMode(
    capabilities.openEnabled,
    capabilities.mpEnabled,
    capabilities.mobileEnabled,
    form.wechat_connect_mode,
  );
  form.wechat_connect_scopes = defaultWeChatConnectScopesForMode(
    form.wechat_connect_mode,
  );
}

function handleWeChatOpenEnabledChange(value: boolean) {
  form.wechat_connect_open_enabled = value;
  syncWeChatConnectMode(value ? "open" : undefined);
}

function handleWeChatMPEnabledChange(value: boolean) {
  form.wechat_connect_mp_enabled = value;
  if (value) {
    form.wechat_connect_mobile_enabled = false;
  }
  syncWeChatConnectMode(value ? "mp" : undefined);
}

function handleWeChatMobileEnabledChange(value: boolean) {
  form.wechat_connect_mobile_enabled = value;
  if (value) {
    form.wechat_connect_mp_enabled = false;
  }
  syncWeChatConnectMode(value ? "mobile" : undefined);
}

async function setAndCopyWeChatRedirectUrl() {
  const url = wechatRedirectUrlSuggestion.value;
  if (!url) return;

  form.wechat_connect_redirect_url = url;
  await copyToClipboard(
    url,
    t("admin.settings.wechatConnect.redirectUrlSetAndCopied"),
  );
}

useSettingsSection({
  form,
  // Legacy installations share one app ID across enabled clients.
  include: () => form.wechat_connect_enabled,
  load(settings, accept) {
    if (accept("wechat_connect_app_secret")) form.wechat_connect_app_secret = "";
    if (accept("wechat_connect_open_app_secret")) form.wechat_connect_open_app_secret = "";
    if (accept("wechat_connect_mp_app_secret")) form.wechat_connect_mp_app_secret = "";
    if (accept("wechat_connect_mobile_app_secret")) form.wechat_connect_mobile_app_secret = "";
    const wechatCapabilities = resolveWeChatConnectModeCapabilities(
      accept("wechat_connect_open_enabled") ? settings.wechat_connect_open_enabled : form.wechat_connect_open_enabled,
      accept("wechat_connect_mp_enabled") ? settings.wechat_connect_mp_enabled : form.wechat_connect_mp_enabled,
      accept("wechat_connect_mobile_enabled") ? settings.wechat_connect_mobile_enabled : form.wechat_connect_mobile_enabled,
      form.wechat_connect_mode,
    );
    form.wechat_connect_open_enabled = wechatCapabilities.openEnabled;
    form.wechat_connect_mp_enabled = wechatCapabilities.mpEnabled;
    form.wechat_connect_mobile_enabled = wechatCapabilities.mobileEnabled;
    form.wechat_connect_mode = deriveWeChatConnectStoredMode(
      wechatCapabilities.openEnabled,
      wechatCapabilities.mpEnabled,
      wechatCapabilities.mobileEnabled,
      form.wechat_connect_mode,
    );
    const legacyWeChatAppID = String(settings.wechat_connect_app_id || "").trim();
    const legacyWeChatSecretConfigured = Boolean(
      settings.wechat_connect_app_secret_configured,
    );
    if (accept("wechat_connect_open_app_id") && !form.wechat_connect_open_app_id && wechatCapabilities.openEnabled) {
      form.wechat_connect_open_app_id = legacyWeChatAppID;
    }
    if (accept("wechat_connect_mp_app_id") && !form.wechat_connect_mp_app_id && wechatCapabilities.mpEnabled) {
      form.wechat_connect_mp_app_id = legacyWeChatAppID;
    }
    if (accept("wechat_connect_mobile_app_id") && !form.wechat_connect_mobile_app_id && wechatCapabilities.mobileEnabled) {
      form.wechat_connect_mobile_app_id = legacyWeChatAppID;
    }
    if (
      !form.wechat_connect_open_app_secret_configured &&
      wechatCapabilities.openEnabled
    ) {
      form.wechat_connect_open_app_secret_configured =
        legacyWeChatSecretConfigured;
    }
    if (
      !form.wechat_connect_mp_app_secret_configured &&
      wechatCapabilities.mpEnabled
    ) {
      form.wechat_connect_mp_app_secret_configured = legacyWeChatSecretConfigured;
    }
    if (
      !form.wechat_connect_mobile_app_secret_configured &&
      wechatCapabilities.mobileEnabled
    ) {
      form.wechat_connect_mobile_app_secret_configured =
        legacyWeChatSecretConfigured;
    }
    form.wechat_connect_scopes = defaultWeChatConnectScopesForMode(
      form.wechat_connect_mode,
    );
  },
  validate() {
    if (form.wechat_connect_mp_enabled && form.wechat_connect_mobile_enabled) {
      appStore.showError(
        localText(
          "公众号和移动应用不能同时启用。",
          "Official Account and Mobile App cannot be enabled at the same time.",
        ),
      );
      return false;
    }
    syncWeChatConnectMode();
    return true;
  },
  payload() {
    const wechatStoredMode = deriveWeChatConnectStoredMode(
      form.wechat_connect_open_enabled,
      form.wechat_connect_mp_enabled,
      form.wechat_connect_mobile_enabled,
      form.wechat_connect_mode,
    );
    return {
      wechat_connect_enabled: form.wechat_connect_enabled,
      wechat_connect_app_id:
        form.wechat_connect_open_app_id ||
        form.wechat_connect_mp_app_id ||
        form.wechat_connect_mobile_app_id ||
        form.wechat_connect_app_id,
      wechat_connect_app_secret: form.wechat_connect_app_secret || undefined,
      wechat_connect_open_app_id: form.wechat_connect_open_app_id,
      wechat_connect_open_app_secret:
        form.wechat_connect_open_app_secret || undefined,
      wechat_connect_mp_app_id: form.wechat_connect_mp_app_id,
      wechat_connect_mp_app_secret:
        form.wechat_connect_mp_app_secret || undefined,
      wechat_connect_mobile_app_id: form.wechat_connect_mobile_app_id,
      wechat_connect_mobile_app_secret:
        form.wechat_connect_mobile_app_secret || undefined,
      wechat_connect_open_enabled: form.wechat_connect_open_enabled,
      wechat_connect_mp_enabled: form.wechat_connect_mp_enabled,
      wechat_connect_mobile_enabled: form.wechat_connect_mobile_enabled,
      wechat_connect_mode: wechatStoredMode,
      wechat_connect_scopes:
        defaultWeChatConnectScopesForMode(wechatStoredMode),
      wechat_connect_redirect_url: form.wechat_connect_redirect_url,
      wechat_connect_frontend_redirect_url:
        form.wechat_connect_frontend_redirect_url,
    };
  },
});
</script>
