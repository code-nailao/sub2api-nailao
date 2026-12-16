<template>
  <EmptyState
    class="max-sm:gap-4 max-sm:p-0"
    :title="filtered ? t('empty.noData') : title"
    :description="filtered ? undefined : description"
    :action-text="filtered ? undefined : actionText"
    @action="$emit('action')"
  />
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import EmptyState from '@/components/common/EmptyState.vue'

defineProps<{
  filtered: boolean
  title: string
  description: string
  actionText: string
}>()
defineEmits<{ action: [] }>()
const { t } = useI18n()
</script>
