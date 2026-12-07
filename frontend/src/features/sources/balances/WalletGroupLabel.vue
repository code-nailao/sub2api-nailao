<template>
  <div class="flex min-w-0 items-center gap-2 text-xs font-semibold text-gray-600 dark:text-dark-300" data-testid="wallet-group-label">
    <PlatformIcon v-if="platform" :platform="platform" size="sm" class="shrink-0" />
    <span class="min-w-0 break-words">{{ label }}</span>
    <span class="shrink-0 rounded-full bg-gray-100 px-1.5 py-0.5 text-[11px] tabular-nums text-gray-500 dark:bg-dark-700 dark:text-dark-400">{{ count }}</span>
  </div>
</template>

<script setup lang="ts">
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import type { GroupPlatform } from '@/types'

defineProps<{ label: string; count: number; platform?: GroupPlatform }>()
</script>
