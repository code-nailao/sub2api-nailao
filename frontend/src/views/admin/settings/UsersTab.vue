<template>
  <SettingsLoadError v-if="groupsFailed" @retry="loadGroups" />

  <!-- Default Settings -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.defaults.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.defaults.description") }}
      </p>
    </div>
    <div class="space-y-6 p-6">
      <div class="grid grid-cols-1 gap-6 md:grid-cols-2">
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.defaults.defaultBalance") }}
          </label>
          <input
            v-model.number="form.default_balance"
            type="number"
            step="0.01"
            min="0"
            class="input"
            placeholder="0.00"
          />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.defaults.defaultBalanceHint") }}
          </p>
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.defaults.defaultConcurrency") }}
          </label>
          <input
            v-model.number="form.default_concurrency"
            type="number"
            min="1"
            class="input"
            placeholder="1"
          />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.defaults.defaultConcurrencyHint") }}
          </p>
        </div>
        <div>
          <label
            class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t("admin.settings.defaults.defaultUserRpmLimit") }}
          </label>
          <input
            v-model.number="form.default_user_rpm_limit"
            type="number"
            min="0"
            step="1"
            class="input"
            placeholder="0"
          />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.defaults.defaultUserRpmLimitHint") }}
          </p>
        </div>
      </div>

      <div class="border-t border-gray-100 pt-4 dark:border-dark-700">
        <div class="mb-3 flex items-center justify-between">
          <div>
            <label class="font-medium text-gray-900 dark:text-white">
              {{ t("admin.settings.defaults.defaultSubscriptions") }}
            </label>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{
                t("admin.settings.defaults.defaultSubscriptionsHint")
              }}
            </p>
          </div>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            @click="addDefaultSubscription"
            :disabled="subscriptionGroups.length === 0"
          >
            {{ t("admin.settings.defaults.addDefaultSubscription") }}
          </button>
        </div>

        <div
          v-if="form.default_subscriptions.length === 0"
          class="rounded border border-dashed border-gray-300 px-4 py-3 text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400"
        >
          {{ t("admin.settings.defaults.defaultSubscriptionsEmpty") }}
        </div>

        <div v-else class="space-y-3">
          <div
            v-for="(item, index) in form.default_subscriptions"
            :key="`default-sub-${index}`"
            class="grid grid-cols-1 gap-3 rounded border border-gray-200 p-3 md:grid-cols-[1fr_160px_auto] dark:border-dark-600"
          >
            <div>
              <label
                class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
              >
                {{ t("admin.settings.defaults.subscriptionGroup") }}
              </label>
              <Select
                v-model="item.group_id"
                class="default-sub-group-select"
                :options="defaultSubscriptionGroupOptions"
                :placeholder="
                  t('admin.settings.defaults.subscriptionGroup')
                "
              >
                <template #selected="{ option }">
                  <GroupBadge
                    v-if="option"
                    :name="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).label
                    "
                    :platform="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).platform
                    "
                    :subscription-type="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).subscriptionType
                    "
                    :rate-multiplier="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).rate
                    "
                  />
                  <span v-else class="text-gray-400">
                    {{ t("admin.settings.defaults.subscriptionGroup") }}
                  </span>
                </template>
                <template #option="{ option, selected }">
                  <GroupOptionItem
                    :name="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).label
                    "
                    :platform="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).platform
                    "
                    :subscription-type="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).subscriptionType
                    "
                    :rate-multiplier="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).rate
                    "
                    :description="
                      (
                        option as unknown as DefaultSubscriptionGroupOption
                      ).description
                    "
                    :selected="selected"
                  />
                </template>
              </Select>
            </div>
            <div>
              <label
                class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
              >
                {{
                  t("admin.settings.defaults.subscriptionValidityDays")
                }}
              </label>
              <input
                v-model.number="item.validity_days"
                type="number"
                min="1"
                max="36500"
                class="input h-[42px]"
              />
            </div>
            <div class="flex items-end">
              <button
                type="button"
                class="btn btn-secondary default-sub-delete-btn w-full text-red-600 hover:text-red-700 dark:text-red-400"
                @click="removeDefaultSubscription(index)"
              >
                {{ t("common.delete") }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- ★ 新增：系统全局默认平台限额矩阵 -->
      <div class="border-t border-gray-100 pt-4 dark:border-dark-700">
        <div class="mb-3">
          <label class="font-medium text-gray-900 dark:text-white">
            {{ t("admin.settings.defaults.defaultPlatformQuotas") }}
          </label>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.defaults.defaultPlatformQuotasHint") }}
          </p>
          <p class="mt-0.5 text-xs text-amber-600 dark:text-amber-400">
            {{ t("admin.settings.defaults.platformQuotaNotice") }}
          </p>
        </div>
        <div class="overflow-x-auto">
          <table class="min-w-full text-sm">
            <thead>
              <tr class="text-left text-xs text-gray-500 dark:text-gray-400">
                <th class="pb-2 pr-4 font-medium">{{ t("admin.settings.platformQuota.platform") }}</th>
                <th class="pb-2 pr-4 font-medium">{{ t("admin.settings.platformQuota.daily") }}</th>
                <th class="pb-2 pr-4 font-medium">{{ t("admin.settings.platformQuota.weekly") }}</th>
                <th class="pb-2 font-medium">{{ t("admin.settings.platformQuota.monthly") }}</th>
              </tr>
            </thead>
            <tbody class="space-y-2">
              <tr v-for="p in platformQuotaRows(form.default_platform_quotas)" :key="p" class="align-top">
                <td class="pr-4 py-1">
                  <span class="font-mono text-xs text-gray-700 dark:text-gray-300">{{ p }}</span>
                </td>
                <td class="pr-4 py-1">
                  <input
                    v-model.number="form.default_platform_quotas[p]!.daily"
                    type="number"
                    step="0.01"
                    min="0"
                    class="input h-8 w-28 text-sm"
                    :placeholder="t('admin.settings.platformQuota.placeholder')"
                  />
                </td>
                <td class="pr-4 py-1">
                  <input
                    v-model.number="form.default_platform_quotas[p]!.weekly"
                    type="number"
                    step="0.01"
                    min="0"
                    class="input h-8 w-28 text-sm"
                    :placeholder="t('admin.settings.platformQuota.placeholder')"
                  />
                </td>
                <td class="py-1">
                  <input
                    v-model.number="form.default_platform_quotas[p]!.monthly"
                    type="number"
                    step="0.01"
                    min="0"
                    class="input h-8 w-28 text-sm"
                    :placeholder="t('admin.settings.platformQuota.placeholder')"
                  />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
      <!-- /全局平台限额矩阵 -->
    </div>
  </div>

  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.authSourceDefaults.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.authSourceDefaults.description") }}
      </p>
    </div>
    <div class="space-y-6 p-6">
      <div
        class="flex items-center justify-between rounded border border-gray-200 px-4 py-3 dark:border-dark-700"
      >
        <div>
          <label class="font-medium text-gray-900 dark:text-white">
            {{ t("admin.settings.authSourceDefaults.requireEmailLabel") }}
          </label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t("admin.settings.authSourceDefaults.requireEmailHint") }}
          </p>
        </div>
        <Toggle v-model="form.force_email_on_third_party_signup" />
      </div>

      <div class="space-y-4">
        <div
          v-for="authSource in authSourceDefaultsMeta"
          :key="authSource.source"
          class="rounded-xl border border-gray-200 p-4 dark:border-dark-700"
        >
          <div class="flex items-center justify-between gap-4">
            <div>
              <div class="font-medium text-gray-900 dark:text-white">
                {{ authSource.title }}
              </div>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{ authSource.description }}
              </p>
            </div>
            <Toggle
              v-model="
                authSourceDefaults[authSource.source].grant_on_signup
              "
              :data-testid="`auth-source-${authSource.source}-enabled`"
            />
          </div>

          <div
            v-if="authSourceDefaults[authSource.source].grant_on_signup"
            :data-testid="`auth-source-${authSource.source}-panel`"
            class="mt-4 space-y-4 border-t border-gray-100 pt-4 dark:border-dark-700"
          >
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{ t("admin.settings.authSourceDefaults.enabledHint") }}
            </p>

            <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.defaults.defaultBalance") }}
                </label>
                <input
                  v-model.number="
                    authSourceDefaults[authSource.source].balance
                  "
                  type="number"
                  step="0.01"
                  min="0"
                  class="input"
                  placeholder="0.00"
                />
              </div>
              <div>
                <label
                  class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300"
                >
                  {{ t("admin.settings.defaults.defaultConcurrency") }}
                </label>
                <input
                  v-model.number="
                    authSourceDefaults[authSource.source].concurrency
                  "
                  type="number"
                  min="1"
                  class="input"
                  placeholder="5"
                />
              </div>
            </div>

            <div
              class="flex items-center justify-between rounded border border-gray-200 px-4 py-3 dark:border-dark-700"
            >
              <div>
                <label
                  class="font-medium text-gray-900 dark:text-white"
                >
                  {{ t("admin.settings.authSourceDefaults.grantOnFirstBindLabel") }}
                </label>
                <p
                  class="mt-0.5 text-xs text-gray-500 dark:text-gray-400"
                >
                  {{ t("admin.settings.authSourceDefaults.grantOnFirstBindHint") }}
                </p>
              </div>
              <Toggle
                v-model="
                  authSourceDefaults[authSource.source]
                    .grant_on_first_bind
                "
              />
            </div>

            <div class="mb-3 flex items-center justify-between">
              <div>
                <label
                  class="font-medium text-gray-900 dark:text-white"
                >
                  {{ t("admin.settings.authSourceDefaults.defaultSubscriptionsLabel") }}
                </label>
                <p class="text-sm text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.authSourceDefaults.defaultSubscriptionsHint") }}
                </p>
              </div>
              <button
                type="button"
                class="btn btn-secondary btn-sm"
                @click="
                  addAuthSourceDefaultSubscription(authSource.source)
                "
                :disabled="subscriptionGroups.length === 0"
              >
                {{
                  t("admin.settings.defaults.addDefaultSubscription")
                }}
              </button>
            </div>

            <div
              v-if="
                authSourceDefaults[authSource.source].subscriptions
                  .length === 0
              "
              class="rounded border border-dashed border-gray-300 px-4 py-3 text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400"
            >
              {{ t("admin.settings.authSourceDefaults.noSourceSubscriptions") }}
            </div>

            <div v-else class="space-y-3">
              <div
                v-for="(item, index) in authSourceDefaults[
                  authSource.source
                ].subscriptions"
                :key="`${authSource.source}-sub-${index}`"
                class="grid grid-cols-1 gap-3 rounded border border-gray-200 p-3 md:grid-cols-[1fr_160px_auto] dark:border-dark-600"
              >
                <div>
                  <label
                    class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                  >
                    {{ t("admin.settings.defaults.subscriptionGroup") }}
                  </label>
                  <Select
                    v-model="item.group_id"
                    class="default-sub-group-select"
                    :options="defaultSubscriptionGroupOptions"
                    :placeholder="
                      t('admin.settings.defaults.subscriptionGroup')
                    "
                  >
                    <template #selected="{ option }">
                      <GroupBadge
                        v-if="option"
                        :name="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).label
                        "
                        :platform="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).platform
                        "
                        :subscription-type="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).subscriptionType
                        "
                        :rate-multiplier="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).rate
                        "
                      />
                      <span v-else class="text-gray-400">
                        {{
                          t("admin.settings.defaults.subscriptionGroup")
                        }}
                      </span>
                    </template>
                    <template #option="{ option, selected }">
                      <GroupOptionItem
                        :name="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).label
                        "
                        :platform="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).platform
                        "
                        :subscription-type="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).subscriptionType
                        "
                        :rate-multiplier="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).rate
                        "
                        :description="
                          (
                            option as unknown as DefaultSubscriptionGroupOption
                          ).description
                        "
                        :selected="selected"
                      />
                    </template>
                  </Select>
                </div>
                <div>
                  <label
                    class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
                  >
                    {{
                      t(
                        "admin.settings.defaults.subscriptionValidityDays",
                      )
                    }}
                  </label>
                  <input
                    v-model.number="item.validity_days"
                    type="number"
                    min="1"
                    max="36500"
                    class="input h-[42px]"
                  />
                </div>
                <div class="flex items-end">
                  <button
                    type="button"
                    class="btn btn-secondary w-full text-red-600 hover:text-red-700 dark:text-red-400"
                    @click="
                      removeAuthSourceDefaultSubscription(
                        authSource.source,
                        index,
                      )
                    "
                  >
                    {{ t("common.delete") }}
                  </button>
                </div>
              </div>
            </div>

            <!-- ★ 新增：auth source 平台限额覆盖区块 -->
            <div class="border-t border-gray-100 pt-4 dark:border-dark-700">
              <div class="mb-3">
                <label class="font-medium text-gray-900 dark:text-white">
                  {{ t("admin.settings.authSourceDefaults.platformQuotasOverride") }}
                </label>
                <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t("admin.settings.authSourceDefaults.platformQuotasOverrideHint") }}
                </p>
              </div>
              <div class="overflow-x-auto">
                <table class="min-w-full text-sm">
                  <thead>
                    <tr class="text-left text-xs text-gray-500 dark:text-gray-400">
                      <th class="pb-2 pr-4 font-medium">{{ t("admin.settings.platformQuota.platform") }}</th>
                      <th class="pb-2 pr-4 font-medium">{{ t("admin.settings.platformQuota.daily") }}</th>
                      <th class="pb-2 pr-4 font-medium">{{ t("admin.settings.platformQuota.weekly") }}</th>
                      <th class="pb-2 font-medium">{{ t("admin.settings.platformQuota.monthly") }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="p in platformQuotaRows(authSourceDefaults[authSource.source].platform_quotas)" :key="`${authSource.source}-pq-${p}`" class="align-top">
                      <td class="pr-4 py-1">
                        <span class="font-mono text-xs text-gray-700 dark:text-gray-300">{{ p }}</span>
                      </td>
                      <td class="pr-4 py-1">
                        <input
                          v-model.number="authSourceDefaults[authSource.source].platform_quotas[p]!.daily"
                          type="number"
                          step="0.01"
                          min="0"
                          class="input h-8 w-28 text-sm"
                          :placeholder="t('admin.settings.platformQuota.placeholder')"
                        />
                      </td>
                      <td class="pr-4 py-1">
                        <input
                          v-model.number="authSourceDefaults[authSource.source].platform_quotas[p]!.weekly"
                          type="number"
                          step="0.01"
                          min="0"
                          class="input h-8 w-28 text-sm"
                          :placeholder="t('admin.settings.platformQuota.placeholder')"
                        />
                      </td>
                      <td class="py-1">
                        <input
                          v-model.number="authSourceDefaults[authSource.source].platform_quotas[p]!.monthly"
                          type="number"
                          step="0.01"
                          min="0"
                          class="input h-8 w-28 text-sm"
                          :placeholder="t('admin.settings.platformQuota.placeholder')"
                        />
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
            <!-- /auth source 平台限额覆盖区块 -->
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive } from "vue";
import { useSettingsPage, useSettingsText } from "./useSettingsPage";
import { useSettingsTab } from "./useSettingsTab";
import {
  appendAuthSourceDefaultsToUpdateRequest,
  buildAuthSourceDefaultsState,
  normalizePlatformQuotasMap,
  sanitizePlatformQuotasMap,
  normalizeDefaultSubscriptionSettings,
  type AuthSourceDefaultsState,
  type AuthSourceType,
  type UpdateSettingsRequest,
  type DefaultSubscriptionSetting,
  type DefaultPlatformQuotasMap,
} from "@/api/admin/settings";
import type { AdminGroup } from "@/types";
import { listPlatformIds } from "@/constants/platformCatalog";
import SettingsLoadError from "./SettingsLoadError.vue";
import Select from "@/components/common/Select.vue";
import GroupBadge from "@/components/common/GroupBadge.vue";
import GroupOptionItem from "@/components/common/GroupOptionItem.vue";
import Toggle from "@/components/common/Toggle.vue";
import { useAppStore } from "@/stores";

