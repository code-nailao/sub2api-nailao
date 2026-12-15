<template>
  <!-- DingTalk Connect OAuth 登录 -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.dingtalk.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.dingtalk.description") }}
      </p>
    </div>
    <div class="space-y-5 p-6">
      <div class="flex items-center justify-between">
        <div>
          <label class="font-medium text-gray-900 dark:text-white">{{
            t("admin.settings.dingtalk.enable")
          }}</label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.dingtalk.enableHint") }}
          </p>
        </div>
        <Toggle v-model="form.dingtalk_connect_enabled" />
      </div>

      <div
        v-if="form.dingtalk_connect_enabled"
        class="border-t border-gray-100 pt-4 dark:border-dark-700"
      >
        <div class="grid grid-cols-1 gap-6">
          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.dingtalk.clientId") }}
            </label>
            <input
              v-model="form.dingtalk_connect_client_id"
              type="text"
              class="input font-mono text-sm"
              :placeholder="
                t('admin.settings.dingtalk.clientIdPlaceholder')
              "
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.dingtalk.clientIdHint") }}
            </p>
          </div>

          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.dingtalk.clientSecret") }}
            </label>
            <input
              v-model="form.dingtalk_connect_client_secret"
              type="password"
              class="input font-mono text-sm"
              :placeholder="
                form.dingtalk_connect_client_secret_configured
                  ? t(
                      'admin.settings.dingtalk.clientSecretConfiguredPlaceholder',
                    )
                  : t('admin.settings.dingtalk.clientSecretPlaceholder')
              "
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{
                form.dingtalk_connect_client_secret_configured
                  ? t(
                      "admin.settings.dingtalk.clientSecretConfiguredHint",
                    )
                  : t("admin.settings.dingtalk.clientSecretHint")
              }}
            </p>
          </div>

          <div>
            <label
              class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t("admin.settings.dingtalk.redirectUrl") }}
            </label>
            <input
              v-model="form.dingtalk_connect_redirect_url"
              type="url"
              class="input font-mono text-sm"
              :placeholder="
                t('admin.settings.dingtalk.redirectUrlPlaceholder')
              "
            />
            <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.dingtalk.redirectUrlHint") }}
            </p>
          </div>

          <!-- Corp Restriction Policy -->
          <div class="border-t border-gray-100 pt-4 dark:border-dark-700">
            <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t("admin.settings.dingtalk.corpPolicy.label") }}
            </label>
            <p class="mb-3 text-xs text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.dingtalk.corpPolicy.hint") }}
            </p>
            <div class="space-y-2">
              <label class="flex cursor-pointer items-center gap-3">
                <input
                  v-model="form.dingtalk_connect_corp_restriction_policy"
                  type="radio"
                  value="none"
                  class="h-4 w-4 text-primary-600"
                />
                <span class="text-sm text-gray-700 dark:text-gray-300">
                  {{ t("admin.settings.dingtalk.corpPolicy.none") }}
                </span>
              </label>
              <label class="flex cursor-pointer items-center gap-3">
                <input
                  v-model="form.dingtalk_connect_corp_restriction_policy"
                  type="radio"
                  value="internal_only"
                  class="h-4 w-4 text-primary-600"
                />
                <span class="text-sm text-gray-700 dark:text-gray-300">
                  {{ t("admin.settings.dingtalk.corpPolicy.internalOnly") }}
                </span>
              </label>
            </div>
          </div>

          <!-- bypass_registration toggle（仅 internal_only 模式下可见可用） -->
          <div
            v-if="form.dingtalk_connect_corp_restriction_policy === 'internal_only'"
            class="flex items-center justify-between pt-4 border-t border-gray-100 dark:border-dark-700"
          >
            <div>
              <label class="font-medium text-gray-900 dark:text-white">{{
                t("admin.settings.dingtalk.bypassRegistration")
              }}</label>
              <p class="text-sm text-gray-500 dark:text-gray-400">
                {{ t("admin.settings.dingtalk.bypassRegistrationHint") }}
              </p>
            </div>
            <Toggle v-model="form.dingtalk_connect_bypass_registration" />
          </div>

          <!-- 身份同步开关（仅 internal_only 模式下可见） -->
          <div
            v-if="form.dingtalk_connect_corp_restriction_policy === 'internal_only'"
            class="pt-4 border-t border-gray-100 dark:border-dark-700 space-y-2"
          >
            <div class="flex items-center justify-between">
              <div>
                <label class="font-medium text-gray-900 dark:text-white">{{
                  t("admin.settings.dingtalk.syncDisplayName")
                }}</label>
                <p class="text-sm text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.dingtalk.syncDisplayNameHint") }}
                </p>
              </div>
              <Toggle v-model="form.dingtalk_connect_sync_display_name" />
            </div>
            <div v-if="form.dingtalk_connect_sync_display_name" class="space-y-2">
              <div class="flex items-center gap-2">
                <label class="text-sm text-gray-600 dark:text-gray-400 whitespace-nowrap min-w-[5rem]">
                  {{ t("admin.settings.dingtalk.syncDisplayNameTarget") }}
                </label>
                <input
                  v-model="form.dingtalk_connect_sync_display_name_attr_key"
                  type="text"
                  placeholder="dingtalk_name"
                  class="input text-sm flex-1 max-w-xs"
                />
              </div>
              <div class="flex items-center gap-2">
                <label class="text-sm text-gray-600 dark:text-gray-400 whitespace-nowrap min-w-[5rem]">
                  {{ t("admin.settings.dingtalk.syncAttrDisplayName") }}
                </label>
                <input
                  v-model="form.dingtalk_connect_sync_display_name_attr_name"
                  type="text"
                  :placeholder="localText('钉钉姓名', 'DingTalk Name')"
                  class="input text-sm flex-1 max-w-xs"
                />
              </div>
            </div>
            <p v-if="form.dingtalk_connect_sync_display_name" class="text-xs text-gray-400 dark:text-gray-500">
              {{ t("admin.settings.dingtalk.syncDisplayNameTargetHint") }}
            </p>
          </div>
          <div
            v-if="form.dingtalk_connect_corp_restriction_policy === 'internal_only'"
            class="pt-4 border-t border-gray-100 dark:border-dark-700 space-y-2"
          >
            <div class="flex items-center justify-between">
              <div>
                <label class="font-medium text-gray-900 dark:text-white">{{
                  t("admin.settings.dingtalk.syncCorpEmail")
                }}</label>
                <p class="text-sm text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.dingtalk.syncCorpEmailHint") }}
                </p>
                <p class="text-xs text-amber-600 dark:text-amber-400 mt-1">
                  {{ t("admin.settings.dingtalk.syncCorpEmailPermissionHint") }}
                </p>
              </div>
              <Toggle v-model="form.dingtalk_connect_sync_corp_email" />
            </div>
            <div v-if="form.dingtalk_connect_sync_corp_email" class="space-y-2">
              <div class="flex items-center gap-2">
                <label class="text-sm text-gray-600 dark:text-gray-400 whitespace-nowrap min-w-[5rem]">
                  {{ t("admin.settings.dingtalk.syncCorpEmailTarget") }}
                </label>
                <input
                  v-model="form.dingtalk_connect_sync_corp_email_attr_key"
                  type="text"
                  placeholder="dingtalk_email"
                  class="input text-sm flex-1 max-w-xs"
                />
              </div>
              <div class="flex items-center gap-2">
                <label class="text-sm text-gray-600 dark:text-gray-400 whitespace-nowrap min-w-[5rem]">
                  {{ t("admin.settings.dingtalk.syncAttrDisplayName") }}
                </label>
                <input
                  v-model="form.dingtalk_connect_sync_corp_email_attr_name"
                  type="text"
                  :placeholder="localText('钉钉企业邮箱', 'DingTalk Corporate Email')"
                  class="input text-sm flex-1 max-w-xs"
                />
              </div>
            </div>
            <p v-if="form.dingtalk_connect_sync_corp_email" class="text-xs text-gray-400 dark:text-gray-500">
              {{ t("admin.settings.dingtalk.syncCorpEmailTargetHint") }}
            </p>
          </div>
          <div
            v-if="form.dingtalk_connect_corp_restriction_policy === 'internal_only'"
            class="pt-4 border-t border-gray-100 dark:border-dark-700 space-y-2"
          >
            <div class="flex items-center justify-between">
              <div>
                <label class="font-medium text-gray-900 dark:text-white">{{
                  t("admin.settings.dingtalk.syncDept")
                }}</label>
                <p class="text-sm text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.dingtalk.syncDeptHint") }}
                </p>
                <p class="text-xs text-amber-600 dark:text-amber-400 mt-1">
                  {{ t("admin.settings.dingtalk.syncDeptPermissionHint") }}
                </p>
              </div>
              <Toggle v-model="form.dingtalk_connect_sync_dept" />
            </div>
            <div v-if="form.dingtalk_connect_sync_dept" class="space-y-2">
              <div class="flex items-center gap-2">
                <label class="text-sm text-gray-600 dark:text-gray-400 whitespace-nowrap min-w-[5rem]">
                  {{ t("admin.settings.dingtalk.syncDeptTarget") }}
                </label>
                <input
                  v-model="form.dingtalk_connect_sync_dept_attr_key"
                  type="text"
                  placeholder="dingtalk_department"
                  class="input text-sm flex-1 max-w-xs"
                />
              </div>
              <div class="flex items-center gap-2">
                <label class="text-sm text-gray-600 dark:text-gray-400 whitespace-nowrap min-w-[5rem]">
                  {{ t("admin.settings.dingtalk.syncAttrDisplayName") }}
                </label>
                <input
                  v-model="form.dingtalk_connect_sync_dept_attr_name"
                  type="text"
                  :placeholder="localText('钉钉部门', 'DingTalk Department')"
                  class="input text-sm flex-1 max-w-xs"
                />
              </div>
            </div>
            <p v-if="form.dingtalk_connect_sync_dept" class="text-xs text-gray-400 dark:text-gray-500">
              {{ t("admin.settings.dingtalk.syncDeptTargetHint") }}
            </p>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, watch } from "vue";
