<template>
  <!-- LinuxDo Connect OAuth 登录 -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.linuxdo.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.linuxdo.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.linuxdo.enable")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.linuxdo.enableHint") }}
          </p>
        </div>
        <Toggle v-model="form.linuxdo_connect_enabled" />
      </div>

      <div
        v-if="form.linuxdo_connect_enabled"
        class="border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div class="grid grid-cols-1 gap-6">
          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.linuxdo.clientId") }}
            </label>
            <input
              v-model="form.linuxdo_connect_client_id"
              type="text"
              class="input font-mono text-sm"
              :placeholder="
                t('admin.settings.linuxdo.clientIdPlaceholder')
              "
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.linuxdo.clientIdHint") }}
            </p>
          </div>

          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.linuxdo.clientSecret") }}
            </label>
            <input
              v-model="form.linuxdo_connect_client_secret"
              type="password"
              class="input font-mono text-sm"
              :placeholder="
                form.linuxdo_connect_client_secret_configured
                  ? t(
                      'admin.settings.linuxdo.clientSecretConfiguredPlaceholder',
                    )
                  : t('admin.settings.linuxdo.clientSecretPlaceholder')
              "
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{
                form.linuxdo_connect_client_secret_configured
                  ? t(
                      "admin.settings.linuxdo.clientSecretConfiguredHint",
                    )
                  : t("admin.settings.linuxdo.clientSecretHint")
              }}
            </p>
          </div>

          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.linuxdo.redirectUrl") }}
            </label>
            <input
              v-model="form.linuxdo_connect_redirect_url"
              type="url"
              class="input font-mono text-sm"
              :placeholder="
                t('admin.settings.linuxdo.redirectUrlPlaceholder')
              "
            />
            <div
              class="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-3"
            >
              <button
                type="button"
                class="btn btn-secondary btn-sm w-fit"
                @click="setAndCopyLinuxdoRedirectUrl"
              >
                {{ t("admin.settings.linuxdo.quickSetCopy") }}
              </button>
              <code
                v-if="linuxdoRedirectUrlSuggestion"
                class="select-all break-all rounded bg-gray-50 px-2 py-1 font-mono text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300"
              >
                {{ linuxdoRedirectUrlSuggestion }}
              </code>
            </div>
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.linuxdo.redirectUrlHint") }}
            </p>
          </div>
        </div>
      </div>
    </div>
  </div>

  <!-- GitHub / Google 邮箱快捷登录 -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ localText("邮箱快捷登录", "Email OAuth Sign-in") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{
          localText(
            "开启 GitHub 或 Google 邮箱授权登录后，系统会读取已验证邮箱，存在则直接登录，不存在则自动注册。",
            "After GitHub or Google email OAuth is enabled, the system reads a verified email, signs in matching users, and auto-registers missing users.",
          )
        }}
      </p>
    </div>
    <div class="space-y-6 p-6">
      <div class="grid grid-cols-1 gap-6 xl:grid-cols-2">
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <div class="flex items-start justify-between gap-4">
            <div>
              <h3 class="font-medium text-gray-900 dark:text-white">
                GitHub
              </h3>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{
                  localText(
                    "GitHub OAuth App 需要 read:user user:email 权限，回调地址填写下方后端地址。",
                    "GitHub OAuth App needs read:user user:email scopes. Use the backend callback URL below.",
                  )
                }}
              </p>
            </div>
            <Toggle v-model="form.github_oauth_enabled" />
          </div>

          <div v-if="form.github_oauth_enabled" class="mt-4 space-y-4">
            <div class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
              <template v-if="isZhLocale">
                开通引导：GitHub Settings → Developer settings →
                <a
                  data-testid="github-oauth-apps-guide-link"
                  href="https://github.com/settings/developers"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-primary-600 hover:underline dark:text-primary-400"
                >OAuth Apps</a>
                → New OAuth App；Homepage URL 填站点域名，Authorization callback URL 填下面的后端回调地址。
              </template>
              <template v-else>
                Setup guide: GitHub Settings → Developer settings →
                <a
                  data-testid="github-oauth-apps-guide-link"
                  href="https://github.com/settings/developers"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-primary-600 hover:underline dark:text-primary-400"
                >OAuth Apps</a>
                → New OAuth App. Use your site origin as Homepage URL and the backend callback URL below as Authorization callback URL.
              </template>
            </div>

            <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
              <div>
                <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">Client ID</label>
                <input
                  v-model="form.github_oauth_client_id"
                  type="text"
                  class="input font-mono text-sm"
                  placeholder="GitHub OAuth Client ID"
                />
              </div>
              <div>
                <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">Client Secret</label>
                <input
                  v-model="form.github_oauth_client_secret"
                  type="password"
                  class="input font-mono text-sm"
                  :placeholder="
                    form.github_oauth_client_secret_configured
                      ? localText('密钥已配置，留空以保留当前值。', 'Secret configured. Leave empty to keep the current value.')
                      : 'GitHub OAuth Client Secret'
                  "
                />
              </div>
            </div>

            <div>
              <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ localText("后端回调地址", "Backend Callback URL") }}
              </label>
              <input
                v-model="form.github_oauth_redirect_url"
                type="url"
                class="input font-mono text-sm"
                placeholder="https://your-domain.com/api/v1/auth/oauth/github/callback"
              />
              <div class="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-3">
                <button
                  type="button"
                  class="btn btn-secondary btn-sm w-fit"
                  @click="setAndCopyEmailOAuthRedirectUrl('github')"
                >
                  {{ localText("生成并复制", "Generate and copy") }}
                </button>
                <code
                  v-if="githubOAuthRedirectUrlSuggestion"
                  class="select-all break-all rounded bg-gray-50 px-2 py-1 font-mono text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300"
                >
                  {{ githubOAuthRedirectUrlSuggestion }}
                </code>
              </div>
            </div>

            <div>
              <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ localText("前端回跳地址", "Frontend Callback URL") }}
              </label>
              <input
                v-model="form.github_oauth_frontend_redirect_url"
                type="text"
                class="input font-mono text-sm"
                placeholder="/auth/oauth/callback"
              />
            </div>
          </div>
        </div>

        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <div class="flex items-start justify-between gap-4">
            <div>
              <h3 class="font-medium text-gray-900 dark:text-white">
                Google
              </h3>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{
                  localText(
                    "Google OAuth 客户端需要 openid email profile 范围，并在凭据里登记后端回调地址。",
                    "Google OAuth client needs openid email profile scopes and the backend callback URL registered in credentials.",
                  )
                }}
              </p>
            </div>
            <Toggle v-model="form.google_oauth_enabled" />
          </div>

          <div v-if="form.google_oauth_enabled" class="mt-4 space-y-4">
            <div class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
              {{
                localText(
                  "开通引导：Google Cloud Console → APIs & Services → OAuth consent screen 完成同意屏幕；Credentials → Create Credentials → OAuth client ID，类型选择 Web application，并把下面地址加入 Authorized redirect URIs。",
                  "Setup guide: Google Cloud Console → APIs & Services → OAuth consent screen, then Credentials → Create Credentials → OAuth client ID, choose Web application, and add the URL below to Authorized redirect URIs.",
                )
              }}
            </div>

            <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
              <div>
                <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">Client ID</label>
                <input
                  v-model="form.google_oauth_client_id"
                  type="text"
                  class="input font-mono text-sm"
                  placeholder="Google OAuth Client ID"
                />
              </div>
              <div>
                <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">Client Secret</label>
                <input
                  v-model="form.google_oauth_client_secret"
                  type="password"
                  class="input font-mono text-sm"
                  :placeholder="
                    form.google_oauth_client_secret_configured
                      ? localText('密钥已配置，留空以保留当前值。', 'Secret configured. Leave empty to keep the current value.')
                      : 'Google OAuth Client Secret'
                  "
                />
              </div>
            </div>

            <div>
              <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ localText("后端回调地址", "Backend Callback URL") }}
              </label>
              <input
                v-model="form.google_oauth_redirect_url"
                type="url"
                class="input font-mono text-sm"
                placeholder="https://your-domain.com/api/v1/auth/oauth/google/callback"
              />
              <div class="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-3">
                <button
                  type="button"
                  class="btn btn-secondary btn-sm w-fit"
                  @click="setAndCopyEmailOAuthRedirectUrl('google')"
                >
                  {{ localText("生成并复制", "Generate and copy") }}
                </button>
                <code
                  v-if="googleOAuthRedirectUrlSuggestion"
                  class="select-all break-all rounded bg-gray-50 px-2 py-1 font-mono text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300"
                >
                  {{ googleOAuthRedirectUrlSuggestion }}
                </code>
              </div>
            </div>

            <div>
              <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ localText("前端回跳地址", "Frontend Callback URL") }}
              </label>
              <input
                v-model="form.google_oauth_frontend_redirect_url"
                type="text"
                class="input font-mono text-sm"
                placeholder="/auth/oauth/callback"
              />
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useClipboard } from "@/composables/useClipboard";
import { computed, reactive } from "vue";
import { useSettingsSection } from "../useSettingsTab";
import Toggle from "@/components/common/Toggle.vue";
import { useCallbackUrl } from "./useCallbackUrl";
import { useSettingsText } from "../useSettingsPage";

