<script setup lang="ts">
import { computed, useId } from 'vue'
import { usePreferredDark } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { isColorMode, type ColorMode } from '../../../../../extensions/sources-brand/appearance'
import { DEFAULT_THEME_COLOR, palettes, resolvePalette, variablesFor, type ThemeColor } from '../../../../../extensions/sources-brand/tokens.mjs'
import { appearanceModes } from '../useAppearance'
import ConsoleCornerRadius from './ConsoleCornerRadius.vue'
import { DEFAULT_CONSOLE_CORNER_RADIUS, consoleCornerSizes } from './cornerRadius'

const color = defineModel<ThemeColor>('color', { default: DEFAULT_THEME_COLOR })
const mode = defineModel<ColorMode>('mode', { default: 'system' })
const customizable = defineModel<boolean>('customizable', { default: true })
const radius = defineModel<number>('radius', { default: DEFAULT_CONSOLE_CORNER_RADIUS })

const { t } = useI18n()
const { t: text } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      title: '站点外观',
      hint: '可在下方预览效果，保存设置后生效。',
      mode: '默认模式',
      preview: '实时预览',
      reset: '恢复默认',
      customizable: '允许用户个性化',
      policy: '关闭后，普通用户统一使用站点主题色和明暗模式，管理员仍可自选。',
      colors: {
        'tide-blue': '潮汐蓝', ink: '墨黑', 'sources-blue': '天蓝', teal: '青绿', 'warm-natural': '暖沙',
        'forest-green': '森林绿', orange: '橙色', yellow: '明黄', red: '红色', slate: '石板灰',
      },
    },
    en: {
      title: 'Site appearance',
      hint: 'Preview changes here. Save settings to apply them.',
      mode: 'Default mode',
      preview: 'Live preview',
      reset: 'Restore defaults',
      customizable: 'Allow users to customize their appearance',
      policy: 'When off, the site color and mode apply to all regular users. Admins can still choose their own.',
      colors: Object.fromEntries(palettes.map(palette => [palette.key, palette.name])),
    },
  },
})

const id = useId()
const trend = 'M0 52 C24 52 32 28 56 28 S88 40 108 40 S138 13 162 13 S194 36 216 36 S246 22 268 22 S294 5 320 5'
const palette = computed(() => resolvePalette(color.value))
const selectedMode = computed(() => isColorMode(mode.value) ? mode.value : 'system')
// Read the OS preference directly. The active account's theme can differ from the site draft.
const prefersDark = usePreferredDark()
const dark = computed(() => selectedMode.value === 'system' ? prefersDark.value : selectedMode.value === 'dark')
const previewTokens = computed(() => variablesFor(palette.value.key))
const sizes = computed(() => consoleCornerSizes(radius.value))
const isDefault = computed(() => color.value === DEFAULT_THEME_COLOR && mode.value === 'system'
  && customizable.value && radius.value === DEFAULT_CONSOLE_CORNER_RADIUS)

function reset() {
  color.value = DEFAULT_THEME_COLOR
  mode.value = 'system'
  customizable.value = true
  radius.value = DEFAULT_CONSOLE_CORNER_RADIUS
}
</script>

