<template>
  <div class="flex min-w-0 flex-col gap-3">
    <div class="grid min-w-0 grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-center">
      <SearchInput
        :model-value="filters.search"
        @update:model-value="filters = { ...filters, search: $event }"
        :placeholder="t('keys.searchPlaceholder')"
        class="col-span-2 w-full sm:w-64"
        @search="emit('change')"
      />
      <Select
        :model-value="filters.groupId"
        :aria-label="t('keys.group')"
        class="min-w-0 sm:w-40"
        :options="groupFilterOptions"
        @update:model-value="changeGroup"
      />
      <Select
        :model-value="filters.status"
        :aria-label="t('common.status')"
        class="min-w-0 sm:w-40"
        :options="statusFilterOptions"
        @update:model-value="changeStatus"
      />
    </div>
    <EndpointPopover
      v-if="publicSettings?.api_base_url || publicSettings?.custom_endpoints?.length"
      :api-base-url="publicSettings.api_base_url || ''"
      :custom-endpoints="publicSettings.custom_endpoints || []"
    />
    <div v-if="selectedCount" class="flex flex-wrap items-center gap-3 text-sm">
      <span class="text-gray-600 dark:text-gray-300" aria-live="polite">
        {{ t('keys.bulkEdit.selectedCount', { count: selectedCount }) }}
      </span>
      <button
        type="button"
        class="btn btn-primary btn-sm"
        :disabled="loading"
        data-test="bulk-edit-keys"
        @click="emit('bulkEdit')"
      >
        {{ t('keys.bulkEdit.title') }}
      </button>
      <button type="button" class="btn btn-secondary btn-sm" @click="emit('clear')">
        {{ t('keys.bulkEdit.clearSelection') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import EndpointPopover from '@/components/keys/EndpointPopover.vue'
import type { Group, PublicSettings } from '@/types'
import type { KeyFilters } from './useKeyList'

const filters = defineModel<KeyFilters>('filters', { required: true })
const props = defineProps<{
  groups: Group[]
  publicSettings: PublicSettings | null
  selectedCount: number
  loading: boolean
}>()
const emit = defineEmits<{
  change: []
  bulkEdit: []
  clear: []
}>()
const { t } = useI18n()
const groupFilterOptions = computed(() => [
  { value: '', label: t('keys.allGroups') },
  { value: 0, label: t('keys.noGroup') },
  ...props.groups.map(group => ({ value: group.id, label: group.name }))
])
const statusFilterOptions = computed(() => [
  { value: '', label: t('keys.allStatus') },
  ...['active', 'inactive', 'quota_exhausted', 'expired'].map(value => ({
    value, label: t(`keys.status.${value}`)
  }))
])

function changeGroup(value: string | number | boolean | null) {
  if (typeof value !== 'number' && typeof value !== 'string') return
  filters.value = { ...filters.value, groupId: value }
  emit('change')
}

function changeStatus(value: string | number | boolean | null) {
  if (typeof value !== 'string') return
  filters.value = { ...filters.value, status: value }
  emit('change')
}
</script>