const { t, localText, isZhLocale } = useSettingsText();
const { copyToClipboard } = useClipboard();

const buildApiCallbackUrl = useCallbackUrl();

const form = reactive({
  // LinuxDo Connect OAuth 登录
  linuxdo_connect_enabled: false,
  linuxdo_connect_client_id: "",
  linuxdo_connect_client_secret: "",
  linuxdo_connect_client_secret_configured: false,
  linuxdo_connect_redirect_url: "",
  // GitHub / Google 邮箱快捷登录
  github_oauth_enabled: false,
  github_oauth_client_id: "",
  github_oauth_client_secret: "",
  github_oauth_client_secret_configured: false,
  github_oauth_redirect_url: "",
  github_oauth_frontend_redirect_url: "/auth/oauth/callback",
  google_oauth_enabled: false,
  google_oauth_client_id: "",
  google_oauth_client_secret: "",
  google_oauth_client_secret_configured: false,
  google_oauth_redirect_url: "",
  google_oauth_frontend_redirect_url: "/auth/oauth/callback",
});

// LinuxDo OAuth redirect URL suggestion
const linuxdoRedirectUrlSuggestion = computed(() => {
  return buildApiCallbackUrl("/auth/oauth/linuxdo/callback");
});

async function setAndCopyLinuxdoRedirectUrl() {
  const url = linuxdoRedirectUrlSuggestion.value;
  if (!url) return;

  form.linuxdo_connect_redirect_url = url;
  await copyToClipboard(
    url,
    t("admin.settings.linuxdo.redirectUrlSetAndCopied"),
  );
}

