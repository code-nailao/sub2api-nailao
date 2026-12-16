<template>
  <div class="console-toolbar flex min-w-0 flex-wrap items-center gap-3">
    <div :class="$slots.actions || $slots['before-refresh'] ? 'flex min-w-0 max-w-full flex-auto flex-wrap items-center gap-3' : 'contents'">
      <SearchInput
        v-if="searchPlaceholder"
        :model-value="search"
        :placeholder="searchPlaceholder"
        class="min-w-0 sm:w-64"
        @update:model-value="$emit('update:search', $event)"
        @search="$emit('search')"
      />
      <slot />
    </div>
    <div
      class="flex min-w-0 flex-wrap items-center gap-2 sm:ml-auto sm:justify-end"
      :class="{ 'w-full sm:w-auto': $slots.actions || $slots['before-refresh'] }"
    >
      <slot name="before-refresh" />
      <SourcesAdminRefreshButton :loading="loading" @refresh="$emit('refresh')" />
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
import SearchInput from '@/components/common/SearchInput.vue'
import SourcesAdminRefreshButton from './SourcesAdminRefreshButton.vue'

withDefaults(defineProps<{
  loading: boolean
  search?: string
  searchPlaceholder?: string
}>(), { search: '' })

defineEmits<{
  'update:search': [value: string]
  search: []
  refresh: []
}>()
</script>
