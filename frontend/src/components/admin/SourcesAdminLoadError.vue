<template>
  <div class="flex min-w-0 flex-wrap items-center justify-between gap-3 p-4">
    <p role="alert" class="min-w-0 break-words text-sm text-red-600 dark:text-red-400">{{ message }}</p>
    <UButton type="button" color="neutral" variant="outline" class="min-h-[var(--su-control-height)] rounded-[var(--su-control-radius)]" @click="$emit('retry')">
      <Icon name="refresh" size="sm" aria-hidden="true" />
      {{ t('admin.dashboard.retry') }}
    </UButton>
  </div>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ message: string }>()
defineEmits<{ retry: [] }>()
const { t } = useI18n()
</script>
