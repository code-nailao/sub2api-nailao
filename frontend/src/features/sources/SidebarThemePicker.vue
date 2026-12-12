<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { palettes, useAppearance } from './useAppearance'

const { t } = useI18n()
const { color, mode, setMode, setColor, storageAvailable } = useAppearance()
const modes = [
  { key: 'light', icon: 'sun', label: 'nav.appearanceLight' },
  { key: 'dark', icon: 'moon', label: 'nav.appearanceDark' },
  { key: 'system', icon: 'monitor', label: 'nav.appearanceSystem' },
] as const
</script>

<template>
  <div class="account-appearance border-t border-gray-100 px-3 py-3 dark:border-dark-700">
    <fieldset>
      <legend class="mb-1 px-1 text-[13px] font-medium text-gray-600 dark:text-dark-300">{{ t('nav.themeColor') }}</legend>
      <div class="grid grid-cols-8">
        <label v-for="palette in palettes" :key="palette.key" :title="palette.name" class="flex h-8 cursor-pointer items-center justify-center">
          <input type="radio" class="peer sr-only" name="account-palette" :aria-label="palette.name"
            :value="palette.key" :checked="color === palette.key" @change="setColor(palette.key)" />
          <span class="flex h-5 w-5 items-center justify-center rounded-full ring-1 ring-inset ring-black/10 peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2"
            :style="{ backgroundColor: palette.colors[500] }">
            <Icon v-if="color === palette.key" name="check" size="sm" :stroke-width="3" :style="{ color: 'var(--color-primary-500-contrast)' }" aria-hidden="true" />
          </span>
        </label>
      </div>
    </fieldset>
    <fieldset class="mt-2.5">
      <legend class="sr-only">{{ t('nav.appearance') }}</legend>
      <div class="grid grid-cols-[1fr_1fr_1.38fr] gap-0.5 rounded-lg bg-gray-100 p-1 dark:bg-dark-950">
        <label v-for="option in modes" :key="option.key" class="cursor-pointer">
          <input type="radio" class="peer sr-only" name="account-mode" :value="option.key" :checked="mode === option.key" @change="setMode(option.key)" />
          <span class="flex min-h-8 items-center justify-center gap-1 whitespace-nowrap rounded-md text-[13px] text-gray-600 peer-checked:bg-white peer-checked:font-medium peer-checked:text-gray-900 peer-checked:shadow-sm peer-focus-visible:outline peer-focus-visible:outline-2 dark:text-dark-300 dark:peer-checked:bg-dark-700 dark:peer-checked:text-dark-50">
            <Icon :name="option.icon" size="sm" aria-hidden="true" />{{ t(option.label) }}
          </span>
        </label>
      </div>
    </fieldset>
    <p v-if="!storageAvailable" class="mt-2 text-xs text-gray-600 dark:text-dark-300" role="status">{{ t('nav.themeColorTemporary') }}</p>
  </div>
</template>
