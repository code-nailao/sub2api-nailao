<template>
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
            <span v-if="provider.hub" class="flex size-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <ModelHubIcon :icon="provider.hub.icon" class="size-5" />
            </span>
            <span
              v-for="platform in provider.icons"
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
    <div class="mt-2 grid grid-cols-1 text-xs leading-5 text-gray-500 dark:text-gray-400">
      <p class="col-start-1 row-start-1" aria-live="polite">
        {{ providerHint }}
      </p>
      <!-- A scope change can switch providers. Reserve room for every hint at the current width. -->
      <template v-if="recommended.length">
        <span
          v-for="hint in providerHintKeys"
          :key="hint"
          aria-hidden="true"
          class="invisible col-start-1 row-start-1"
        >{{ t(hint) }}</span>
      </template>
    </div>
  </fieldset>

  <div ref="field">
    <div
      v-if="!editing && recommended.length"
      class="mb-3 grid grid-cols-2 gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-700"
      role="group"
      :aria-label="t('keys.groupScope.aria')"
      data-test="key-group-scope"
    >
      <button
        v-for="option in groupScopeOptions"
        :key="option.value"
        type="button"
        class="min-h-11 min-w-0 rounded-md px-2 py-1.5 text-sm font-medium [overflow-wrap:anywhere] focus-visible:outline-2 focus-visible:outline-primary-500 motion-safe:transition-[background-color,color,box-shadow] sm:min-h-8 sm:px-3"
        :class="groupScope === option.value ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-500 dark:text-white' : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
        :aria-pressed="groupScope === option.value"
        :data-test="`key-group-scope-${option.value}`"
        @click="selectGroupScope(option.value)"
      >
        {{ option.label }}
      </button>
    </div>
    <div class="mb-2 flex items-center justify-between gap-2">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300" for="key-form-group">{{ t('keys.groupLabel') }}</label>
      <div class="flex items-center gap-2">
        <label class="cursor-pointer text-sm text-default" for="key-routing-switch">{{ t('keys.routing.label') }}</label>
        <Toggle
          id="key-routing-switch"
          class="motion-reduce:[&_*]:transition-none"
          :model-value="routing.smart"
          :disabled="hubSelected"
          :aria-describedby="hubSelected ? 'key-hub-hint' : routing.smart ? 'key-routing-hint' : undefined"
          data-test="key-smart-routing"
          @update:model-value="toggleRouting"
        />
      </div>
    </div>

    <Transition
      :css="false"
      @enter="expandHeight"
      @leave="collapseHeight"
      @enter-cancelled="cancelDisclosure"
      @leave-cancelled="cancelDisclosure"
    >
      <div v-if="routing.smart" class="space-y-2.5 pb-2.5" data-test="smart-routing-editor">
        <p id="key-routing-hint" class="text-xs leading-5 text-muted">
          {{ t('keys.routing.choice') }} {{ t('keys.routing.fallback') }}
          <span class="font-medium text-default">{{ t('keys.routing.billing') }}</span>
        </p>
        <KeyRoutingList
          :ids="routing.ids"
          :groups="eligible"
          :rates="rates"
          @change="setIds"
        />
        <div
          v-if="editing"
          role="group"
          :aria-label="t('keys.providerLabel')"
          class="grid grid-cols-2 gap-1 rounded-lg bg-elevated p-1 sm:grid-cols-4"
        >
          <button
            v-for="provider in createProviderOptions"
            :key="provider.value"
            type="button"
            class="min-w-0 truncate rounded-md px-2 py-1.5 text-xs font-medium focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-40"
            :class="createProvider === provider.value ? 'bg-default text-highlighted shadow-sm' : 'text-muted hover:text-default'"
            :aria-pressed="createProvider === provider.value"
            :disabled="!provider.count"
            :data-provider="provider.value"
            @click="selectCreateProvider(provider.value)"
          >
            {{ provider.label }}
          </button>
        </div>
      </div>
    </Transition>
    <KeyRoutingPicker
      v-if="routing.smart && primaryId !== null"
      :key="createProvider"
      :ids="routing.ids"
      :groups="visibleGroups"
      :rates="rates"
      @change="setIds"
    />
    <Select
      v-else
      :key="editing && !routing.smart ? 'edit' : createProvider"
      id="key-form-group"
      :aria-label="routing.smart ? t('keys.routing.addPrimary') : t('keys.groupLabel')"
      :aria-describedby="routing.smart || routeError ? 'key-routing-status' : undefined"
      :model-value="routing.smart ? null : primaryId"
      :options="formGroupOptions"
      :placeholder="routing.smart ? t('keys.routing.addPrimary') : t('keys.selectGroup')"
      :empty-text="t('common.noGroupsAvailable')"
      :searchable="true"
      :search-placeholder="t('keys.searchGroup')"
      data-tour="key-form-group"
      :data-test="routing.smart ? 'smart-route-pick-primary' : undefined"
      @update:model-value="selectGroup"
    >
      <template #selected="{ option }">
        <GroupBadge v-if="option" v-bind="(option as GroupOption).badge" class="max-w-full" />
        <span v-else class="text-muted">{{ routing.smart ? t('keys.routing.addPrimary') : t('keys.selectGroup') }}</span>
      </template>
      <template #option="{ option, selected, keyboardFocused }">
        <KeyGroupOption
          :group="(option as GroupOption).group"
          :rates="rates"
          :selected="selected"
          :keyboard-focused="keyboardFocused"
        />
      </template>
    </Select>
    <p v-if="hubSelected" id="key-hub-hint" role="status" class="mt-1.5 text-xs leading-5 text-muted">
      {{ t('keys.modelHub.hint') }}
    </p>
    <div
      v-if="routing.smart || routeError"
      id="key-routing-status"
      tabindex="-1"
      class="mt-1.5 flex items-start justify-between gap-2 rounded text-xs leading-5 text-muted focus-visible:ring-2 focus-visible:ring-primary"
      role="status"
    >
      <span :class="routeError && routeError !== 'keys.routing.minimum' && 'text-error'">
        {{ routeError ? t(routeError, { max: MAX_ROUTE_GROUPS }) : t('keys.routing.order') }}
      </span>
      <span v-if="routing.smart" class="shrink-0 tabular-nums">{{ routing.ids.length }} / {{ MAX_ROUTE_GROUPS }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ModelHubIcon from '../../../../../extensions/sources-ui/model-plaza/ModelHubIcon.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import KeyGroupOption from './KeyGroupOption.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { cancelDisclosure, collapseHeight, expandHeight } from '@/features/sources/key-settings/disclosureMotion'
import Icon from '@/components/icons/Icon.vue'
import type { Group, PublicSettings } from '@/types'
import { platformBadgeLightClass } from '@/utils/platformColors'
import { KEY_GROUP_PROVIDERS, KEY_GROUP_PROVIDER_ICONS, getKeyGroupProvider, type KeyGroupProvider } from '@/utils/keyGroupProviders'
import {
  keepSelectionInScope, pickRecommendedGroups, readStoredGroupScope,
  resolveGroupScope, storeGroupScope, type KeyGroupScope
} from '@/utils/recommendedGroups'
import { groupBadge } from './keyGroups'
import KeyRoutingList from './KeyRoutingList.vue'
import KeyRoutingPicker from './KeyRoutingPicker.vue'
import { canRoute, MAX_ROUTE_GROUPS, type KeyRouting } from './keyRouting'

const props = defineProps<{
  editing: boolean
  routeError: string
  groups: Group[]
  rates: Record<number, number>
  publicSettings: PublicSettings | null
}>()
const field = ref<HTMLElement>()
const routing = defineModel<KeyRouting>({ required: true })
const primaryId = computed(() => routing.value.ids[0] ?? null)
const primaryGroup = computed(() => props.groups.find(group => group.id === primaryId.value))
const hubSelected = computed(() => !routing.value.smart && !!primaryGroup.value?.model_hub)
const eligible = computed(() => props.groups.filter(canRoute))
const groupPool = computed(() => routing.value.smart ? eligible.value : props.groups)
const { t } = useI18n()

// Recommendations only narrow creation choices within the user's available groups.
const preferred = ref(readStoredGroupScope())
const recommended = computed(() => pickRecommendedGroups(groupPool.value, props.publicSettings?.key_recommended_group_ids))
const groupScope = computed(() => resolveGroupScope(preferred.value, recommended.value.length))
const createScopedGroups = computed(() => !props.editing && groupScope.value === 'recommended' ? recommended.value : groupPool.value)
const groupScopeOptions = computed(() => [
  { value: 'recommended', label: props.publicSettings?.key_recommended_label?.trim() || t('keys.groupScope.recommendedDefault') },
  { value: 'all', label: t('keys.groupScope.all') }
] as const)

function selectGroupScope(scope: KeyGroupScope) {
  if (scope === groupScope.value) return
  preferred.value = scope
  storeGroupScope(scope)
}

function providerOf(group: Group): KeyGroupProvider {
  return group.model_hub ? 'other' : getKeyGroupProvider(group.platform)
}

const createProvider = ref<KeyGroupProvider>(primaryGroup.value ? providerOf(primaryGroup.value) : 'anthropic')
const providerHintKeys = computed(() => [
  'keys.routing.providerHint',
  ...(props.groups.some(group => group.model_hub) ? ['keys.modelHub.providerHint'] : []),
  ...KEY_GROUP_PROVIDERS.map(provider => `keys.providerHints.${provider}`)
])
const createProviderOptions = computed(() => KEY_GROUP_PROVIDERS.map(value => {
  const groups = createScopedGroups.value.filter(group => providerOf(group) === value)
  const hub = groups.find(group => group.model_hub)?.model_hub
  // Keep the original two-icon layout. When a hub is the only option,
  // avoid showing an unrelated provider next to it.
  const icons = hub
    ? groups.filter(group => !group.model_hub).slice(0, 1).map(group => group.platform)
    : KEY_GROUP_PROVIDER_ICONS[value]
  return { value, label: t(`keys.providers.${value}`), count: groups.length, hub, icons }
}))
const providerHint = computed(() => {
  if (!createScopedGroups.value.length) return t('common.noGroupsAvailable')
  if (routing.value.smart) return t('keys.routing.providerHint')
  if (createProviderOptions.value.some(option => option.value === createProvider.value && option.hub)) {
    return t('keys.modelHub.providerHint')
  }
  return t(`keys.providerHints.${createProvider.value}`)
})
const visibleGroups = computed(() => props.editing && !routing.value.smart ? props.groups : createScopedGroups.value.filter(
  group => providerOf(group) === createProvider.value &&
    (!routing.value.smart || group.id !== primaryId.value)
))
const formGroupOptions = computed(() => visibleGroups.value.map(group => ({
  value: group.id,
  label: group.name,
  group,
  description: group.description,
  badge: groupBadge(group, props.rates)
})))
type GroupOption = (typeof formGroupOptions.value)[number]

function selectCreateProvider(provider: KeyGroupProvider) {
  if (provider === createProvider.value) return
  createProvider.value = provider
  if (!routing.value.smart) setIds([])
}

function setIds(ids: number[]) {
  routing.value = { smart: routing.value.smart, ids }
}

async function selectGroup(value: number | string | boolean | null) {
  if (typeof value !== 'number' || !visibleGroups.value.some(group => group.id === value)) return
  if (routing.value.smart && primaryId.value !== null) return
  setIds([value])
  if (!routing.value.smart) return
  // The primary selector is replaced by the candidate picker.
  await nextTick()
  const target = field.value?.querySelector<HTMLElement>('#key-form-group')
  target?.focus({ preventScroll: true })
  target?.scrollIntoView?.({ block: 'nearest' })
}

function toggleRouting(smart: boolean) {
  const primary = primaryGroup.value
  if (primary) {
    if (smart && primary.model_hub) return
    createProvider.value = providerOf(primary)
    // Returning to a single group must show the primary, even if the last
    // provider or recommendation filter was for a different candidate.
    if (!smart && !props.publicSettings?.key_recommended_group_ids?.includes(primary.id)) {
      preferred.value = 'all'
    }
  }
  routing.value = { ...routing.value, smart }
}

// Groups and public settings can arrive in either order while the dialog is open.
watch(createProviderOptions, providers => {
  if (props.editing && !routing.value.smart) return
  if (!providers.some(option => option.value === createProvider.value && option.count > 0)) {
    selectCreateProvider(providers.find(option => option.count > 0)?.value ?? 'anthropic')
  }
  if (!routing.value.smart && primaryId.value !== keepSelectionInScope(primaryId.value, visibleGroups.value)) {
    setIds([])
  }
}, { immediate: true })
</script>