const { t, localText } = useSettingsText();
const appStore = useAppStore();

interface DefaultSubscriptionGroupOption {
  value: number;
  label: string;
  description: string | null;
  platform: AdminGroup["platform"];
  subscriptionType: AdminGroup["subscription_type"];
  rate: number;
  [key: string]: unknown;
}

const form = reactive({
  default_balance: 0,
  default_platform_quotas: normalizePlatformQuotasMap() as DefaultPlatformQuotasMap,
  default_concurrency: 1,
  default_subscriptions: [] as DefaultSubscriptionSetting[],
  force_email_on_third_party_signup: false,
  default_user_rpm_limit: 0,
});

const { groups, groupsFailed, loadGroups } = useSettingsPage();
onMounted(loadGroups);
const subscriptionGroups = computed(() => groups.value.filter(
  (group) => group.subscription_type === "subscription" && group.status === "active",
));

// 平台限额表格的行：平台清单顺序中、已在归一化 map 里的平台（清单晚于设置加载时
// 不渲染尚未归一化的平台，保持模板非空绑定）。
function platformQuotaRows(map: DefaultPlatformQuotasMap | undefined): string[] {
  return listPlatformIds().filter((platform) => !!map?.[platform]);
}

const authSourceDefaults = reactive<AuthSourceDefaultsState>(
  buildAuthSourceDefaultsState({}),
);

