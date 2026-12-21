<template>
  <!-- Registration Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.registration.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.registration.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <!-- Enable Registration -->
      <div class="flex items-center justify-between">
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.enableRegistration")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{
              t("admin.settings.registration.enableRegistrationHint")
            }}
          </p>
        </div>
        <Toggle v-model="form.registration_enabled" />
      </div>

      <!-- Email Verification -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.emailVerification")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.registration.emailVerificationHint") }}
          </p>
        </div>
        <Toggle data-testid="email-verification-toggle" v-model="form.email_verify_enabled" />
      </div>

      <!-- Email Suffix Whitelist -->
      <div class="border-t border-gray-100 pt-4 dark:border-dark-700">
        <label class="font-medium text-gray-900 dark:text-white">{{
          t("admin.settings.registration.emailSuffixWhitelist")
        }}</label>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{
            t("admin.settings.registration.emailSuffixWhitelistHint")
          }}
        </p>
        <div
          class="mt-3 rounded-lg border border-gray-300 bg-white p-2 dark:border-dark-500 dark:bg-dark-700"
        >
          <div class="flex flex-wrap items-center gap-2">
            <span
              v-for="suffix in registrationEmailSuffixWhitelistTags"
              :key="suffix"
              class="inline-flex items-center gap-1 rounded bg-gray-100 px-2 py-1 text-xs font-mono text-gray-700 dark:bg-dark-600 dark:text-gray-200"
            >
              <span>{{ suffix }}</span>
              <button
                type="button"
                class="rounded-full text-gray-500 hover:bg-gray-200 hover:text-gray-700 dark:text-gray-300 dark:hover:bg-dark-500 dark:hover:text-white"
                @click="
                  removeRegistrationEmailSuffixWhitelistTag(suffix)
                "
              >
                <Icon
                  name="x"
                  size="xs"
                  class="h-3.5 w-3.5"
                  :stroke-width="2"
                />
              </button>
            </span>

            <div
              class="flex min-w-[220px] flex-1 items-center gap-1 rounded border border-transparent px-2 py-1 focus-within:border-primary-300 dark:focus-within:border-primary-700"
            >
              <input
                v-model="registrationEmailSuffixWhitelistDraft"
                type="text"
                class="w-full bg-transparent text-sm font-mono text-gray-900 outline-none placeholder:text-gray-400 dark:text-white dark:placeholder:text-gray-500"
                :placeholder="
                  t(
                    'admin.settings.registration.emailSuffixWhitelistPlaceholder',
                  )
                "
                @input="
                  handleRegistrationEmailSuffixWhitelistDraftInput
                "
                @keydown="
                  handleRegistrationEmailSuffixWhitelistDraftKeydown
                "
                @blur="commitRegistrationEmailSuffixWhitelistDraft"
                @paste="handleRegistrationEmailSuffixWhitelistPaste"
              />
            </div>
          </div>
        </div>
        <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
          {{
            t(
              "admin.settings.registration.emailSuffixWhitelistInputHint",
            )
          }}
        </p>
      </div>

      <!-- Email Domain Quota -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.emailDomainQuota")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.registration.emailDomainQuotaHint") }}
          </p>
        </div>
        <Toggle
          v-model="form.registration_email_domain_quota_enabled"
        />
      </div>

      <!-- Exact Email Blacklist -->
      <RegistrationEmailBlacklistEditor />

      <!-- Promo Code -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.promoCode")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.registration.promoCodeHint") }}
          </p>
        </div>
        <Toggle v-model="form.promo_code_enabled" />
      </div>

      <!-- Invitation Code -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.invitationCode")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.registration.invitationCodeHint") }}
          </p>
        </div>
        <Toggle v-model="form.invitation_code_enabled" />
      </div>
      <!-- Password Reset - Only show when email verification is enabled -->
      <div
        v-if="form.email_verify_enabled"
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.passwordReset")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.registration.passwordResetHint") }}
          </p>
        </div>
        <Toggle v-model="form.password_reset_enabled" />
      </div>
      <!-- Frontend URL - Only show when password reset is enabled -->
      <div
        v-if="form.email_verify_enabled && form.password_reset_enabled"
        class="border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
        >
          {{ t("admin.settings.registration.frontendUrl") }}
        </label>
        <input
          v-model="form.frontend_url"
          type="url"
          class="input"
          :placeholder="
            t('admin.settings.registration.frontendUrlPlaceholder')
          "
        />
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.registration.frontendUrlHint") }}
        </p>
      </div>

      <!-- TOTP 2FA -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.registration.totp")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.registration.totpHint") }}
          </p>
          <!-- Warning when encryption key not configured -->
          <p
            v-if="!form.totp_encryption_key_configured"
            class="mt-2 text-sm text-amber-600 dark:text-amber-400"
          >
            {{ t("admin.settings.registration.totpKeyNotConfigured") }}
          </p>
        </div>
        <Toggle
          v-model="form.totp_enabled"
          data-testid="totp-toggle"
          :disabled="!form.totp_encryption_key_configured"
        />
      </div>

      <!-- Passkey sign-in -->
      <div
        class="border-t border-gray-100 pt-4 dark:border-dark-700"
        data-testid="passkey-settings"
      >
        <div class="flex items-start justify-between gap-4">
          <div>
            <label class="font-medium text-gray-900 dark:text-white">{{
              t("admin.settings.security.passkey")
            }}</label>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.security.passkeyHint") }}
            </p>
          </div>
          <Toggle
            v-model="form.passkey_enabled"
            data-testid="passkey-toggle"
            :disabled="!form.passkey_configured"
          />
        </div>
        <div
          class="mt-3 rounded-lg border px-3 py-2 text-sm"
          :class="
            form.passkey_configured
              ? 'border-green-200 bg-green-50 text-green-800 dark:border-green-900 dark:bg-green-950/40 dark:text-green-300'
              : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-900 dark:bg-amber-950/40 dark:text-amber-300'
          "
          data-testid="passkey-config-status"
        >
          <p class="font-medium">
            {{
              form.passkey_configured
                ? t("admin.settings.security.passkeyConfigured")
                : t("admin.settings.security.passkeyNotConfigured")
            }}
          </p>
          <p class="mt-1 break-all">
            {{ t("admin.settings.security.passkeyRPID") }}:
            {{
              form.passkey_rp_id ||
              t("admin.settings.security.passkeyValueNotConfigured")
            }}
          </p>
          <p class="mt-1 break-all">
            {{ t("admin.settings.security.passkeyOrigins") }}:
            {{
              form.passkey_rp_origins.length > 0
                ? form.passkey_rp_origins.join(", ")
                : t(
                    "admin.settings.security.passkeyValueNotConfigured",
                  )
            }}
          </p>
          <p v-if="!form.passkey_configured" class="mt-2">
            {{ t("admin.settings.security.passkeyDeploymentHint") }}
          </p>
        </div>
      </div>

      <!-- 敏感操作 step-up 2FA -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.security.stepUp")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.security.stepUpHint") }}
          </p>
        </div>
        <Toggle data-testid="step-up-toggle" v-model="form.step_up_enabled" />
      </div>

      <!-- 会话 IP/UA 绑定 -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.security.sessionBinding")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.security.sessionBindingHint") }}
          </p>
        </div>
        <Toggle v-model="form.session_binding_enabled" />
      </div>

      <!-- 审计日志保留天数 -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.security.auditRetention")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.security.auditRetentionHint") }}
          </p>
        </div>
        <input
          v-model.number="form.audit_log_retention_days"
          type="number"
          min="0"
          class="input w-28 text-right"
        />
      </div>
    </div>
  </div>

  <!-- API Key IP ACL Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.apiKeyAcl.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.apiKeyAcl.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between gap-4">
        <div>
          <label class="font-medium text-gray-900 dark:text-white">
            {{ t("admin.settings.apiKeyAcl.trustForwardedIp") }}
          </label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.apiKeyAcl.trustForwardedIpHint") }}
          </p>
        </div>
        <Toggle v-model="form.api_key_acl_trust_forwarded_ip" />
      </div>

      <div
        v-if="form.api_key_acl_trust_forwarded_ip"
        class="border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <label
          for="forwarded-client-ip-headers"
          class="font-medium text-gray-900 dark:text-white"
        >
          {{ t("admin.settings.apiKeyAcl.forwardedClientIpHeaders") }}
        </label>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.apiKeyAcl.forwardedClientIpHeadersHint") }}
        </p>
        <div
          class="mt-3 rounded-lg border border-gray-300 bg-white p-2 dark:border-dark-500 dark:bg-dark-700"
        >
          <div class="flex flex-wrap items-center gap-2">
            <span
              v-for="header in form.forwarded_client_ip_headers"
              :key="header"
              data-testid="forwarded-client-ip-header-tag"
              class="inline-flex items-center gap-1 rounded bg-gray-100 px-2 py-1 text-xs font-mono text-gray-700 dark:bg-dark-600 dark:text-gray-200"
            >
              <span>{{ header }}</span>
              <button
                type="button"
                class="rounded-full text-gray-500 hover:bg-gray-200 hover:text-gray-700 dark:text-gray-300 dark:hover:bg-dark-500 dark:hover:text-white"
                :aria-label="t('admin.settings.apiKeyAcl.removeForwardedClientIpHeader', { header })"
                @click="removeForwardedClientIpHeader(header)"
              >
                <Icon
                  name="x"
                  size="xs"
                  class="h-3.5 w-3.5"
                  :stroke-width="2"
                />
              </button>
            </span>
            <div
              class="flex min-w-[220px] flex-1 items-center gap-1 rounded border border-transparent px-2 py-1 focus-within:border-primary-300 dark:focus-within:border-primary-700"
            >
              <input
                id="forwarded-client-ip-headers"
                v-model="forwardedClientIpHeaderDraft"
                data-testid="forwarded-client-ip-headers-input"
                type="text"
                class="w-full bg-transparent text-sm font-mono text-gray-900 outline-none placeholder:text-gray-400 dark:text-white dark:placeholder:text-gray-500"
                :placeholder="t('admin.settings.apiKeyAcl.forwardedClientIpHeadersPlaceholder')"
                @keydown="handleForwardedClientIpHeaderKeydown"
                @blur="commitForwardedClientIpHeaderDraft"
                @paste="handleForwardedClientIpHeaderPaste"
              />
            </div>
          </div>
        </div>
        <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.apiKeyAcl.forwardedClientIpHeadersRiskHint") }}
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from "vue";
import { isValidHttpUrl, useSettingsPage, useSettingsText } from "../useSettingsPage";
import { useSettingsSection } from "../useSettingsTab";
import {
  isRegistrationEmailSuffixDomainValid,
  normalizeRegistrationEmailSuffixDomain,
  normalizeRegistrationEmailSuffixDomains,
  parseRegistrationEmailSuffixWhitelistInput,
} from "@/utils/registrationEmailPolicy";
import Icon from "@/components/icons/Icon.vue";
import Toggle from "@/components/common/Toggle.vue";
import RegistrationEmailBlacklistEditor from "@/components/admin/settings/RegistrationEmailBlacklistEditor.vue";
import { useAppStore } from "@/stores";

