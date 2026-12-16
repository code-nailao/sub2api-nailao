<template>
  <div class="min-w-0 overflow-x-auto border-b border-gray-200 dark:border-dark-700">
    <nav
      class="-mb-px flex min-w-max gap-4"
      :class="label === 'Client' && 'sm:gap-6'"
      :aria-label="label"
      @keydown="navigateOptions"
    >
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        :aria-pressed="active === tab.id"
        :tabindex="active === tab.id ? 0 : -1"
        class="flex items-center gap-2 whitespace-nowrap border-b-2 px-1 py-2.5 text-sm font-medium transition-colors focus-visible:outline-offset-[-2px]"
        :class="active === tab.id
          ? 'border-primary-500 text-primary-600 dark:text-primary-400'
          : 'border-transparent text-gray-500 hover:border-gray-300 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-300'"
        @click="active = tab.id"
      >
        <svg v-if="tab.icon === 'apple' || tab.icon === 'windows'" viewBox="0 0 24 24" class="h-4 w-4" fill="currentColor" aria-hidden="true">
          <path :d="platformIcons[tab.icon]" />
        </svg>
        <Icon v-else :name="tab.icon" size="sm" aria-hidden="true" />
        {{ tab.label }}
      </button>
    </nav>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { navigateOptions, type GuideTab } from './useGuideTabs'

const active = defineModel<string>({ required: true })
defineProps<{ tabs: GuideTab[]; label: string }>()
const platformIcons = {
  apple: 'M18.71 19.5c-.83 1.24-1.71 2.45-3.05 2.47-1.34.03-1.77-.79-3.29-.79-1.53 0-2 .77-3.27.82-1.31.05-2.3-1.32-3.14-2.53C4.25 17 2.94 12.45 4.7 9.39c.87-1.52 2.43-2.48 4.12-2.51 1.28-.02 2.5.87 3.29.87.78 0 2.26-1.07 3.81-.91.65.03 2.47.26 3.64 1.98-.09.06-2.17 1.28-2.15 3.81.03 3.02 2.65 4.03 2.68 4.04-.03.07-.42 1.44-1.38 2.83M13 3.5c.73-.83 1.94-1.46 2.94-1.5.13 1.17-.34 2.35-1.04 3.19-.69.85-1.83 1.51-2.95 1.42-.15-1.15.41-2.35 1.05-3.11z',
  windows: 'M3 12V6.75l6-1.32v6.48L3 12zm17-9v8.75l-10 .15V5.21L20 3zM3 13l6 .09v6.81l-6-1.15V13zm7 .25l10 .15V21l-10-1.91v-5.84z'
}
</script>
