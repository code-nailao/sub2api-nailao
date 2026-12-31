<template>
  <div class="space-y-5">
    <section
      v-for="section in sections"
      :key="section.platform"
      class="su-card min-w-0 overflow-hidden border bg-default shadow-card"
      :class="platformBorderStrongClass(section.platform)"
    >
      <header class="flex flex-wrap items-center gap-2 border-b border-default px-4 py-3 md:px-5">
        <ModelHubIcon v-if="section.platform === HUB_SEGMENT" class="size-4" />
        <PlazaPlatformIcon
          v-else-if="section.platform !== CN_SEGMENT"
          :platform="section.platform"
          class="!h-3.5 !w-3.5"
        />
        <span
          v-else
          class="flex h-6 w-6 items-center justify-center rounded-md bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
        >
          <svg class="h-4 w-4" aria-hidden="true" focusable="false" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M20 7l-8-4-8 4m16 0l-8 4m8-4v10l-8 4m0-10L4 7m8 4v10M4 7v10l8 4" />
          </svg>
        </span>
        <h2 class="min-w-0 text-base font-semibold text-highlighted">{{ section.label }}</h2>
        <span v-if="section.rows.length > 0" class="text-xs text-muted">
          {{ t('modelPlaza.section.models', { count: section.rows.length }) }}
        </span>
        <span v-if="section.note" class="min-w-0 text-xs text-emerald-700 dark:text-emerald-400">
          {{ section.note }}
        </span>
      </header>
      <PlazaHubModels
        v-if="section.platform === HUB_SEGMENT"
        :rows="section.rows"
        :show-official="showOfficial"
        :translate="t"
        @select-group="$emit('select-group', $event)"
        @copy-model="$emit('copy-model', $event)"
      />
      <PlazaModelTable
        v-else-if="section.rows.length > 0"
        :rows="section.rows"
        :show-groups="showGroups"
        :is-group-mode="isGroupMode"
        :show-official="showOfficial"
        :translate="translate"
        @select-group="$emit('select-group', $event)"
        @copy-model="$emit('copy-model', $event)"
      />
      <slot name="section-footer" :section="section" />
    </section>
  </div>
</template>

<script setup lang="ts">
import PlazaModelTable from './PlazaModelTable.vue'
import PlazaPlatformIcon from './PlazaPlatformIcon.vue'
import ModelHubIcon from './ModelHubIcon.vue'
import PlazaHubModels from './PlazaHubModels.vue'
import { CN_SEGMENT, HUB_SEGMENT, type PlazaRow } from './plazaDisplay'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'

const props = withDefaults(defineProps<{
  sections: { platform: string; label: string; note?: string; rows: PlazaRow[] }[]
  showGroups?: boolean
  isGroupMode?: boolean
  showOfficial?: boolean
  translate?: PlazaTranslate
}>(), { showOfficial: true })

defineEmits<{
  'select-group': [id: number]
  'copy-model': [name: string]
}>()

function t(key: string, values?: Record<string, string | number>): string {
  return (props.translate ?? translatePlazaTable)(key, values)
}

// Keep Main's existing platform card borders in both independent builds.
const platformBorders: Record<string, string> = {
  anthropic: 'border-orange-500/35 dark:border-orange-500/30',
  openai: 'border-green-500/35 dark:border-green-500/30',
  antigravity: 'border-purple-500/35 dark:border-purple-500/30',
  gemini: 'border-blue-500/35 dark:border-blue-500/30',
  grok: 'border-zinc-800/35 dark:border-zinc-500/35',
  kimi: 'border-pink-500/35 dark:border-pink-500/30',
  zhipu: 'border-indigo-500/35 dark:border-indigo-500/30',
  deepseek: 'border-teal-500/35 dark:border-teal-500/30',
  minimax: 'border-rose-500/35 dark:border-rose-500/30',
  opencode_go: 'border-amber-500/35 dark:border-amber-500/30',
  typesafe: 'border-sky-500/35 dark:border-sky-500/30',
  command_code: 'border-neutral-500/35 dark:border-neutral-500/30',
  cline: 'border-violet-500/35 dark:border-violet-500/30',
  composite: 'border-cyan-500/35 dark:border-cyan-500/30',
}

function platformBorderStrongClass(platform: string): string {
  return Object.prototype.hasOwnProperty.call(platformBorders, platform)
    ? platformBorders[platform]
    : 'border-gray-300 dark:border-dark-600'
}
</script>