const { t } = useSettingsText();
const appStore = useAppStore();

const { shared } = useSettingsPage();

const form = reactive({
  registration_enabled: true,
  email_verify_enabled: false,
  registration_email_suffix_whitelist: [] as string[],
  registration_email_domain_quota_enabled: false,
  promo_code_enabled: true,
  invitation_code_enabled: false,
  password_reset_enabled: false,
  totp_enabled: false,
  totp_encryption_key_configured: false,
  passkey_enabled: false,
  passkey_configured: false,
  passkey_rp_id: "",
  passkey_rp_origins: [] as string[],
  session_binding_enabled: false,
  step_up_enabled: false,
  audit_log_retention_days: 180,
  frontend_url: "",
  api_key_acl_trust_forwarded_ip: true,
  forwarded_client_ip_headers: [] as string[],
});

const registrationEmailSuffixWhitelistTags = ref<string[]>([]);
const registrationEmailSuffixWhitelistDraft = ref("");
const forwardedClientIpHeaderDraft = ref("");

const registrationEmailSuffixWhitelistSeparatorKeys = new Set([
  " ",
  ",",
  "，",
  "Enter",
  "Tab",
]);

function removeRegistrationEmailSuffixWhitelistTag(suffix: string) {
  registrationEmailSuffixWhitelistTags.value =
    registrationEmailSuffixWhitelistTags.value.filter(
      (item) => item !== suffix,
    );
}

