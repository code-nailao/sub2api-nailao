<template>
  <!-- Email disabled hint - show when email_verify_enabled is off -->
  <div v-if="!shared.email_verify_enabled" class="card">
    <div class="p-6">
      <div class="flex items-start gap-3">
        <Icon
          name="mail"
          size="md"
          class="mt-0.5 flex-shrink-0 text-gray-400 dark:text-gray-500"
        />
        <div>
          <h3 class="font-medium text-gray-900 dark:text-white">
            {{ t("admin.settings.emailTabDisabledTitle") }}
          </h3>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.emailTabDisabledHint") }}
          </p>
        </div>
      </div>
    </div>
  </div>

  <!-- SMTP Settings - Only show when email verification is enabled -->
  <div v-if="shared.email_verify_enabled" class="card">
    <div
      class="flex items-center justify-between border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <div>
        <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
          {{ t("admin.settings.smtp.title") }}
        </h2>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.smtp.description") }}
        </p>
      </div>
      <button
        type="button"
        @click="testSmtpConnection"
        :disabled="testingSmtp"
        class="btn btn-secondary btn-sm"
      >
        <svg
          v-if="testingSmtp"
          class="h-4 w-4 animate-spin"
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
          testingSmtp
            ? t("admin.settings.smtp.testing")
            : t("admin.settings.smtp.testConnection")
        }}
      </button>
    </div>
    <div class="space-y-6 p-6">
      <div class="grid grid-cols-1 gap-6 md:grid-cols-2">
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.smtp.host") }}
          </label>
          <input
            v-model="form.smtp_host"
            type="text"
            class="input"
            :placeholder="t('admin.settings.smtp.hostPlaceholder')"
          />
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.smtp.port") }}
          </label>
          <input
            v-model.number="form.smtp_port"
            type="number"
            min="1"
            max="65535"
            class="input"
            :placeholder="t('admin.settings.smtp.portPlaceholder')"
          />
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.smtp.username") }}
          </label>
          <input
            v-model="form.smtp_username"
            type="text"
            class="input"
            :placeholder="t('admin.settings.smtp.usernamePlaceholder')"
          />
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.smtp.password") }}
          </label>
          <input
            v-model="form.smtp_password"
            type="password"
            class="input"
            autocomplete="new-password"
            autocapitalize="off"
            spellcheck="false"
            @keydown="smtpPasswordManuallyEdited = true"
            @paste="smtpPasswordManuallyEdited = true"
            :placeholder="
              form.smtp_password_configured
                ? t('admin.settings.smtp.passwordConfiguredPlaceholder')
                : t('admin.settings.smtp.passwordPlaceholder')
            "
          />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{
              form.smtp_password_configured
                ? t("admin.settings.smtp.passwordConfiguredHint")
                : t("admin.settings.smtp.passwordHint")
            }}
          </p>
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.smtp.fromEmail") }}
          </label>
          <input
            v-model="form.smtp_from_email"
            type="email"
            class="input"
            :placeholder="t('admin.settings.smtp.fromEmailPlaceholder')"
          />
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.smtp.fromName") }}
          </label>
          <input
            v-model="form.smtp_from_name"
            type="text"
            class="input"
            :placeholder="t('admin.settings.smtp.fromNamePlaceholder')"
          />
        </div>
      </div>

      <!-- Use TLS Toggle -->
      <div
        class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.smtp.useTls")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.smtp.useTlsHint") }}
          </p>
        </div>
        <Toggle v-model="form.smtp_use_tls" />
      </div>
    </div>
  </div>

  <!-- Send Test Email - Only show when email verification is enabled -->
  <div v-if="shared.email_verify_enabled" class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.testEmail.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.testEmail.description") }}
      </p>
    </div>
    <div class="p-6">
      <div class="flex items-end gap-4">
        <div class="flex-1">
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.testEmail.recipientEmail") }}
          </label>
          <input
            v-model="testEmailAddress"
            type="email"
            class="input"
            :placeholder="
              t('admin.settings.testEmail.recipientEmailPlaceholder')
            "
          />
        </div>
        <button
          type="button"
          @click="sendTestEmail"
          :disabled="
            sendingTestEmail || !testEmailAddress
          "
          class="btn btn-secondary"
        >
          <svg
            v-if="sendingTestEmail"
            class="h-4 w-4 animate-spin"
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
            sendingTestEmail
              ? t("admin.settings.testEmail.sending")
              : t("admin.settings.testEmail.sendTestEmail")
          }}
        </button>
      </div>
    </div>
  </div>

  <!-- 订阅到期提醒 -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h3 class="text-base font-medium text-gray-900 dark:text-white">
        {{ t("admin.settings.subscriptionExpiryNotify.title") }}
      </h3>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.subscriptionExpiryNotify.description") }}
      </p>
    </div>
    <div class="px-6 py-6">
      <div class="flex items-center justify-between gap-4">
        <div>
          <label
            class="mb-0 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.subscriptionExpiryNotify.enabled") }}
          </label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.subscriptionExpiryNotify.enabledHint") }}
          </p>
        </div>
        <Toggle data-testid="subscription-expiry-toggle" v-model="form.subscription_expiry_notify_enabled" />
      </div>
    </div>
  </div>

  <EmailTemplateEditor />

  <!-- Balance Low Notification -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h3 class="text-base font-medium text-gray-900 dark:text-white">
        {{ t("admin.settings.balanceNotify.title") }}
      </h3>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.balanceNotify.description") }}
      </p>
    </div>
    <div class="px-6 py-6 space-y-4">
      <div class="flex items-center justify-between">
        <label
          class="mb-0 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >{{ t("admin.settings.balanceNotify.enabled") }}</label
        >
        <Toggle v-model="form.balance_low_notify_enabled" />
      </div>
      <div v-if="form.balance_low_notify_enabled">
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >{{ t("admin.settings.balanceNotify.threshold") }}</label
        >
        <div class="relative">
          <span
            class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
            >$</span
          >
          <input
            v-model.number="form.balance_low_notify_threshold"
            type="number"
            min="0"
            step="0.01"
            class="input pl-7"
          />
        </div>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.balanceNotify.thresholdHint") }}
        </p>
      </div>
      <div>
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >{{ t("admin.settings.balanceNotify.rechargeUrl") }}</label
        >
        <input
          v-model="form.balance_low_notify_recharge_url"
          type="url"
          class="input"
          :placeholder="currentOrigin"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.balanceNotify.rechargeUrlHint") }}
        </p>
      </div>
    </div>
  </div>

  <!-- Account Quota Notification -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h3 class="text-base font-medium text-gray-900 dark:text-white">
        {{ t("admin.settings.quotaNotify.title") }}
      </h3>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.quotaNotify.description") }}
      </p>
    </div>
    <div class="px-6 py-6 space-y-4">
      <div class="flex items-center justify-between">
        <label
          class="mb-0 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >{{ t("admin.settings.quotaNotify.enabled") }}</label
        >
        <Toggle v-model="form.account_quota_notify_enabled" />
      </div>
      <div v-if="form.account_quota_notify_enabled">
        <label
          class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >{{ t("admin.settings.quotaNotify.emails") }}</label
        >
        <div class="space-y-2">
          <div
            v-for="(entry, index) in form.account_quota_notify_emails ||
            []"
            :key="index"
            class="flex items-center gap-2"
          >
            <label
              class="relative inline-flex items-center cursor-pointer shrink-0"
            >
              <input
                type="checkbox"
                :checked="!entry.disabled"
                @change="entry.disabled = !entry.disabled"
                class="sr-only peer"
              />
              <div
                class="w-9 h-5 bg-gray-200 peer-focus:outline-none rounded-full peer dark:bg-gray-600 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all dark:after:border-gray-500 peer-checked:bg-primary-600"
              ></div>
            </label>
            <input
              v-model="entry.email"
              type="email"
              class="input flex-1"
              :placeholder="
                t('admin.settings.quotaNotify.emailPlaceholder')
              "
            />
            <button
              @click="form.account_quota_notify_emails.splice(index, 1)"
              class="btn btn-secondary px-2"
              type="button"
            >
              <Icon name="x" size="xs" class="h-4 w-4" />
            </button>
          </div>
          <button
            @click="addQuotaNotifyEmail"
            class="btn btn-secondary btn-sm"
            type="button"
          >
            + {{ t("admin.settings.quotaNotify.addEmail") }}
          </button>
        </div>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t("admin.settings.quotaNotify.emailsHint") }}
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { useSettingsPage, useSettingsText } from "./useSettingsPage";
import { useSettingsTab } from "./useSettingsTab";
import { adminAPI } from "@/api";
import type { NotifyEmailEntry } from "@/types";
import { extractApiErrorMessage } from "@/utils/apiError";
import Icon from "@/components/icons/Icon.vue";
import Toggle from "@/components/common/Toggle.vue";
import EmailTemplateEditor from "@/views/admin/settings/EmailTemplateEditor.vue";
import { useAppStore } from "@/stores";

