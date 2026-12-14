<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import {
  DEFAULT_CONSOLE_CORNER_RADIUS,
  MAX_CONSOLE_CORNER_RADIUS,
  consoleCornerSizes,
} from './cornerRadius'

const props = defineProps<{ embedded?: boolean }>()
const { t } = useI18n()
const id = useId()
const model = defineModel<number>()
const sizes = computed(() => consoleCornerSizes(model.value))
const radius = computed(() => sizes.value.card)
const resetLabel = computed(() => {
  const reset = t('admin.settings.consoleCornerRadius.reset')
  return props.embedded ? `${t('admin.settings.consoleCornerRadius.title')} · ${reset}` : reset
})

function updateRadius(event: Event) {
  const input = event.target as HTMLInputElement
  if (input.value !== '' && input.validity.valid) model.value = input.valueAsNumber
}

// Let the number field be empty while editing without treating it as zero.
function finishEditing(event: Event) {
  const input = event.target as HTMLInputElement
  input.value = String(radius.value)
}
</script>

<template>
  <section
    :class="embedded ? 'min-w-0' : 'card flex flex-wrap items-center justify-between gap-x-8 gap-y-4 p-6'"
    data-test="console-corner-radius"
  >
    <div class="flex min-w-0 flex-[1_1_22rem] flex-col">
      <component :is="embedded ? 'h3' : 'h2'" :id="`${id}-title`" class="text-gray-900 dark:text-white"
        :class="embedded ? 'text-sm font-medium' : 'text-lg font-semibold'">
        {{ t('admin.settings.consoleCornerRadius.title') }}
      </component>
      <p :id="`${id}-hint`" class="mt-1 text-gray-500 dark:text-gray-400" :class="embedded ? 'order-last text-xs leading-5' : 'text-sm'">
        {{ t('admin.settings.consoleCornerRadius.hint', { max: MAX_CONSOLE_CORNER_RADIUS, defaultRadius: DEFAULT_CONSOLE_CORNER_RADIUS }) }}
      </p>
      <div class="flex items-center gap-y-1" :class="embedded ? 'mt-1.5 gap-x-1' : 'mt-3 max-w-md flex-wrap gap-x-3'">
        <div class="flex min-w-0 flex-[1_1_12rem] items-center gap-3">
          <input
            type="range" min="0" :max="MAX_CONSOLE_CORNER_RADIUS" step="1" :value="radius"
            :aria-labelledby="`${id}-title`" :aria-describedby="`${id}-hint`" :aria-valuetext="`${radius} px`"
            class="h-8 min-w-0 flex-1 cursor-pointer accent-primary-600 dark:accent-[var(--color-primary-500)]"
            @input="updateRadius"
          />
          <div class="relative w-[4.5rem] shrink-0">
            <input
              type="number" inputmode="numeric" min="0" :max="MAX_CONSOLE_CORNER_RADIUS" step="1" :value="radius"
              :aria-label="t('admin.settings.consoleCornerRadius.input')" :aria-describedby="`${id}-hint`"
              class="input h-8 py-1 pl-2 pr-7 text-center tabular-nums"
              @input="updateRadius" @blur="finishEditing" @keydown.enter.prevent="finishEditing"
            />
            <span class="pointer-events-none absolute inset-y-0 right-2.5 flex items-center text-xs text-gray-500 dark:text-gray-400" aria-hidden="true">px</span>
          </div>
        </div>
        <button
          type="button" class="btn btn-ghost btn-sm shrink-0" :class="{ 'h-8 w-8 p-0': embedded }"
          :title="resetLabel"
          :disabled="radius === DEFAULT_CONSOLE_CORNER_RADIUS" @click="model = DEFAULT_CONSOLE_CORNER_RADIUS"
        >
          <Icon name="refresh" size="sm" aria-hidden="true" />
          <span :class="{ 'sr-only': embedded }">{{ resetLabel }}</span>
        </button>
      </div>
    </div>

    <div
      v-if="!embedded" aria-hidden="true" data-test="radius-preview-card" :style="{ borderRadius: `${radius}px` }"
      class="pointer-events-none flex w-64 max-w-full select-none items-center gap-3 border border-gray-200 bg-gray-50 p-4 dark:border-dark-600 dark:bg-dark-800"
    >
      <span class="relative grid h-9 w-9 shrink-0 place-items-center rounded-full bg-gray-200 text-gray-600 dark:bg-dark-700 dark:text-gray-300">
        <Icon name="user" size="md" />
        <span class="absolute bottom-0 right-0 h-2.5 w-2.5 rounded-full bg-emerald-500 ring-2 ring-gray-50 dark:ring-dark-800" />
      </span>
      <div class="min-w-0 flex-1">
        <div class="truncate text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.settings.consoleCornerRadius.preview') }}</div>
        <div class="text-xs tabular-nums text-gray-500 dark:text-gray-400">{{ radius }} px</div>
      </div>
      <span
        data-test="radius-preview-button" :style="{ borderRadius: `${sizes.action}px` }"
        class="inline-flex h-[42px] shrink-0 items-center bg-primary-500 px-3 text-sm font-medium text-white"
      >{{ t('admin.settings.consoleCornerRadius.button') }}</span>
    </div>
  </section>
</template>
