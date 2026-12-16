<template>
  <div v-if="compact" class="dashboard-notice pointer-events-none flex h-6 min-w-0 items-center justify-center" role="alert">
    <button
      type="button"
      class="pointer-events-auto flex h-full min-w-0 max-w-full items-center gap-1 rounded-md bg-red-50 px-2 text-xs text-red-700 hover:bg-red-100 dark:bg-red-950 dark:text-red-300 dark:hover:bg-red-900"
      :title="description"
      :aria-label="`${t('dashboard.retry')} — ${description}`"
      @click="$emit('retry')"
    >
      <Icon name="exclamationCircle" size="xs" class="shrink-0" aria-hidden="true" />
      <span class="truncate">
        <span :class="{ 'notice-context': retained }">{{ message }}</span>
        <template v-if="retained">
          <span class="notice-long">{{ t('dashboard.showingPrevious') }}</span>
          <span class="notice-short" aria-hidden="true">{{ t('dashboard.previousShort') }}</span>
        </template>
      </span>
      <span class="shrink-0 font-medium underline underline-offset-2">{{ t('dashboard.retry') }}</span>
    </button>
  </div>
  <div v-else role="alert" class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-red-50 px-4 py-2 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">
    <span>{{ description }}</span>
    <button type="button" class="min-h-8 font-medium underline underline-offset-2" @click="$emit('retry')">
      {{ t('dashboard.retry') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ message: string; retained: boolean; compact?: boolean }>()
defineEmits<{ retry: [] }>()
const { t } = useI18n()
const description = computed(() => props.retained ? `${props.message} ${t('dashboard.showingPrevious')}` : props.message)
</script>

<style scoped>
/* Fit the alert into the existing gap or header without adding another row. */
.dashboard-notice { container-type: inline-size; }
.notice-short { display: none; }
.notice-context { margin-inline-end: .25rem; }
@container (width < 34rem) {
  .notice-context { display: none; }
}
@container (width < 17rem) {
  .notice-long { display: none; }
  .notice-short { display: inline; }
}
</style>
