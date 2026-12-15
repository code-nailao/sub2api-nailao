<template>
  <span
    class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium"
    :class="[icon ? 'gap-1.5' : 'gap-1', colors[platform] ?? defaultColor]"
  >
    <PlatformIcon v-if="icon" :platform="platform" size="xs" />
    {{ t('admin.groups.platforms.' + platform, platformLabel(platform)) }}
  </span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { platformLabel } from '@/utils/platformColors'
import type { GroupPlatform } from '@/types'

defineProps<{ platform: GroupPlatform; icon?: boolean }>()
const { t } = useI18n()
const defaultColor = 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-400'
const colors: Partial<Record<GroupPlatform, string>> = {
  anthropic: 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-400',
  openai: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400',
  antigravity: 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400',
  grok: 'bg-zinc-200 text-zinc-800 dark:bg-zinc-700 dark:text-zinc-100',
  kimi: 'bg-pink-100 text-pink-700 dark:bg-pink-900/30 dark:text-pink-400',
  zhipu: 'bg-indigo-100 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-400',
  deepseek: 'bg-teal-100 text-teal-700 dark:bg-teal-900/30 dark:text-teal-400',
  minimax: 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-400',
  opencode_go: 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300',
  ollama_cloud: 'bg-stone-100 text-stone-800 dark:bg-stone-900/30 dark:text-stone-300',
}
</script>
