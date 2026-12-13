<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import {
  DEFAULT_CONSOLE_CORNER_RADIUS,
  MAX_CONSOLE_CORNER_RADIUS,
  normalizeConsoleCornerRadius,
} from './cornerRadius'

const { t } = useI18n()
const model = defineModel<number>()
const radius = computed(() => normalizeConsoleCornerRadius(model.value))
const controlRadius = computed(() => Math.round(radius.value * 0.75))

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
  <section class="card flex flex-wrap items-center justify-between gap-x-8 gap-y-4 p-6" data-test="console-corner-radius">
    <div class="min-w-0 flex-[1_1_22rem]">
      <h2 id="console-radius-title" class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.consoleCornerRadius.title') }}
      </h2>
      <p id="console-radius-hint" class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.consoleCornerRadius.hint', { max: MAX_CONSOLE_CORNER_RADIUS, defaultRadius: DEFAULT_CONSOLE_CORNER_RADIUS }) }}
      </p>
      <div class="mt-3 flex max-w-md flex-wrap items-center gap-x-3 gap-y-1">
        <div class="flex min-w-0 flex-[1_1_12rem] items-center gap-3">
          <input
            type="range" min="0" :max="MAX_CONSOLE_CORNER_RADIUS" step="1" :value="radius"
            aria-labelledby="console-radius-title" aria-describedby="console-radius-hint" :aria-valuetext="`${radius} px`"
            class="h-8 min-w-0 flex-1 cursor-pointer accent-primary-600 dark:accent-primary-500"
            @input="updateRadius"
          />
          <div class="relative w-[4.5rem] shrink-0">
            <input
              type="number" inputmode="numeric" min="0" :max="MAX_CONSOLE_CORNER_RADIUS" step="1" :value="radius"
              :aria-label="t('admin.settings.consoleCornerRadius.input')" aria-describedby="console-radius-hint"
              class="input h-8 py-1 pl-2 pr-7 text-center tabular-nums"
              @input="updateRadius" @blur="finishEditing" @keydown.enter.prevent="finishEditing"
            />
            <span class="pointer-events-none absolute inset-y-0 right-2.5 flex items-center text-xs text-gray-500 dark:text-gray-400" aria-hidden="true">px</span>
          </div>
        </div>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="radius === DEFAULT_CONSOLE_CORNER_RADIUS" @click="model = DEFAULT_CONSOLE_CORNER_RADIUS">
          <Icon name="refresh" size="sm" aria-hidden="true" />
          {{ t('admin.settings.consoleCornerRadius.reset') }}
        </button>
      </div>
    </div>

    <div
      aria-hidden="true" data-test="radius-preview-card" :style="{ borderRadius: `${radius}px` }"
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
        data-test="radius-preview-button" :style="{ borderRadius: `${controlRadius}px` }"
        class="shrink-0 bg-primary-500 px-3 py-2 text-xs font-medium text-white"
      >{{ t('admin.settings.consoleCornerRadius.button') }}</span>
    </div>
  </section>
</template>