const { t } = useSettingsText();
const appStore = useAppStore();

const { shared } = useSettingsPage();

const testingSmtp = ref(false);
const sendingTestEmail = ref(false);
const smtpPasswordManuallyEdited = ref(false);
const testEmailAddress = ref("");

const form = reactive({
  smtp_host: "",
  smtp_port: 587,
  smtp_username: "",
  smtp_password: "",
  smtp_password_configured: false,
  smtp_from_email: "",
  smtp_from_name: "",
  smtp_use_tls: true,
  // 余额、订阅到期与账号限额通知
  balance_low_notify_enabled: false,
  balance_low_notify_threshold: 0,
  balance_low_notify_recharge_url: "",
  subscription_expiry_notify_enabled: true,
  account_quota_notify_enabled: false,
  account_quota_notify_emails: [] as NotifyEmailEntry[],
});

// Quota notify email helpers
const addQuotaNotifyEmail = () => {
  if (!form.account_quota_notify_emails) {
    form.account_quota_notify_emails = [];
  }
  form.account_quota_notify_emails.push({
    email: "",
    disabled: false,
    verified: true,
  });
};

const currentOrigin =
  typeof window !== "undefined" ? window.location.origin : "";

async function testSmtpConnection() {
  testingSmtp.value = true;
  try {
    const smtpPasswordForTest = smtpPasswordManuallyEdited.value
      ? form.smtp_password
      : "";
    const result = await adminAPI.settings.testSmtpConnection({
      smtp_host: form.smtp_host,
      smtp_port: form.smtp_port,
      smtp_username: form.smtp_username,
      smtp_password: smtpPasswordForTest,
      smtp_use_tls: form.smtp_use_tls,
    });
    // API returns { message: "..." } on success, errors are thrown as exceptions
    appStore.showSuccess(
      result.message || t("admin.settings.smtpConnectionSuccess"),
    );
  } catch (error: unknown) {
    appStore.showError(
      extractApiErrorMessage(error, t("admin.settings.failedToTestSmtp")),
    );
  } finally {
    testingSmtp.value = false;
  }
}