<template>
  <section class="card site-appearance p-4 sm:p-6" data-test="site-appearance" :aria-labelledby="`${id}-title`">
    <div class="flex items-center justify-between gap-2">
      <h2 :id="`${id}-title`" class="text-lg font-semibold text-gray-900 dark:text-white">{{ text('title') }}</h2>
      <button type="button" class="btn btn-ghost btn-sm shrink-0 px-1" data-test="site-appearance-reset" :disabled="isDefault" @click="reset">
        <Icon name="refresh" size="sm" aria-hidden="true" />{{ text('reset') }}
      </button>
    </div>
    <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ text('hint') }}</p>

    <div class="appearance-layout mt-5 grid gap-x-10 gap-y-5">
      <div class="appearance-controls min-w-0 space-y-4">
        <fieldset class="min-w-0">
          <legend class="flex w-full items-center justify-between text-sm font-medium text-gray-900 dark:text-white">
            {{ t('nav.themeColor') }}
            <span class="text-xs font-normal text-gray-500 dark:text-gray-400" aria-hidden="true">{{ text(`colors.${palette.key}`) }}</span>
          </legend>
          <div class="swatches mt-1 grid grid-cols-5">
            <label v-for="option in palettes" :key="option.key" :title="text(`colors.${option.key}`)"
              class="relative grid h-10 place-items-center">
              <input
                type="radio" :name="`${id}-color`" :value="option.key" :checked="palette.key === option.key"
                class="absolute inset-0 z-10 h-full w-full cursor-pointer opacity-0"
                :aria-label="text(`colors.${option.key}`)" @change="color = option.key"
              />
              <span class="swatch grid h-7 w-7 place-items-center rounded-full ring-1 ring-inset ring-black/10 dark:ring-white/20"
                :style="{ backgroundColor: option.colors[500] }">
                <Icon v-if="palette.key === option.key" name="check" size="sm" :stroke-width="3"
                  :style="{ color: previewTokens['--color-primary-500-contrast'] }" aria-hidden="true" />
              </span>
            </label>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-2 text-sm font-medium text-gray-900 dark:text-white">{{ text('mode') }}</legend>
          <div class="grid grid-cols-[1fr_1fr_1.38fr] gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-950">
            <label v-for="option in appearanceModes" :key="option.key" class="relative">
              <input type="radio" class="peer absolute inset-0 z-10 h-full w-full cursor-pointer opacity-0" :name="`${id}-mode`" :value="option.key"
                :checked="selectedMode === option.key" @change="mode = option.key" />
              <span class="flex min-h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-[13px] text-gray-600 peer-checked:bg-white peer-checked:font-medium peer-checked:text-gray-900 peer-checked:shadow-sm peer-focus-visible:outline peer-focus-visible:outline-2 dark:text-dark-300 dark:peer-checked:bg-dark-700 dark:peer-checked:text-dark-50">
                <Icon :name="option.icon" size="sm" aria-hidden="true" />{{ t(option.label) }}
              </span>
            </label>
          </div>
        </fieldset>

        <ConsoleCornerRadius v-model="radius" embedded />
      </div>

      <figure class="flex min-w-0 flex-col">
        <figcaption class="mb-2 flex items-center justify-between text-sm font-medium text-gray-900 dark:text-white">
          {{ text('preview') }}
          <span class="flex items-center gap-1.5 text-xs font-normal text-gray-500 dark:text-gray-400">
            <Icon :name="dark ? 'moon' : 'sun'" size="sm" aria-hidden="true" />
            {{ dark ? t('nav.appearanceDark') : t('nav.appearanceLight') }}
          </span>
        </figcaption>
        <div class="preview pointer-events-none grid flex-1 select-none place-items-center rounded-lg p-3 sm:px-6 sm:py-4"
          data-test="site-appearance-preview" :data-theme-color="palette.key" :data-mode="dark ? 'dark' : 'light'"
          :style="previewTokens" aria-hidden="true">
          <div class="preview-card w-full min-w-0 max-w-sm border p-3 shadow-sm sm:p-4" data-test="radius-preview-card" :style="{ borderRadius: `${sizes.card}px` }">
            <div class="flex items-center justify-between gap-2">
              <span class="text-sm font-semibold">{{ t('dashboard.usageTrend') }}</span>
              <span class="preview-period inline-flex items-center gap-1.5 border px-2 py-1 text-xs" :style="{ borderRadius: `${sizes.control}px` }">
                <Icon name="calendar" size="xs" />{{ t('dashboard.last7Days') }}
              </span>
            </div>
            <svg class="preview-chart my-3 h-16 w-full" viewBox="0 0 320 64" preserveAspectRatio="none" fill="none">
              <defs>
                <linearGradient :id="`${id}-fill`" x2="0" y2="1">
                  <stop stop-color="currentColor" stop-opacity=".24" />
                  <stop offset="1" stop-color="currentColor" stop-opacity="0" />
                </linearGradient>
              </defs>
              <path d="M0 12 H320 M0 34 H320 M0 56 H320" stroke="var(--preview-line)" stroke-dasharray="4 4" />
              <path :d="`${trend} V64 H0 Z`" :fill="`url(#${id}-fill)`" />
              <path :d="trend" stroke="currentColor" stroke-width="2" />
            </svg>
            <div class="flex items-center justify-between gap-2">
              <span class="inline-flex items-center gap-1.5 text-xs">
                <span class="h-2 w-2 rounded-full bg-[var(--preview-accent)]" />{{ t('dashboard.tokens') }}
              </span>
              <span class="preview-button inline-flex h-[42px] items-center gap-2 px-3 text-sm font-medium"
                data-test="radius-preview-button" :style="{ borderRadius: `${sizes.action}px` }">
                {{ t('dashboard.viewUsage') }}<Icon name="arrowRight" size="sm" />
              </span>
            </div>
          </div>
        </div>
      </figure>
    </div>

    <div class="mt-5 flex items-center justify-between gap-4 border-t border-gray-100 pt-4 dark:border-dark-700">
      <div>
        <label :for="`${id}-customizable`" class="cursor-pointer text-sm font-medium text-gray-900 dark:text-white">{{ text('customizable') }}</label>
        <p :id="`${id}-policy`" class="mt-1 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ text('policy') }}</p>
      </div>
      <Toggle :id="`${id}-customizable`" v-model="customizable" class="customizable-toggle"
        :aria-describedby="`${id}-policy`" data-testid="console-theme-customizable-toggle" />
    </div>
  </section>