const authSourceDefaultsMeta = computed(() => [
  {
    source: "email" as AuthSourceType,
    title: t("admin.settings.authSourceDefaults.sources.email.title"),
    description: t("admin.settings.authSourceDefaults.sources.email.description"),
  },
  {
    source: "linuxdo" as AuthSourceType,
    title: t("admin.settings.authSourceDefaults.sources.linuxdo.title"),
    description: t("admin.settings.authSourceDefaults.sources.linuxdo.description"),
  },
  {
    source: "oidc" as AuthSourceType,
    title: t("admin.settings.authSourceDefaults.sources.oidc.title"),
    description: t("admin.settings.authSourceDefaults.sources.oidc.description"),
  },
  {
    source: "wechat" as AuthSourceType,
    title: t("admin.settings.authSourceDefaults.sources.wechat.title"),
    description: t("admin.settings.authSourceDefaults.sources.wechat.description"),
  },
  {
    source: "github" as AuthSourceType,
    title: "GitHub",
    description: localText(
      "通过 GitHub 已验证邮箱首次注册或首次绑定时应用。",
      "Applied on first signup or first bind through a verified GitHub email.",
    ),
  },
  {
    source: "google" as AuthSourceType,
    title: "Google",
    description: localText(
      "通过 Google 已验证邮箱首次注册或首次绑定时应用。",
      "Applied on first signup or first bind through a verified Google email.",
    ),
  },
  {
    source: "dingtalk" as AuthSourceType,
    title: t("auth.dingtalkProviderName"),
    description: localText(
      "通过钉钉首次注册或首次绑定时应用。",
      "Applied on first signup or first bind through DingTalk.",
    ),
  },
]);

