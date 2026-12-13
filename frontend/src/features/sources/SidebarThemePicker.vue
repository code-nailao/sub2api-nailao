<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { appearanceSaveFailed, appearanceModes, palettes, useAppearance } from './useAppearance'

const { t } = useI18n()
function paletteLabel(palette: typeof palettes[number]) {
  if (palette.key === 'tide-blue') return t('nav.themeTideBlue')
  if (palette.key === 'ink') return t('nav.themeInk')
  return palette.name
}
const { color, mode, setMode, setColor, storageAvailable, customizable, hasOverrides, reset } = useAppearance()
</script>

<template>
  <div v-if="customizable" class="account-appearance border-t border-gray-100 px-3 py-3 dark:border-dark-700">
    <fieldset>
      <legend class="mb-1 w-full px-1 text-[13px] font-medium text-gray-600 dark:text-dark-300"><span>{{ t('nav.themeColor') }}</span>
        <button type="button" class="float-right text-xs text-primary-600 hover:underline dark:text-primary-400 disabled:invisible" :disabled="!hasOverrides" @click="reset">{{ t('nav.useSiteAppearance') }}</button>
      </legend>
      <div class="grid grid-cols-5 gap-y-1">
        <!-- Let the label click focus its radio directly, without first focusing the enclosing sidebar. -->
        <label v-for="palette in palettes" :key="palette.key" :title="paletteLabel(palette)" @mousedown.prevent class="flex h-8 cursor-pointer items-center justify-center rounded-md hover:bg-gray-100 dark:hover:bg-dark-800">
          <input type="radio" class="peer sr-only" name="account-palette" :aria-label="paletteLabel(palette)"
            :value="palette.key" :checked="color === palette.key" @change="setColor(palette.key)" />
          <span class="flex h-5 w-5 items-center justify-center rounded-full ring-1 ring-inset ring-black/10 dark:ring-white/25 peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2"
            :style="{ backgroundColor: palette.colors[500] }">
            <Icon v-if="color === palette.key" name="check" size="sm" :stroke-width="3" :style="{ color: 'var(--color-primary-500-contrast)' }" aria-hidden="true" />
          </span>
        </label>
      </div>
    </fieldset>
    <fieldset class="mt-2.5">
      <legend class="sr-only">{{ t('nav.appearance') }}</legend>
      <div class="grid grid-cols-[1fr_1fr_1.38fr] gap-0.5 rounded-lg bg-gray-100 p-1 dark:bg-dark-950">
        <label v-for="option in appearanceModes" :key="option.key" class="cursor-pointer" @mousedown.prevent>
          <input type="radio" class="peer sr-only" name="account-mode" :value="option.key" :checked="mode === option.key" @change="setMode(option.key)" />
          <span class="flex min-h-8 items-center justify-center gap-1 whitespace-nowrap rounded-md text-[13px] text-gray-600 peer-checked:bg-white peer-checked:font-medium peer-checked:text-gray-900 peer-checked:shadow-sm peer-focus-visible:outline peer-focus-visible:outline-2 dark:text-dark-300 dark:peer-checked:bg-dark-700 dark:peer-checked:text-dark-50">
            <Icon :name="option.icon" size="sm" aria-hidden="true" />{{ t(option.label) }}
          </span>
        </label>
      </div>
    </fieldset>
    <p v-if="appearanceSaveFailed" class="mt-2 text-xs text-amber-700 dark:text-amber-300" role="status">{{ t('nav.appearanceSaveFailed') }}</p>
    <p v-else-if="!storageAvailable" class="mt-2 text-xs text-gray-600 dark:text-dark-300" role="status">{{ t('nav.themeColorTemporary') }}</p>
  </div>
</template>
