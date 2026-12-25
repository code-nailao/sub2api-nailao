<script setup lang="ts">
import Pagination from '@/components/common/Pagination.vue'
import type { SitePage } from './api'

defineProps<{
  result: Pick<SitePage<unknown>, 'page' | 'page_size' | 'total'>
  sizeOptions?: number[]
}>()
const emit = defineEmits<{ page: [number]; size: [number] }>()
</script>

<template>
  <Pagination
    v-if="result.total > result.page_size || sizeOptions"
    :page="result.page"
    :page-size="result.page_size"
    :total="result.total"
    :page-size-options="sizeOptions"
    :show-page-size-selector="Boolean(sizeOptions)"
    :show-jump="false"
    @update:page="emit('page', $event)"
    @update:page-size="emit('size', $event)"
  />
</template>