const defaultSubscriptionGroupOptions = computed<
  DefaultSubscriptionGroupOption[]
>(() =>
  subscriptionGroups.value.map((group) => ({
    value: group.id,
    label: group.name,
    description: group.description,
    platform: group.platform,
    subscriptionType: group.subscription_type,
    rate: group.rate_multiplier,
  })),
);

function findNextAvailableSubscriptionGroup(
  existingGroupIDs: number[],
): AdminGroup | undefined {
  const existing = new Set(existingGroupIDs);
  return subscriptionGroups.value.find((group) => !existing.has(group.id));
}

function addDefaultSubscription() {
  if (subscriptionGroups.value.length === 0) return;
  const candidate = findNextAvailableSubscriptionGroup(
    form.default_subscriptions.map((item) => item.group_id),
  );
  if (!candidate) return;
  form.default_subscriptions.push({
    group_id: candidate.id,
    validity_days: 30,
  });
}

function removeDefaultSubscription(index: number) {
  form.default_subscriptions.splice(index, 1);
}

function addAuthSourceDefaultSubscription(source: AuthSourceType) {
  if (subscriptionGroups.value.length === 0) return;
  const candidate = findNextAvailableSubscriptionGroup(
    authSourceDefaults[source].subscriptions.map((item) => item.group_id),
  );
  if (!candidate) return;
  authSourceDefaults[source].subscriptions.push({
    group_id: candidate.id,
    validity_days: 30,
  });
}