function addRegistrationEmailSuffixWhitelistTag(raw: string) {
  const suffix = normalizeRegistrationEmailSuffixDomain(raw);
  if (
    !isRegistrationEmailSuffixDomainValid(suffix) ||
    registrationEmailSuffixWhitelistTags.value.includes(suffix)
  ) {
    return;
  }
  registrationEmailSuffixWhitelistTags.value = [
    ...registrationEmailSuffixWhitelistTags.value,
    suffix,
  ];
}

function commitRegistrationEmailSuffixWhitelistDraft() {
  if (!registrationEmailSuffixWhitelistDraft.value) {
    return;
  }
  addRegistrationEmailSuffixWhitelistTag(
    registrationEmailSuffixWhitelistDraft.value,
  );
  registrationEmailSuffixWhitelistDraft.value = "";
}

function handleRegistrationEmailSuffixWhitelistDraftInput() {
  registrationEmailSuffixWhitelistDraft.value =
    normalizeRegistrationEmailSuffixDomain(
      registrationEmailSuffixWhitelistDraft.value,
    );
}

function handleRegistrationEmailSuffixWhitelistDraftKeydown(
  event: KeyboardEvent,
) {
  if (event.isComposing) {
    return;
  }

  if (registrationEmailSuffixWhitelistSeparatorKeys.has(event.key)) {
    event.preventDefault();
    commitRegistrationEmailSuffixWhitelistDraft();
    return;
  }

  if (
    event.key === "Backspace" &&
    !registrationEmailSuffixWhitelistDraft.value &&
    registrationEmailSuffixWhitelistTags.value.length > 0
  ) {
    registrationEmailSuffixWhitelistTags.value.pop();
  }
}

