<template>
  <div
    v-if="!editing && recommended.length"
    class="flex w-full rounded-lg bg-gray-100 p-1 dark:bg-dark-700"
    role="group"
    :aria-label="t('keys.groupScope.aria')"
    data-test="key-group-scope"
  >
    <button
      v-for="option in groupScopeOptions"
      :key="option.value"
      type="button"
      class="min-w-0 flex-1 truncate rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
      :class="groupScope === option.value ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-500 dark:text-white' : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
      :aria-pressed="groupScope === option.value"
      :data-test="`key-group-scope-${option.value}`"
      @click="selectGroupScope(option.value)"
    >
      {{ option.label }}
    </button>
  </div>

  <fieldset v-if="!editing" data-tour="key-form-provider">
    <legend class="input-label">{{ t('keys.providerLabel') }}</legend>
    <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
      <label
        v-for="provider in createProviderOptions"
        :key="provider.value"
        class="relative min-w-0"
        :class="provider.count === 0 ? 'cursor-not-allowed' : 'cursor-pointer'"
      >
        <input
          type="radio"
          name="key-provider"
          :value="provider.value"
          :checked="createProvider === provider.value"
          :disabled="provider.count === 0"
          class="peer sr-only"
          @change="selectCreateProvider(provider.value)"
        />
        <span
          class="flex h-full flex-col items-center gap-2 rounded-xl border border-gray-200 bg-white px-2 py-3 text-center transition-colors peer-checked:border-primary-500 peer-checked:bg-primary-50/60 peer-checked:ring-1 peer-checked:ring-primary-500 peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-primary-500 peer-disabled:opacity-40 dark:border-dark-600 dark:bg-dark-800 dark:peer-checked:border-primary-500 dark:peer-checked:bg-primary-500/10"
          :class="provider.count > 0 && 'hover:border-primary-300 dark:hover:border-primary-700'"
        >
          <span class="flex h-8 items-center justify-center gap-1.5" aria-hidden="true">
            <span
              v-for="platform in KEY_GROUP_PROVIDER_ICONS[provider.value]"
              :key="platform"
              class="flex h-8 w-8 items-center justify-center rounded-lg"
              :class="platformBadgeLightClass(platform)"
            >
              <PlatformIcon :platform="platform" size="lg" />
            </span>
          </span>
          <span class="text-sm font-semibold text-gray-800 dark:text-gray-100">{{ provider.label }}</span>
        </span>
        <span
          v-if="createProvider === provider.value"
          class="absolute right-1.5 top-1.5 flex h-4 w-4 items-center justify-center rounded-full bg-primary-500 text-white"
          aria-hidden="true"
        >
          <Icon name="check" size="xs" :stroke-width="3" />
        </span>
      </label>
    </div>
    <p class="mt-2 text-xs leading-5 text-gray-500 dark:text-gray-400" aria-live="polite">
      {{ createScopedGroups.length === 0 ? t('common.noGroupsAvailable') : t(`keys.providerHints.${createProvider}`) }}
    </p>
  </fieldset>

  <div>
    <label class="input-label" for="key-form-group">{{ t('keys.groupLabel') }}</label>
    <Select
      :key="editing ? 'edit' : createProvider"
      id="key-form-group"
      :aria-label="t('keys.groupLabel')"
      v-model="groupId"
      :options="formGroupOptions"
      :placeholder="t('keys.selectGroup')"
      :empty-text="t('common.noGroupsAvailable')"
      :searchable="true"
      :search-placeholder="t('keys.searchGroup')"
      data-tour="key-form-group"
    >
      <template #selected="{ option }">
        <GroupBadge v-if="option" v-bind="(option as GroupOption).badge" class="max-w-full" />
        <span v-else class="text-gray-400">{{ t('keys.selectGroup') }}</span>
      </template>
      <template #option="{ option, selected }">
        <GroupOptionItem
          v-bind="(option as GroupOption).badge"
          :description="(option as GroupOption).description"
          :selected="selected"
        />
      </template>
    </Select>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from '@/components/common/GroupBadge.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Group, PublicSettings } from '@/types'
import { platformBadgeLightClass } from '@/utils/platformColors'
import { KEY_GROUP_PROVIDERS, KEY_GROUP_PROVIDER_ICONS, getKeyGroupProvider, type KeyGroupProvider } from '@/utils/keyGroupProviders'
import {
  keepSelectionInScope, pickRecommendedGroups, readStoredGroupScope,
  resolveGroupScope, storeGroupScope, type KeyGroupScope
} from '@/utils/recommendedGroups'
import { groupBadge } from './keyGroups'

const props = defineProps<{
  editing: boolean
  groups: Group[]
  rates: Record<number, number>
  publicSettings: PublicSettings | null
}>()
const groupId = defineModel<number | null>({ required: true })
const { t } = useI18n()

// Recommendations only narrow creation choices within the user's available groups.
const preferred = ref(readStoredGroupScope())
const recommended = computed(() => pickRecommendedGroups(props.groups, props.publicSettings?.key_recommended_group_ids))
const groupScope = computed(() => resolveGroupScope(preferred.value, recommended.value.length))
const createScopedGroups = computed(() => groupScope.value === 'recommended' ? recommended.value : props.groups)
const groupScopeOptions = computed(() => [
  { value: 'recommended', label: props.publicSettings?.key_recommended_label?.trim() || t('keys.groupScope.recommendedDefault') },
  { value: 'all', label: t('keys.groupScope.all') }
] as const)

function selectGroupScope(scope: KeyGroupScope) {
  if (scope === groupScope.value) return
  preferred.value = scope
  storeGroupScope(scope)
}

const createProvider = ref<KeyGroupProvider>('anthropic')
const createProviderOptions = computed(() => KEY_GROUP_PROVIDERS.map(value => ({
  value,
  label: t(`keys.providers.${value}`),
  count: createScopedGroups.value.filter(group => getKeyGroupProvider(group.platform) === value).length
})))
const visibleGroups = computed(() => props.editing ? props.groups : createScopedGroups.value.filter(
  group => getKeyGroupProvider(group.platform) === createProvider.value
))
const formGroupOptions = computed(() => visibleGroups.value.map(group => ({
  value: group.id,
  label: group.name,
  description: group.description,
  badge: groupBadge(group, props.rates)
})))
type GroupOption = (typeof formGroupOptions.value)[number]

function selectCreateProvider(provider: KeyGroupProvider) {
  if (provider === createProvider.value) return
  createProvider.value = provider
  groupId.value = null
}

// Groups and public settings can arrive in either order while the dialog is open.
watch(createProviderOptions, providers => {
  if (props.editing) return
  if (!providers.some(option => option.value === createProvider.value && option.count > 0)) {
    selectCreateProvider(providers.find(option => option.count > 0)?.value ?? 'anthropic')
  }
  groupId.value = keepSelectionInScope(groupId.value, visibleGroups.value)
}, { immediate: true })
</script>