function removeAuthSourceDefaultSubscription(
  source: AuthSourceType,
  index: number,
) {
  authSourceDefaults[source].subscriptions.splice(index, 1);
}

function findDuplicateDefaultSubscription(
  subscriptions: DefaultSubscriptionSetting[],
): DefaultSubscriptionSetting | undefined {
  const seenGroupIDs = new Set<number>();

  return subscriptions.find((item) => {
    if (seenGroupIDs.has(item.group_id)) {
      return true;
    }
    seenGroupIDs.add(item.group_id);
    return false;
  });
}

const tab = useSettingsTab({
  form,
  load(settings, accept) {
    const defaults = buildAuthSourceDefaultsState(settings);
    for (const { source } of authSourceDefaultsMeta.value) {
      for (const [property, value] of Object.entries(defaults[source])) {
        const key = `auth_source_default_${source}_${property}` as keyof UpdateSettingsRequest;
        if (accept(key)) Object.assign(authSourceDefaults[source], { [property]: value });
      }
    }
    if (accept("default_platform_quotas")) {
      form.default_platform_quotas = normalizePlatformQuotasMap(settings.default_platform_quotas);
    }
    if (accept("default_subscriptions")) {
      form.default_subscriptions = normalizeDefaultSubscriptionSettings(settings.default_subscriptions);
    }
  },
  validate() {
    const normalizedDefaultSubscriptions = normalizeDefaultSubscriptionSettings(
      form.default_subscriptions,
    );
    const duplicateDefaultSubscription = findDuplicateDefaultSubscription(
      normalizedDefaultSubscriptions,
    );
    if (duplicateDefaultSubscription) {
      appStore.showError(
        t("admin.settings.defaults.defaultSubscriptionsDuplicate", {
          groupId: duplicateDefaultSubscription.group_id,
        }),
      );
      return false;
    }

    for (const authSource of authSourceDefaultsMeta.value) {
      const normalized = normalizeDefaultSubscriptionSettings(
        authSourceDefaults[authSource.source].subscriptions,
      );
      const duplicate = findDuplicateDefaultSubscription(normalized);
      if (duplicate) {
        appStore.showError(
          `${authSource.title}: ${t(
            "admin.settings.defaults.defaultSubscriptionsDuplicate",
            {
              groupId: duplicate.group_id,
            },
          )}`,
        );
        return false;
      }
    }
    return true;
  },
  payload() {
    const payload: UpdateSettingsRequest = {
      default_balance: form.default_balance,
      default_concurrency: form.default_concurrency,
      default_subscriptions: normalizeDefaultSubscriptionSettings(form.default_subscriptions),
      force_email_on_third_party_signup: form.force_email_on_third_party_signup,
      default_user_rpm_limit: form.default_user_rpm_limit,
    };
    payload.default_platform_quotas = sanitizePlatformQuotasMap(form.default_platform_quotas);
    appendAuthSourceDefaultsToUpdateRequest(payload, authSourceDefaults);
    return payload;
  },
});

defineExpose(tab);
</script>

<style scoped>
.default-sub-group-select :deep(.select-trigger),
.default-sub-delete-btn {
  height: var(--su-control-height);
}
</style>
