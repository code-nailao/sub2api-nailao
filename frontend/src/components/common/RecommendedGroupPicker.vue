<template>
  <div data-test="recommended-group-picker">
    <div class="mb-2 flex items-center justify-between">
      <label class="input-label mb-0">{{ t('admin.users.groups') }}</label>
      <span class="text-xs text-gray-400">{{ t('common.selectedCount', { count: selected.size }) }}</span>
    </div>
    <div class="overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800">
      <div class="flex items-center gap-2 border-b border-gray-100 px-4 py-2.5 dark:border-dark-700">
        <Icon name="search" size="sm" class="shrink-0 text-gray-400" />
        <input
          v-model="searchText"
          type="text"
          :placeholder="t('common.searchPlaceholder')"
          class="flex-1 bg-transparent text-sm text-gray-900 placeholder:text-gray-400 focus:outline-none dark:text-gray-100 dark:placeholder:text-dark-400"
        />
      </div>
      <ul class="max-h-96 divide-y divide-gray-100 overflow-y-auto dark:divide-dark-700">
        <li v-for="group in visibleGroups" :key="group.id">
          <label class="flex cursor-pointer items-center gap-3 px-4 py-2.5 transition-colors hover:bg-gray-50 dark:hover:bg-dark-700/50">
            <input
              type="checkbox"
              :checked="selected.has(group.id)"
              class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-500 focus:ring-primary-500 dark:border-dark-500"
              @change="toggle(group.id, ($event.target as HTMLInputElement).checked)"
            />
            <span class="w-6 shrink-0 text-right text-xs tabular-nums text-gray-400">{{ positionById.get(group.id) }}</span>
            <GroupBadge
              :name="group.name"
              :platform="group.platform"
              :subscription-type="group.subscription_type || undefined"
              :rate-multiplier="group.rate_multiplier == null ? undefined : group.rate_multiplier"
              class="shrink-0"
            />
            <span v-if="group.description" class="min-w-0 flex-1 truncate text-xs text-gray-400">{{ group.description }}</span>
          </label>
        </li>
        <li v-if="visibleGroups.length === 0" class="px-4 py-6 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('common.noGroupsAvailable') }}
        </li>
      </ul>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from './GroupBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Group } from '@/types'
import { sortGroupsByAdminOrder } from '@/utils/recommendedGroups'

// Multi-select used only by the recommended-groups setting: one roomy column that follows
// the group-management order, with that position shown on every row.
interface Props {
  modelValue: number[]
  groups: (Group & { sort_order?: number })[]
}

const props = defineProps<Props>()
const emit = defineEmits<{
  'update:modelValue': [value: number[]]
}>()

const { t } = useI18n()
const searchText = ref('')

// Keep an internal copy so several quick ticks in one tick do not overwrite each other
// while the parent has not yet passed the new value back down.
const selected = ref(new Set<number>(props.modelValue))
watch(
  () => props.modelValue,
  (value) => {
    selected.value = new Set(value)
  },
  { deep: true }
)

const ordered = computed(() => sortGroupsByAdminOrder(props.groups))
const positionById = computed(
  () => new Map(ordered.value.map((group, index) => [group.id, index + 1] as [number, number]))
)
const visibleGroups = computed(() => {
  const query = searchText.value.trim().toLowerCase()
  if (!query) return ordered.value
  return ordered.value.filter(
    (group) => group.name.toLowerCase().includes(query) || group.description?.toLowerCase().includes(query)
  )
})

function toggle(id: number, checked: boolean) {
  const next = new Set(selected.value)
  if (checked) next.add(id)
  else next.delete(id)
  selected.value = next
  emit('update:modelValue', [...next])
}
</script>