async function sendTestEmail() {
  if (!testEmailAddress.value) {
    appStore.showError(t("admin.settings.testEmail.enterRecipientHint"));
    return;
  }

  sendingTestEmail.value = true;
  try {
    const smtpPasswordForSend = smtpPasswordManuallyEdited.value
      ? form.smtp_password
      : "";
    const result = await adminAPI.settings.sendTestEmail({
      email: testEmailAddress.value,
      smtp_host: form.smtp_host,
      smtp_port: form.smtp_port,
      smtp_username: form.smtp_username,
      smtp_password: smtpPasswordForSend,
      smtp_from_email: form.smtp_from_email,
      smtp_from_name: form.smtp_from_name,
      smtp_use_tls: form.smtp_use_tls,
    });
    // API returns { message: "..." } on success, errors are thrown as exceptions
    appStore.showSuccess(result.message || t("admin.settings.testEmailSent"));
  } catch (error: unknown) {
    appStore.showError(
      extractApiErrorMessage(error, t("admin.settings.failedToSendTestEmail")),
    );
  } finally {
    sendingTestEmail.value = false;
  }
}

const tab = useSettingsTab({
  form,
  editable: (key) => !key.startsWith("smtp_") || shared.email_verify_enabled,
  // The settings endpoint preserves the old sender if the host is absent.
  include: (key, changed) => key === "smtp_host" && [...changed].some((field) => field.startsWith("smtp_")),
  load(_, accept) {
    if (!accept("smtp_password")) return;
    form.smtp_password = "";
    smtpPasswordManuallyEdited.value = false;
  },
  payload: () => ({
    smtp_host: form.smtp_host,
    smtp_port: form.smtp_port,
    smtp_username: form.smtp_username,
    smtp_password: form.smtp_password || undefined,
    smtp_from_email: form.smtp_from_email,
    smtp_from_name: form.smtp_from_name,
    smtp_use_tls: form.smtp_use_tls,
    // 余额、订阅到期与账号限额通知
    balance_low_notify_enabled: form.balance_low_notify_enabled,
    balance_low_notify_threshold:
      Number(form.balance_low_notify_threshold) || 0,
    balance_low_notify_recharge_url: form.balance_low_notify_recharge_url || currentOrigin,
    subscription_expiry_notify_enabled:
      form.subscription_expiry_notify_enabled,
    account_quota_notify_enabled: form.account_quota_notify_enabled,
    account_quota_notify_emails: (
      form.account_quota_notify_emails || []
    ).filter((e) => e.email.trim() !== ""),
  }),
});

defineExpose(tab);
</script>
