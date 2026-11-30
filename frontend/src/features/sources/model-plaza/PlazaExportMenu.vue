<template>
  <details ref="exportMenu" class="group relative">
    <summary
      class="inline-flex h-8 w-8 cursor-pointer list-none items-center justify-center rounded-full text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:text-dark-500 dark:hover:bg-dark-700/60 dark:hover:text-dark-200 [&::-webkit-details-marker]:hidden"
      :title="t('modelPlaza.export.title')"
      :aria-label="t('modelPlaza.export.title')"
    >
      <Icon name="download" size="sm" />
    </summary>
    <div class="absolute right-0 z-30 mt-1 w-72 rounded-xl border border-gray-200 bg-white p-1.5 shadow-lg dark:border-dark-700 dark:bg-dark-800">
      <button
        type="button"
        class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-gray-700 transition-colors hover:bg-gray-50 dark:text-dark-200 dark:hover:bg-dark-700/60"
        @click="exportCsv('view')"
      >
        <Icon name="download" size="xs" class="h-3.5 w-3.5 text-gray-400 dark:text-dark-500" />
        {{ t('modelPlaza.export.view') }}
      </button>
      <button
        type="button"
        class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-gray-700 transition-colors hover:bg-gray-50 dark:text-dark-200 dark:hover:bg-dark-700/60"
        @click="exportCsv('all-groups')"
      >
        <Icon name="download" size="xs" class="h-3.5 w-3.5 text-gray-400 dark:text-dark-500" />
        {{ t('modelPlaza.export.allGroups') }}
      </button>
      <button
        type="button"
        class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-gray-700 transition-colors hover:bg-gray-50 dark:text-dark-200 dark:hover:bg-dark-700/60"
        @click="exportDocument('markdown')"
      >
        <Icon name="download" size="xs" class="h-3.5 w-3.5 text-gray-400 dark:text-dark-500" />
        {{ t('modelPlaza.export.markdown') }}
      </button>
      <button
        type="button"
        class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-gray-700 transition-colors hover:bg-gray-50 dark:text-dark-200 dark:hover:bg-dark-700/60"
        @click="exportDocument('json')"
      >
        <Icon name="download" size="xs" class="h-3.5 w-3.5 text-gray-400 dark:text-dark-500" />
        {{ t('modelPlaza.export.json') }}
      </button>
      <button
        type="button"
        class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-gray-700 transition-colors hover:bg-gray-50 dark:text-dark-200 dark:hover:bg-dark-700/60"
        @click="copyApi"
      >
        <Icon name="link" size="xs" class="h-3.5 w-3.5 text-gray-400 dark:text-dark-500" />
        {{ t('modelPlaza.export.copyApi') }}
      </button>
      <p class="px-2.5 pb-1 text-[10px] leading-4 text-gray-400 dark:text-dark-500">
        {{ t('modelPlaza.export.fullScopeHint') }}
      </p>
      <p class="mt-1 border-t border-gray-100 px-2.5 pb-1 pt-2 font-mono text-[10px] leading-4 text-gray-400 dark:border-dark-700 dark:text-dark-500">
        GET {{ apiUrl }}
      </p>
    </div>
  </details>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { buildPlazaCsv, buildPlazaJson, buildPlazaMarkdown, downloadCsv, downloadText, plazaApiUrl } from './plazaExport'
import type { PlazaRow } from './plazaDisplay'
import type { ModelPlazaResponse } from '@/api/modelPlaza'
import type { PlazaToolRow } from '../../../../../extensions/sources-ui/model-plaza/plazaTools'

const props = defineProps<{
  rows: PlazaRow[]
  allRows: PlazaRow[]
  toolRows?: PlazaToolRow[]
  allToolRows?: PlazaToolRow[]
  response?: ModelPlazaResponse | null
  filenameScope: string
}>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const exportMenu = ref<HTMLDetailsElement | null>(null)
const apiUrl = plazaApiUrl()

function exportCsv(mode: 'view' | 'all-groups') {
  const rows = mode === 'all-groups' ? props.allRows : props.rows
  const stamp = new Date().toISOString().slice(0, 10)
  const suffix = mode === 'all-groups' ? 'all-groups' : props.filenameScope
  const tools = mode === 'all-groups' ? props.allToolRows : props.toolRows
  downloadCsv(`model-plaza-${safeFilename(suffix)}-${stamp}.csv`, buildPlazaCsv(rows, mode, tools))
  closeMenu()
}

function safeFilename(value: string): string {
  return Array.from(value, char => char.charCodeAt(0) < 32 || /[\\/:*?"<>|]/.test(char) ? '-' : char).join('').slice(0, 100) || 'all'
}

function exportDocument(format: 'markdown' | 'json') {
  if (!props.response) return
  const stamp = new Date().toISOString().slice(0, 10)
  const options = { sourceUrl: apiUrl }
  const markdown = format === 'markdown'
  const content = markdown ? buildPlazaMarkdown(props.response, options) : buildPlazaJson(props.response, options)
  downloadText(`model-plaza-all-groups-${stamp}.${markdown ? 'md' : 'json'}`, content,
    markdown ? 'text/markdown;charset=utf-8' : 'application/json;charset=utf-8')
  closeMenu()
}

async function copyApi() {
  await copyToClipboard(apiUrl, t('modelPlaza.export.copied'))
  closeMenu()
}

function closeMenu() {
  if (exportMenu.value) exportMenu.value.open = false
}
</script>