type EmailOAuthProvider = "github" | "google";

const githubOAuthRedirectUrlSuggestion = computed(() => {
  return buildApiCallbackUrl("/auth/oauth/github/callback");
});

const googleOAuthRedirectUrlSuggestion = computed(() => {
  return buildApiCallbackUrl("/auth/oauth/google/callback");
});

async function setAndCopyEmailOAuthRedirectUrl(provider: EmailOAuthProvider) {
  const url =
    provider === "github"
      ? githubOAuthRedirectUrlSuggestion.value
      : googleOAuthRedirectUrlSuggestion.value;
  if (!url) return;

  if (provider === "github") {
    form.github_oauth_redirect_url = url;
  } else {
    form.google_oauth_redirect_url = url;
  }
  await copyToClipboard(
    url,
    localText("回调地址已写入并复制。", "Callback URL set and copied."),
  );
}

useSettingsSection({
  form,
  // The enabled provider is validated with its client ID and redirects.
  include: (key, changed, loaded) => {
    if (!loaded) return false;
    const prefix = key.split("_")[0] + "_";
    return [...changed].some((field) => field.startsWith(prefix));
  },
  load(_, accept) {
    if (accept("linuxdo_connect_client_secret")) form.linuxdo_connect_client_secret = "";
    if (accept("github_oauth_client_secret")) form.github_oauth_client_secret = "";
    if (accept("google_oauth_client_secret")) form.google_oauth_client_secret = "";
  },
  payload: () => ({
    linuxdo_connect_enabled: form.linuxdo_connect_enabled,
    linuxdo_connect_client_id: form.linuxdo_connect_client_id,
    linuxdo_connect_client_secret:
      form.linuxdo_connect_client_secret || undefined,
    linuxdo_connect_redirect_url: form.linuxdo_connect_redirect_url,
    github_oauth_enabled: form.github_oauth_enabled,
    github_oauth_client_id: form.github_oauth_client_id,
    github_oauth_client_secret:
      form.github_oauth_client_secret || undefined,
    github_oauth_redirect_url: form.github_oauth_redirect_url,
    github_oauth_frontend_redirect_url:
      form.github_oauth_frontend_redirect_url,
    google_oauth_enabled: form.google_oauth_enabled,
    google_oauth_client_id: form.google_oauth_client_id,
    google_oauth_client_secret:
      form.google_oauth_client_secret || undefined,
    google_oauth_redirect_url: form.google_oauth_redirect_url,
    google_oauth_frontend_redirect_url:
      form.google_oauth_frontend_redirect_url,
  }),
});
</script>