function handleRegistrationEmailSuffixWhitelistPaste(event: ClipboardEvent) {
  const text = event.clipboardData?.getData("text") || "";
  if (!text.trim()) {
    return;
  }
  event.preventDefault();
  const tokens = parseRegistrationEmailSuffixWhitelistInput(text);
  for (const token of tokens) {
    addRegistrationEmailSuffixWhitelistTag(token);
  }
}

const forwardedClientIpHeaderSeparatorKeys = new Set([
  " ",
  ",",
  "，",
  "Enter",
  "Tab",
]);
const forwardedClientIpHeaderTokenPattern = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;
const maxForwardedClientIpHeaders = 16;

type ForwardedClientIpHeaderResult = "added" | "duplicate" | "invalid" | "full";

function normalizeForwardedClientIpHeader(raw: string): string {
  const header = raw.trim();
  if (!forwardedClientIpHeaderTokenPattern.test(header)) {
    return "";
  }

  return header
    .toLowerCase()
    .split("-")
    .map((part) => `${part.charAt(0).toUpperCase()}${part.slice(1)}`)
    .join("-");
}

function normalizeForwardedClientIpHeaders(value: unknown): string[] {
  if (!Array.isArray(value)) {
    return [];
  }

  const headers: string[] = [];
  const seen = new Set<string>();
  for (const raw of value) {
    if (typeof raw !== "string") {
      continue;
    }
    const header = normalizeForwardedClientIpHeader(raw);
    const key = header.toLowerCase();
    if (!header || seen.has(key) || headers.length >= maxForwardedClientIpHeaders) {
      continue;
    }
    seen.add(key);
    headers.push(header);
  }
  return headers;
}

function removeForwardedClientIpHeader(header: string) {
  form.forwarded_client_ip_headers = form.forwarded_client_ip_headers.filter(
    (item) => item !== header,
  );
}

function addForwardedClientIpHeader(raw: string): ForwardedClientIpHeaderResult {
  const header = normalizeForwardedClientIpHeader(raw);
  if (!header) {
    return "invalid";
  }
  if (
    form.forwarded_client_ip_headers.some(
      (item) => item.toLowerCase() === header.toLowerCase(),
    )
  ) {
    return "duplicate";
  }
  if (form.forwarded_client_ip_headers.length >= maxForwardedClientIpHeaders) {
    return "full";
  }
  form.forwarded_client_ip_headers = [
    ...form.forwarded_client_ip_headers,
    header,
  ];
  return "added";
}

function showForwardedClientIpHeaderError(result: ForwardedClientIpHeaderResult) {
  if (result === "invalid") {
    appStore.showError(t("admin.settings.apiKeyAcl.forwardedClientIpHeaderInvalid"));
  } else if (result === "full") {
    appStore.showError(
      t("admin.settings.apiKeyAcl.forwardedClientIpHeadersLimit", {
        max: maxForwardedClientIpHeaders,
      }),
    );
  }
}