</template>

<style scoped>
.site-appearance, .appearance-controls { container-type: inline-size; }
.customizable-toggle[aria-checked="true"] :deep(span) { background: var(--sources-button-foreground); }
@container (max-width: 17rem) {
  h2 { font-size: 1rem; }
  .btn-ghost svg, .preview-period svg { display: none; }
}
@container (min-width: 44rem) {
  .appearance-layout { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
}
@container (min-width: 24rem) {
  .swatches { grid-template-columns: repeat(10, minmax(0, 1fr)); }
}
.swatch { outline-offset: 2px; }
input:checked + .swatch { outline: 2px solid var(--console-strong, currentColor); }
input:focus-visible + .swatch { outline: 2px dashed currentColor; }
@media (prefers-reduced-motion: no-preference) {
  .swatch { transition: transform .15s ease; }
  label:hover .swatch { transform: scale(1.08); }
}

/* The sample can be light inside a dark console and vice versa. */
.preview {
  --preview-line: #e1e5eb;
  --preview-accent: var(--color-primary-500);
  --preview-surface: #fff;
  background: #f6f7f9;
  color: #1c212b;
}
.preview[data-mode="dark"] {
  --preview-line: #282d35;
  --preview-accent: var(--color-primary-400);
  --preview-surface: #111418;
  background: #090b0e;
  color: #edf0f5;
}
.preview[data-theme-color="ink"] {
  --preview-line: #ebebeb;
  background: #fafafa;
  color: #171717;
}
.preview[data-mode="dark"][data-theme-color="ink"] {
  --preview-line: #292929;
  --preview-accent: #ededed;
  --preview-surface: #0a0a0a;
  background: #000;
  color: #ededed;
}
.preview-card, .preview-period { border-color: var(--preview-line); }
.preview-card { background: var(--preview-surface); }
.preview-chart { color: var(--preview-accent); }
.preview-button { background: var(--sources-button-from); color: var(--sources-button-foreground); }
.preview[data-mode="dark"][data-theme-color="ink"] .preview-button { background: #ededed; color: #171717; }
</style>
