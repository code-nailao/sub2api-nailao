<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { usePreferredDark } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { isColorMode, type ColorMode } from '../../../../../extensions/sources-brand/appearance'
import { DEFAULT_THEME_COLOR, palettes, resolvePalette, variablesFor, type ThemeColor } from '../../../../../extensions/sources-brand/tokens.mjs'
import { neutralKeys, resolveNeutral, type ThemeNeutral } from '../../../../../extensions/sources-brand/neutrals'
import { appearanceModes } from '../useAppearance'
import ConsoleCornerRadius from './ConsoleCornerRadius.vue'
import { DEFAULT_CONSOLE_CORNER_RADIUS, consoleCornerSizes } from './cornerRadius'

const color = defineModel<ThemeColor>('color', { default: DEFAULT_THEME_COLOR })
const neutral = defineModel<ThemeNeutral>('neutral', { default: 'auto' })
const mode = defineModel<ColorMode>('mode', { default: 'system' })
const customizable = defineModel<boolean>('customizable', { default: true })
const radius = defineModel<number>('radius', { default: DEFAULT_CONSOLE_CORNER_RADIUS })

// Presets are shortcuts for two existing form values. Their identity can never
// go stale after a manual edit, a reload or a save by another administrator.
const presets = [
  { key: 'sources', color: 'tide-blue', neutral: 'auto' },
  { key: 'vercel', color: 'ink', neutral: 'neutral' },
  { key: 'openrouter', color: 'tide-blue', neutral: 'cool' },
  { key: 'graphite', color: 'slate', neutral: 'graphite' },
  { key: 'warm', color: 'warm-natural', neutral: 'warm' },
] as const satisfies readonly { key: string; color: ThemeColor; neutral: ThemeNeutral }[]
const activePreset = computed(() => presets.find(p => p.color === color.value && p.neutral === neutral.value))
function selectPreset(preset: typeof presets[number]) {
  color.value = preset.color
  neutral.value = preset.neutral
}

const { t } = useI18n()
const { t: text } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      title: '站点外观',
      hint: '预设只调整主题色和中性色，保存设置后生效。',
      presets: '主题预设',
      preset: { sources: 'Sources 默认', vercel: 'Vercel 极简黑白', openrouter: 'OpenRouter 蓝', graphite: '石墨灰', warm: '暖灰白' },
      custom: '自定义',
      neutral: '中性色',
      neutralHint: '用于背景、边框和文字',
      tones: { auto: '自动', fog: '雾灰', neutral: '中性灰', cool: '冷灰蓝', graphite: '石墨灰', warm: '暖灰' },
      previewLight: '预览浅色', previewDark: '预览深色',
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
      hint: 'Presets change only the accent and neutral colors. Save settings to apply them.',
      presets: 'Theme presets',
      preset: { sources: 'Sources default', vercel: 'Vercel Mono', openrouter: 'OpenRouter Blue', graphite: 'Graphite', warm: 'Warm White' },
      custom: 'Custom',
      neutral: 'Neutrals',
      neutralHint: 'Backgrounds, borders and text',
      tones: { auto: 'Auto', fog: 'Mist', neutral: 'Gray', cool: 'Cool', graphite: 'Graphite', warm: 'Warm' },
      previewLight: 'Preview light mode', previewDark: 'Preview dark mode',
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
const previewDark = ref<boolean>()
const dark = computed(() => previewDark.value ?? (selectedMode.value === 'system' ? prefersDark.value : selectedMode.value === 'dark'))
const sampleMode = computed(() => dark.value ? 'dark' : 'light')
const sampleNeutral = computed(() => resolveNeutral(neutral.value, palette.value.key))
watch(selectedMode, () => { previewDark.value = undefined })
// Warm Natural's legacy 400 is olive. Keep its sand accent on dark samples.
function sampleAccent(key: ThemeColor, tone: ThemeNeutral) {
  if (dark.value && key === 'ink') return '#ededed'
  return resolvePalette(key).colors[dark.value && !(key === 'warm-natural' && tone === 'warm') ? 400 : 500]
}
const previewTokens = computed<Record<string, string>>(() => ({ ...variablesFor(palette.value.key), '--preview-accent': sampleAccent(palette.value.key, neutral.value) }))
const sizes = computed(() => consoleCornerSizes(radius.value))
const isDefault = computed(() => color.value === DEFAULT_THEME_COLOR && neutral.value === 'auto' && mode.value === 'system'
  && customizable.value && radius.value === DEFAULT_CONSOLE_CORNER_RADIUS)