import { useSettingsSection } from "../useSettingsTab";
import Toggle from "@/components/common/Toggle.vue";
import { useSettingsText } from "../useSettingsPage";

const { t, localText } = useSettingsText();

const form = reactive({
  dingtalk_connect_enabled: false,
  dingtalk_connect_client_id: "",
  dingtalk_connect_client_secret: "",
  dingtalk_connect_client_secret_configured: false,
  dingtalk_connect_redirect_url: "",
  dingtalk_connect_corp_restriction_policy: "none",
  dingtalk_connect_internal_corp_id: "",
  dingtalk_connect_bypass_registration: false,
  dingtalk_connect_sync_corp_email: false,
  dingtalk_connect_sync_display_name: false,
  dingtalk_connect_sync_dept: false,
  dingtalk_connect_sync_corp_email_attr_key: "dingtalk_email",
  dingtalk_connect_sync_display_name_attr_key: "dingtalk_name",
  dingtalk_connect_sync_dept_attr_key: "dingtalk_department",
  dingtalk_connect_sync_corp_email_attr_name: localText("钉钉企业邮箱", "DingTalk Corporate Email"),
  dingtalk_connect_sync_display_name_attr_name: localText("钉钉姓名", "DingTalk Name"),
  dingtalk_connect_sync_dept_attr_name: localText("钉钉部门", "DingTalk Department"),
});

