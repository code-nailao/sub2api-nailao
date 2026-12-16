<script setup lang="ts">
import EmptyState from '@/components/common/EmptyState.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import { useInvoiceI18n } from './messages'

defineProps<{ pending: boolean, failed: boolean, title: string }>()
defineEmits<{ retry: [] }>()
const { t: copyText } = useInvoiceI18n()
</script>

<template>
  <div class="iv-list-state">
    <EmptyState v-if="failed" :title="copyText('loadError')" :action-text="copyText('retry')"
      :action-icon="false" @action="$emit('retry')" />
    <div v-else-if="pending" class="console-placeholder flex flex-col items-center gap-5" aria-hidden="true">
      <Skeleton width="80px" height="80px" class="animate-none" />
      <Skeleton width="144px" height="16px" class="animate-none" />
    </div>
    <EmptyState v-else :title="title" />
  </div>
</template>
