<template>
  <!-- 窄屏两列网格铺满宽度，sm 起恢复单行流式排布 -->
  <div class="grid w-full grid-cols-2 gap-3 sm:flex sm:w-auto sm:flex-wrap sm:items-center">
    <SearchInput
      :model-value="searchQuery"
      :placeholder="t('admin.accounts.searchAccounts')"
      class="col-span-2 sm:w-52"
      @update:model-value="$emit('update:searchQuery', $event)"
      @search="$emit('change')"
    />
    <Select
      v-for="field in fields"
      :key="field.key"
      :model-value="filters[field.key]"
      :class="field.width"
      class="min-w-0"
      :options="field.options"
      @update:model-value="updateFilter(field.key, $event)"
      @change="$emit('change')"
    />
    <slot name="after-group" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import { CONCRETE_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { AdminGroup } from '@/types'

type FilterValue = string | number | boolean | null
type Filters = Record<string, FilterValue>
const props = defineProps<{ searchQuery: string, filters: Filters, groups?: AdminGroup[] }>()
const emit = defineEmits<{
  'update:searchQuery': [search: string]
  'update:filters': [filters: Filters]
  change: []
}>()
const { t } = useI18n()

function updateFilter(key: string, value: FilterValue) {
  emit('update:filters', { ...props.filters, [key]: value })
}

const platformOptions = computed(() => [{ value: '', label: t('admin.accounts.allPlatforms') }, ...CONCRETE_PLATFORM_OPTIONS])
const typeOptions = computed(() => [
  { value: '', label: t('admin.accounts.allTypes') },
  { value: 'oauth', label: t('admin.accounts.oauthType') },
  { value: 'setup-token', label: t('admin.accounts.setupToken') },
  { value: 'apikey', label: t('admin.accounts.apiKey') },
  { value: 'bedrock', label: 'AWS Bedrock' }
])
const statusOptions = computed(() => [
  { value: '', label: t('admin.accounts.allStatus') },
  { value: 'active', label: t('admin.accounts.status.active') },
  { value: 'inactive', label: t('admin.accounts.status.inactive') },
  { value: 'error', label: t('admin.accounts.status.error') },
  { value: 'rate_limited', label: t('admin.accounts.status.rateLimited') },
  { value: 'temp_unschedulable', label: t('admin.accounts.status.tempUnschedulable') },
  { value: 'unschedulable', label: t('admin.accounts.status.unschedulable') }
])
const privacyOptions = computed(() => [
  { value: '', label: t('admin.accounts.allPrivacyModes') },
  { value: '__unset__', label: t('admin.accounts.privacyUnset') },
  { value: 'training_off', label: 'Privacy' },
  { value: 'training_set_cf_blocked', label: 'CF' },
  { value: 'training_set_failed', label: 'Fail' }
])
const groupOptions = computed(() => [
  { value: '', label: t('admin.accounts.allGroups') },
  { value: 'ungrouped', label: t('admin.accounts.ungroupedGroup') },
  ...(props.groups || []).map(g => ({ value: String(g.id), label: g.name }))
])

const fields = computed(() => [
  { key: 'platform', options: platformOptions.value, width: 'sm:w-40' },
  { key: 'type', options: typeOptions.value, width: 'sm:w-40' },
  { key: 'status', options: statusOptions.value, width: 'sm:w-40' },
  { key: 'privacy_mode', options: privacyOptions.value, width: 'sm:w-48' },
  { key: 'group', options: groupOptions.value, width: 'col-span-2 sm:w-40' }
])
</script>