function commitForwardedClientIpHeaderDraft() {
  const draft = forwardedClientIpHeaderDraft.value;
  if (!draft) {
    return;
  }
  const result = addForwardedClientIpHeader(draft);
  showForwardedClientIpHeaderError(result);
  forwardedClientIpHeaderDraft.value = "";
}

function handleForwardedClientIpHeaderKeydown(event: KeyboardEvent) {
  if (event.isComposing) {
    return;
  }
  if (forwardedClientIpHeaderSeparatorKeys.has(event.key)) {
    event.preventDefault();
    commitForwardedClientIpHeaderDraft();
    return;
  }
  if (
    event.key === "Backspace" &&
    !forwardedClientIpHeaderDraft.value &&
    form.forwarded_client_ip_headers.length > 0
  ) {
    form.forwarded_client_ip_headers.pop();
  }
}

function handleForwardedClientIpHeaderPaste(event: ClipboardEvent) {
  const text = event.clipboardData?.getData("text") || "";
  if (!text.trim()) {
    return;
  }
  event.preventDefault();

  let error: ForwardedClientIpHeaderResult | undefined;
  for (const token of text.split(/[,，;\r\n]+/)) {
    if (!token.trim()) {
      continue;
    }
    const result = addForwardedClientIpHeader(token);
    if (result === "invalid" || result === "full") {
      error = result;
    }
  }
  if (error) {
    showForwardedClientIpHeaderError(error);
  }
}

useSettingsSection({
  form,
  hasDraft: (key) =>
    (key === "registration_email_suffix_whitelist" && !!registrationEmailSuffixWhitelistDraft.value)
    || (key === "forwarded_client_ip_headers" && !!forwardedClientIpHeaderDraft.value),
  load(settings, accept) {
    if (accept("registration_email_suffix_whitelist")) {
      registrationEmailSuffixWhitelistTags.value = normalizeRegistrationEmailSuffixDomains(
        settings.registration_email_suffix_whitelist,
      );
      registrationEmailSuffixWhitelistDraft.value = "";
    }
    if (accept("forwarded_client_ip_headers")) {
      form.forwarded_client_ip_headers = normalizeForwardedClientIpHeaders(settings.forwarded_client_ip_headers);
      forwardedClientIpHeaderDraft.value = "";
    }
  },
  validate(edited) {
    form.forwarded_client_ip_headers = normalizeForwardedClientIpHeaders(
      form.forwarded_client_ip_headers,
    );
    if (edited.has("frontend_url") && !isValidHttpUrl(form.frontend_url)) form.frontend_url = "";
    return true;
  },
  payload: () => ({
    registration_enabled: form.registration_enabled,
    email_verify_enabled: form.email_verify_enabled,
    registration_email_suffix_whitelist:
      registrationEmailSuffixWhitelistTags.value.map((suffix) =>
        suffix.startsWith("*.") ? suffix : `@${suffix}`,
      ),
    registration_email_domain_quota_enabled:
      form.registration_email_domain_quota_enabled,
    promo_code_enabled: form.promo_code_enabled,
    invitation_code_enabled: form.invitation_code_enabled,
    password_reset_enabled: form.password_reset_enabled,
    totp_enabled: form.totp_enabled,
    passkey_enabled: form.passkey_enabled,
    session_binding_enabled: form.session_binding_enabled,
    step_up_enabled: form.step_up_enabled,
    // 清空数字框时 v-model.number 会得到空串，后端 int 字段解析空串会 400 拒绝整次保存；
    // 空/非法值回退默认 180（与后端 parseAuditLogRetentionDays("") 语义一致，0 仍表示永久保留）。
    audit_log_retention_days: Number.isFinite(form.audit_log_retention_days)
      ? form.audit_log_retention_days
      : 180,
    frontend_url: form.frontend_url,
    api_key_acl_trust_forwarded_ip: form.api_key_acl_trust_forwarded_ip,
    forwarded_client_ip_headers: form.forwarded_client_ip_headers,
  }),
});

watch(() => form.email_verify_enabled, (enabled) => { shared.email_verify_enabled = enabled; });
</script>