// bypass_registration 与身份同步三开关仅在 internal_only 模式下生效。切换 policy 到其它值时，
// 立即把相关字段重置为 false，避免保存请求里残留旧值。后端 admin handler 与
// 配置加载层都有 coerce 兜底，这里是 UX 层的同步而非安全防线。
watch(
  () => form.dingtalk_connect_corp_restriction_policy,
  (policy) => {
    if (policy !== "internal_only") {
      if (form.dingtalk_connect_bypass_registration) form.dingtalk_connect_bypass_registration = false;
      if (form.dingtalk_connect_sync_corp_email) form.dingtalk_connect_sync_corp_email = false;
      if (form.dingtalk_connect_sync_display_name) form.dingtalk_connect_sync_display_name = false;
      if (form.dingtalk_connect_sync_dept) form.dingtalk_connect_sync_dept = false;
    }
  },
);

useSettingsSection({
  form,
  // Enabled sign-in configurations are validated as a unit.
  include: (_key, _changed, loaded) => loaded && form.dingtalk_connect_enabled,
  load(_, accept) {
    if (accept("dingtalk_connect_client_secret")) form.dingtalk_connect_client_secret = "";
  },
  payload: () => ({
    dingtalk_connect_enabled: form.dingtalk_connect_enabled,
    dingtalk_connect_client_id: form.dingtalk_connect_client_id,
    dingtalk_connect_client_secret:
      form.dingtalk_connect_client_secret || undefined,
    dingtalk_connect_redirect_url: form.dingtalk_connect_redirect_url,
    dingtalk_connect_corp_restriction_policy:
      form.dingtalk_connect_corp_restriction_policy,
    dingtalk_connect_internal_corp_id: form.dingtalk_connect_internal_corp_id,
    dingtalk_connect_bypass_registration: form.dingtalk_connect_bypass_registration,
    dingtalk_connect_sync_corp_email: form.dingtalk_connect_sync_corp_email,
    dingtalk_connect_sync_display_name: form.dingtalk_connect_sync_display_name,
    dingtalk_connect_sync_dept: form.dingtalk_connect_sync_dept,
    dingtalk_connect_sync_corp_email_attr_key: form.dingtalk_connect_sync_corp_email_attr_key,
    dingtalk_connect_sync_display_name_attr_key: form.dingtalk_connect_sync_display_name_attr_key,
    dingtalk_connect_sync_dept_attr_key: form.dingtalk_connect_sync_dept_attr_key,
    dingtalk_connect_sync_corp_email_attr_name: form.dingtalk_connect_sync_corp_email_attr_name,
    dingtalk_connect_sync_display_name_attr_name: form.dingtalk_connect_sync_display_name_attr_name,
    dingtalk_connect_sync_dept_attr_name: form.dingtalk_connect_sync_dept_attr_name,
  }),
});
</script>
