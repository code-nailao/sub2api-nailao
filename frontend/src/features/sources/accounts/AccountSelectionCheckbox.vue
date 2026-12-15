<template>
  <input
    type="checkbox"
    class="cursor-pointer rounded border-gray-300 text-primary-600 focus:ring-primary-500"
    :class="{ 'h-4 w-4': !row }"
    :aria-label="row ? t('common.selectOption') + ' ' + row.name : t('common.selectAll')"
    :checked="row ? selection.isSelected(row.id) : selection.allVisibleSelected.value"
    :indeterminate="partial"
    @click="!row && $event.stopPropagation()"
    @change="toggle"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountListItem } from '@/types'
import type { AccountList } from './useAccountList'

// Read selection inside the checkbox so drag selection never invalidates all
// the table's usage, balance and quick-edit slots.
const { row, selection, rows } = defineProps<{
  row?: AccountListItem
  rows?: AccountListItem[]
  selection: AccountList['selection']
}>()
const { t } = useI18n()
const partial = computed(() =>
  !row && !selection.allVisibleSelected.value && !!rows?.some(item => selection.isSelected(item.id))
)

function toggle(event: Event) {
  if (row) selection.toggle(row.id)
  else selection.toggleVisible((event.target as HTMLInputElement).checked)
}
</script>
