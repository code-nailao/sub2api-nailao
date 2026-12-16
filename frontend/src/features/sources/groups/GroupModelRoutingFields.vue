<template>
  <!-- 模型路由配置（仅 anthropic 平台） -->
  <div class="border-t pt-4">
    <div class="mb-1.5 flex items-center gap-1">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.modelRouting.title") }}
      </label>
      <!-- Help Tooltip -->
      <HelpTooltip :content="t('admin.groups.modelRouting.tooltip')" width-class="w-80">
        <template #trigger>
          <Icon
            name="questionCircle"
            size="sm"
            :stroke-width="2"
            class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
          />
        </template>
      </HelpTooltip>
    </div>
    <!-- 启用开关 -->
    <div class="flex items-center gap-3 mb-3">
      <Toggle v-model="enabled" :aria-label="t('admin.groups.modelRouting.title')" />
      <span class="text-sm text-gray-500 dark:text-gray-400">
        {{
          enabled
            ? t("admin.groups.modelRouting.enabled")
            : t("admin.groups.modelRouting.disabled")
        }}
      </span>
    </div>
    <p
      v-if="!enabled"
      class="text-xs text-gray-500 dark:text-gray-400 mb-3"
    >
      {{ t("admin.groups.modelRouting.disabledHint") }}
    </p>
    <p v-else class="text-xs text-gray-500 dark:text-gray-400 mb-3">
      {{ t("admin.groups.modelRouting.noRulesHint") }}
    </p>
    <!-- 路由规则列表（仅在启用时显示） -->
    <div v-if="enabled" class="space-y-3">
      <div
        v-for="rule in rules"
        :key="ruleKey(rule)"
        class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
      >
        <div class="flex items-start gap-3">
          <div class="min-w-0 flex-1 space-y-2">
            <div>
              <label class="input-label text-xs">{{
                t("admin.groups.modelRouting.modelPattern")
              }}</label>
              <input
                v-model="rule.pattern"
                type="text"
                class="input text-sm"
                :placeholder="
                  t('admin.groups.modelRouting.modelPatternPlaceholder')
                "
              />
            </div>
            <div>
              <label class="input-label text-xs">{{
                t("admin.groups.modelRouting.accounts")
              }}</label>
              <!-- 已选账号标签 -->
              <div
                v-if="rule.accounts.length > 0"
                class="flex flex-wrap gap-1.5 mb-2"
              >
                <span
                  v-for="account in rule.accounts"
                  :key="account.id"
                  class="inline-flex max-w-full items-center gap-1 break-all rounded-full bg-primary-100 px-2.5 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                >
                  {{ account.name }}
                  <button
                    type="button"
                    @click="removeSelectedAccount(rule, account.id)"
                    class="ml-0.5 text-primary-500 hover:text-primary-700 dark:hover:text-primary-200"
                  >
                    <Icon name="x" size="xs" />
                  </button>
                </span>
              </div>
              <!-- 账号搜索输入框 -->
              <div class="relative account-search-container">
                <input
                  v-model="
                    accountSearchKeyword[ruleKey(rule)]
                  "
                  type="text"
                  class="input text-sm"
                  :placeholder="
                    t(
                      'admin.groups.modelRouting.searchAccountPlaceholder',
                    )
                  "
                  @input="searchAccounts(rule)"
                  @focus="onAccountSearchFocus(rule)"
                />
                <!-- 搜索结果下拉框 -->
                <div
                  v-if="
                    showAccountDropdown[ruleKey(rule)] &&
                    accountSearchResults[ruleKey(rule)]
                      ?.length > 0
                  "
                  class="absolute z-50 mt-1 max-h-48 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:border-dark-600 dark:bg-dark-800"
                >
                  <button
                    v-for="account in accountSearchResults[
                      ruleKey(rule)
                    ]"
                    :key="account.id"
                    type="button"
                    @click="selectAccount(rule, account)"
                    class="w-full px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
                    :class="{
                      'opacity-50': rule.accounts.some(
                        (a) => a.id === account.id,
                      ),
                    }"
                    :disabled="
                      rule.accounts.some((a) => a.id === account.id)
                    "
                  >
                    <span>{{ account.name }}</span>
                    <span class="ml-2 text-xs text-gray-400"
                      >#{{ account.id }}</span
                    >
                  </button>
                </div>
              </div>
              <p class="text-xs text-gray-400 mt-1">
                {{ t("admin.groups.modelRouting.accountsHint") }}
              </p>
            </div>
          </div>
          <button
            type="button"
            @click="removeRule(rule)"
            class="mt-5 p-1.5 text-gray-400 hover:text-red-500 transition-colors"
            :title="t('admin.groups.modelRouting.removeRule')"
          >
            <Icon name="trash" size="sm" />
          </button>
        </div>
      </div>
    </div>
    <!-- 添加规则按钮（仅在启用时显示） -->
    <button
      v-if="enabled"
      type="button"
      @click="addRule"
      class="mt-3 flex items-center gap-1.5 text-sm text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
    >
      <Icon name="plus" size="sm" />
      {{ t("admin.groups.modelRouting.addRule") }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import { useKeyedDebouncedSearch } from '@/composables/useKeyedDebouncedSearch'
import { createStableObjectKeyResolver } from '@/utils/stableObjectKey'
import type { ModelRoutingRule, SimpleAccount } from './useGroupModels'

const enabled = defineModel<boolean>('enabled', { required: true })
const rules = defineModel<ModelRoutingRule[]>('rules', { required: true })
const { t } = useI18n()

const ruleKey = createStableObjectKeyResolver<ModelRoutingRule>('routing-rule')
const accountSearchKeyword = reactive<Record<string, string>>({})
const accountSearchResults = reactive<Record<string, SimpleAccount[]>>({})
const showAccountDropdown = reactive<Record<string, boolean>>({})

const accountSearchRunner = useKeyedDebouncedSearch<SimpleAccount[]>({
  delay: 300,
  search: async (keyword, { signal }) => {
    const res = await adminAPI.accounts.list(
      1,
      20,
      {
        search: keyword,
        platform: 'anthropic',
      },
      { signal },
    )
    return res.items.map((account) => ({ id: account.id, name: account.name }))
  },
  onSuccess: (key, result) => {
    accountSearchResults[key] = result
  },
  onError: (key) => {
    accountSearchResults[key] = []
  },
})

function searchAccounts(rule: ModelRoutingRule) {
  const key = ruleKey(rule)
  accountSearchRunner.trigger(key, accountSearchKeyword[key] || '')
}

function onAccountSearchFocus(rule: ModelRoutingRule) {
  const key = ruleKey(rule)
  showAccountDropdown[key] = true
  if (!accountSearchResults[key]?.length) searchAccounts(rule)
}

function selectAccount(rule: ModelRoutingRule, account: SimpleAccount) {
  if (!rule.accounts.some(item => item.id === account.id)) rule.accounts.push(account)
  const key = ruleKey(rule)
  accountSearchKeyword[key] = ''
  showAccountDropdown[key] = false
}

function removeSelectedAccount(rule: ModelRoutingRule, accountId: number) {
  rule.accounts = rule.accounts.filter(account => account.id !== accountId)
}

function addRule() {
  rules.value = [...rules.value, { pattern: '', accounts: [] }]
}

function removeRule(rule: ModelRoutingRule) {
  const key = ruleKey(rule)
  accountSearchRunner.clearKey(key)
  delete accountSearchKeyword[key]
  delete accountSearchResults[key]
  delete showAccountDropdown[key]
  rules.value = rules.value.filter(item => item !== rule)
}

function handleClickOutside(event: MouseEvent) {
  if (event.target instanceof Element && event.target.closest('.account-search-container')) return
  for (const key of Object.keys(showAccountDropdown)) showAccountDropdown[key] = false
}

onMounted(() => document.addEventListener('click', handleClickOutside, true))
onUnmounted(() => document.removeEventListener('click', handleClickOutside, true))
</script>