function reset() {
  selectPreset(presets[0])
  previewDark.value = undefined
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

    <fieldset class="mt-5 min-w-0" data-test="theme-presets">
      <legend class="appearance-legend">
        {{ text('presets') }}
        <span aria-live="polite">{{ activePreset ? text(`preset.${activePreset.key}`) : text('custom') }}</span>
      </legend>
      <div class="preset-grid mt-2 grid gap-3">
        <label v-for="preset in presets" :key="preset.key" class="preset relative min-w-0 cursor-pointer" :data-preset="preset.key">
          <input class="sr-only" type="radio" :name="`${id}-preset`" :value="`preset-${preset.key}`"
            :checked="activePreset?.key === preset.key" @change="selectPreset(preset)" />
          <span class="preset-frame">
            <span class="console-sample mini" aria-hidden="true" :data-mode="sampleMode"
              :data-neutral="resolveNeutral(preset.neutral, preset.color)" :data-theme-color="preset.color"
              :style="{ '--mini-accent': sampleAccent(preset.color, preset.neutral) }">
              <span class="mini-rail"><i /><i /><i /><i /></span>
              <span class="mini-body">
                <span class="mini-heading"><i /><i /></span>
                <span class="mini-sheet">
                  <i v-for="bar in 12" :key="bar" />
                </span>
              </span>
            </span>
            <span class="preset-label">
              <span>{{ text(`preset.${preset.key}`) }}</span>
              <Icon :class="{ invisible: activePreset?.key !== preset.key }" name="check" size="sm" :stroke-width="2.5" aria-hidden="true" />
            </span>
          </span>
        </label>
      </div>
    </fieldset>

    <div class="appearance-layout mt-6 grid gap-x-10 gap-y-5">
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

        <fieldset class="min-w-0" data-test="theme-neutrals">
          <legend class="appearance-legend">
            {{ text('neutral') }}
            <span>{{ text('neutralHint') }}</span>
          </legend>
          <div class="neutral-grid mt-2 grid gap-1.5">
            <label v-for="tone in neutralKeys" :key="tone" class="relative cursor-pointer">
              <input class="sr-only" type="radio" :name="`${id}-neutral`" :value="tone"
                :checked="neutral === tone" @change="neutral = tone" />
              <span class="tone-option">
                <span v-if="tone === 'auto'" class="auto-swatch" aria-hidden="true" />
                <span v-else class="console-sample tone-swatch" :data-neutral="tone" :data-mode="sampleMode" aria-hidden="true" />
                {{ text(`tones.${tone}`) }}
              </span>
            </label>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-2 text-sm font-medium text-gray-900 dark:text-white">{{ text('mode') }}</legend>
          <div class="grid grid-cols-[1fr_1fr_1.38fr] gap-1 rounded-lg bg-[var(--console-soft)] p-1">
            <label v-for="option in appearanceModes" :key="option.key" class="relative">
              <input type="radio" class="peer absolute inset-0 z-10 h-full w-full cursor-pointer opacity-0" :name="`${id}-mode`" :value="option.key"
                :checked="selectedMode === option.key" @change="mode = option.key" />
              <span class="flex min-h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-[13px] text-[var(--console-muted)] peer-checked:bg-[var(--console-surface)] peer-checked:font-medium peer-checked:text-[var(--console-strong)] peer-checked:shadow-sm peer-focus-visible:outline peer-focus-visible:outline-2">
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
          <span class="preview-switch" role="group" :aria-label="text('preview')">
            <button v-for="option in ['light', 'dark'] as const" :key="option" type="button" :data-preview-mode="option"
              :aria-label="text(option === 'dark' ? 'previewDark' : 'previewLight')" :aria-pressed="sampleMode === option"
              @click="previewDark = option === 'dark'">
              <Icon :name="option === 'dark' ? 'moon' : 'sun'" size="sm" aria-hidden="true" />
              {{ t(option === 'dark' ? 'nav.appearanceDark' : 'nav.appearanceLight') }}
            </button>
          </span>
        </figcaption>
        <div class="console-sample preview pointer-events-none grid flex-1 select-none place-items-center rounded-lg p-3 sm:px-6 sm:py-4"
          data-test="site-appearance-preview" :data-theme-color="palette.key" :data-neutral="sampleNeutral" :data-mode="sampleMode"
          :style="previewTokens" aria-hidden="true">
          <div class="preview-card w-full min-w-0 max-w-sm border p-3 shadow-sm sm:p-4" data-test="radius-preview-card" :style="{ borderRadius: `${sizes.card}px` }">
            <div class="flex items-center justify-between gap-2">
              <span class="text-sm font-semibold">{{ t('dashboard.usageTrend') }}</span>
              <span class="preview-period inline-flex items-center gap-1.5 border px-2 py-1 text-xs" :style="{ borderRadius: `${sizes.control}px` }">
                <Icon name="calendar" size="xs" />{{ t('dashboard.last7Days') }}
              </span>
            </div>
            <svg class="preview-chart my-4 h-24 w-full" viewBox="0 0 320 64" preserveAspectRatio="none" fill="none">
              <defs>
                <linearGradient :id="`${id}-fill`" x2="0" y2="1">
                  <stop stop-color="currentColor" stop-opacity=".24" />
                  <stop offset="1" stop-color="currentColor" stop-opacity="0" />
                </linearGradient>
              </defs>
              <path d="M0 12 H320 M0 34 H320 M0 56 H320" stroke="var(--console-line)" stroke-dasharray="4 4" />
              <path :d="`${trend} V64 H0 Z`" :fill="`url(#${id}-fill)`" />
              <path :d="trend" stroke="currentColor" stroke-width="2" vector-effect="non-scaling-stroke" />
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

.appearance-legend {
  display: flex;
  width: 100%;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 2px 8px;
  font-size: 14px;
  line-height: 20px;
  font-weight: 500;
  color: var(--console-strong);
}
.appearance-legend span { font-size: 12px; font-weight: 400; color: var(--console-muted); }
.preset-grid { grid-template-columns: repeat(5, minmax(0, 1fr)); }
.preset-frame, .tone-option {
  display: flex;
  border: 1px solid var(--console-line);
  border-radius: var(--console-radius-control, 6px);
  color: var(--console-text);
  background: var(--console-surface);
}
.preset-frame { flex-direction: column; padding: 5px; gap: 3px; }
.preset-label { display: flex; align-items: center; justify-content: space-between; gap: 2px; padding: 4px 5px 2px; font-size: 13px; font-weight: 500; }
.preset-label svg { color: var(--console-active-icon); flex: none; }
.preset:hover .preset-frame, label:hover .tone-option { border-color: var(--console-muted); }
.preset input:checked + .preset-frame, input:checked + .tone-option {
  color: var(--console-strong);
  border-color: var(--console-active-icon);
  box-shadow: inset 0 0 0 .5px var(--console-active-icon);
}
input:focus-visible + :is(.tone-option, .preset-frame) { outline: 2px solid var(--console-active-icon); outline-offset: 2px; }
/* Each thumbnail is a small sample of the actual page, rail, panel and accent. */
.mini {
  display: flex;
  height: 76px;
  background: var(--console-page);
  overflow: hidden;
  border-radius: var(--console-radius-inner, 4px);
  border: 1px solid var(--console-line);
}
.mini-rail { width: 24%; background: var(--console-rail); padding: 10px 5%; border-right: 1px solid var(--console-line); }
.mini-rail i, .mini-heading i { display: block; border-radius: 2px; }
.mini-rail i { height: 3px; margin-top: 6px; background: var(--console-muted); opacity: .35; }
.mini-rail i:first-child { background: var(--mini-accent); opacity: 1; width: 7px; height: 7px; margin: 0 0 10px; }
.mini-rail i:nth-child(2) { background: var(--mini-accent); opacity: .8; }
.mini-rail i:last-child { width: 68%; }
.mini-body { flex: 1; display: grid; grid-template-rows: 7px 1fr; padding: 10px 7%; gap: 7px; }
.mini-heading { display: flex; align-items: center; justify-content: space-between; }
.mini-heading i:first-child { width: 34%; height: 4px; background: var(--console-strong); opacity: .8; }
.mini-heading i:last-child { width: 21%; height: 7px; background: var(--mini-accent); }
.mini-sheet {
  display: flex;
  gap: 4%;
  padding: 6px 8%;
  align-items: end;
  border: 1px solid var(--console-line);
  border-radius: 3px;
  background: var(--console-surface);
}
.mini-sheet i { flex: 1; height: 34%; border-radius: 1px; background: var(--mini-accent); opacity: .6; }
.mini-sheet i:nth-child(3n+2) { height: 55%; }
.mini-sheet i:nth-child(3n+3) { height: 47%; }
.mini-sheet i:nth-child(4n+1) { height: 23%; }
.mini-sheet i:nth-child(7), .mini-sheet i:nth-child(10) { height: 76%; opacity: .85; }
.mini-sheet i:last-child { height: 95%; opacity: 1; }
.neutral-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.tone-option { align-items: center; justify-content: center; column-gap: 6px; min-height: 36px; font-size: 13px; }
.tone-swatch, .auto-swatch { width: 16px; height: 16px; border-radius: 50%; box-shadow: inset 0 0 0 1px #7773; }
.tone-swatch { background: linear-gradient(120deg, var(--console-selected) 50%, var(--console-muted) 50%); }
.auto-swatch { background: linear-gradient(120deg, #f8f8f8 50%, #333 50%); }
.preview-switch { display: flex; gap: 2px; padding: 3px; border-radius: var(--console-radius-control); background: var(--console-soft); }
.preview-switch button { display: flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 400; padding: 3px 8px; border-radius: var(--console-radius-inner); color: var(--console-muted); }
.preview-switch [aria-pressed="true"] { background: var(--console-surface); color: var(--console-strong); box-shadow: 0 1px 3px #0001; }
.preview {
  background: var(--console-page);
  color: var(--console-strong);
  border: 1px solid var(--console-line);
}
.preview-card, .preview-period { border-color: var(--console-line); }
.preview-period { color: var(--console-text); background: var(--console-soft); }
.preview-card { background: var(--console-surface); }
.preview-chart { color: var(--preview-accent); }
.preview-button { background: var(--sources-button-from); color: var(--sources-button-foreground); }
.preview[data-mode="dark"][data-theme-color="ink"] .preview-button { background: #ededed; color: #171717; }
@container (min-width: 32rem) {
  .neutral-grid { grid-template-columns: repeat(6, minmax(0, 1fr)); }
}
@container (max-width: 49rem) {
  .preset-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .mini { height: 66px; }
}
@container (max-width: 30rem) {
  .preset-grid { grid-template-columns: 1fr; gap: 6px; }
  .preset-frame { flex-direction: row; align-items: center; gap: 7px; }
  .preset-label { flex: 1; padding-block: 0; }
  .mini { width: 74px; height: 32px; }
  .mini-rail { padding: 3px 4px; }
  .mini-rail i { height: 2px; margin-top: 3px; }
  .mini-rail i:first-child { width: 4px; height: 4px; margin-bottom: 4px; }
  .mini-body { padding: 3px 5px; grid-template-rows: 4px 1fr; gap: 2px; }
  .mini-heading i:first-child, .mini-heading i:last-child { height: 3px; }
  .mini-sheet { padding: 2px; gap: 2px; }
  .mini-sheet i:nth-child(-n+5) { display: none; }
}
</style>
