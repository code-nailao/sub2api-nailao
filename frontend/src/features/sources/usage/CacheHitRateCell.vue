<template>
  <div class="cache-hit-rate-cell whitespace-nowrap text-xs tabular-nums">
    <div
      data-testid="cache-hit-rate"
      class="flex items-center gap-1"
      :class="cacheHitRate === null ? 'text-gray-400 dark:text-gray-500' : 'text-blue-600 dark:text-blue-400'"
    >
      <Icon name="database" size="xs" class="shrink-0" aria-hidden="true" />
      <span>{{ t('usage.performanceCache') }}: {{ cacheHitRate === null ? '-' : `${cacheHitRate}%` }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { cacheHitPercent, type PromptTokens } from './cacheHitRate'

const props = defineProps<{ usage: PromptTokens }>()
const { t } = useI18n()
const cacheHitRate = computed(() => cacheHitPercent(props.usage)?.toFixed(1) ?? null)
</script>
