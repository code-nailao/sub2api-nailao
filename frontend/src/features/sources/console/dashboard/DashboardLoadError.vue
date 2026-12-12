<template>
  <div role="alert" class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-red-50 px-4 py-2 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">
    <span>{{ message }} <template v-if="retained">{{ t('dashboard.showingPrevious') }}</template></span>
    <button type="button" class="min-h-8 font-medium underline underline-offset-2" @click="$emit('retry')">
      {{ t('dashboard.retry') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ message: string; retained: boolean }>()
defineEmits<{ retry: [] }>()
const { t } = useI18n()
</script>
