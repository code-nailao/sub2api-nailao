<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { appearanceSaveFailed, appearanceModes, palettes, useAppearance } from './useAppearance'

const { t } = useI18n()
const picker = ref<HTMLElement>()
const modes = [...appearanceModes].sort((a, b) => Number(b.key === 'system') - Number(a.key === 'system'))
function paletteLabel(palette: typeof palettes[number]) {
  if (palette.key === 'tide-blue') return t('nav.themeTideBlue')
  if (palette.key === 'ink') return t('nav.themeInk')
  return palette.name
}
const { color, mode, setMode, setColor, storageAvailable, customizable, hasOverrides, reset } = useAppearance()

async function restoreDefaults() {
  reset()
  await nextTick()
  // The reset button becomes disabled. Keep Escape and Tab inside the menu.
  picker.value?.querySelector<HTMLInputElement>('[name="account-mode"]:checked')?.focus({ preventScroll: true })
}
</script>

<template>
  <div v-if="customizable" ref="picker" class="account-appearance p-1">
    <fieldset class="pb-1">
      <legend class="px-3 py-1.5 text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('nav.displayMode') }}</legend>
      <label v-for="option in modes" :key="option.key" class="block cursor-pointer" @mousedown.prevent>
        <input type="radio" class="peer sr-only" name="account-mode" :value="option.key" :checked="mode === option.key" @change="setMode(option.key)" />
        <span class="flex min-h-10 items-center gap-2 px-3 text-sm peer-focus-visible:outline-2 lg:min-h-9">
          <Icon :name="option.icon" size="sm" aria-hidden="true" />
          {{ t(option.label) }}
          <Icon v-if="mode === option.key" class="ml-auto" name="check" size="sm" :stroke-width="2" aria-hidden="true" />
        </span>
      </label>
    </fieldset>
    <div class="border-t px-1 py-1.5" style="border-color: var(--console-line)">
      <fieldset>
        <legend class="mb-1 w-full px-2 text-xs font-medium text-gray-500 dark:text-dark-400"><span>{{ t('nav.themeColor') }}</span>
          <button type="button" class="float-right text-xs text-primary-600 hover:underline dark:text-primary-400 disabled:invisible" :disabled="!hasOverrides" @click="restoreDefaults">{{ t('nav.useSiteAppearance') }}</button>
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
    </div>
    <p v-if="appearanceSaveFailed" class="px-3 pb-2 text-xs text-amber-700 dark:text-amber-300" role="status">{{ t('nav.appearanceSaveFailed') }}</p>
    <p v-else-if="!storageAvailable" class="px-3 pb-2 text-xs text-gray-600 dark:text-dark-300" role="status">{{ t('nav.themeColorTemporary') }}</p>
  </div>
</template>

<style scoped>
[name="account-mode"] + span {
  color: var(--console-text);
  border-radius: var(--console-radius-control);
  outline-color: var(--color-primary-500);
}
label:hover [name="account-mode"] + span { background: var(--console-hover); }
</style>
