<template>
  <PlazaMenu ref="exportMenu" :label="t('modelPlaza.export.title')">
    <template #trigger>
      <Icon name="download" size="sm" />
    </template>
    <UButton type="button" size="sm" color="neutral" variant="ghost" class="w-full justify-start text-left" @click="exportCsv('view')">
      <Icon name="download" size="xs" class="h-3.5 w-3.5 text-muted" />
      {{ t('modelPlaza.export.view') }}
    </UButton>
    <UButton type="button" size="sm" color="neutral" variant="ghost" class="w-full justify-start text-left" @click="exportCsv('all-groups')">
      <Icon name="download" size="xs" class="h-3.5 w-3.5 text-muted" />
      {{ t('modelPlaza.export.allGroups') }}
    </UButton>
    <UButton type="button" size="sm" color="neutral" variant="ghost" class="w-full justify-start text-left" @click="exportDocument('markdown')">
      <Icon name="download" size="xs" class="h-3.5 w-3.5 text-muted" />
      {{ t('modelPlaza.export.markdown') }}
    </UButton>
    <UButton type="button" size="sm" color="neutral" variant="ghost" class="w-full justify-start text-left" @click="exportDocument('json')">
      <Icon name="download" size="xs" class="h-3.5 w-3.5 text-muted" />
      {{ t('modelPlaza.export.json') }}
    </UButton>
    <UButton type="button" size="sm" color="neutral" variant="ghost" class="w-full justify-start text-left" @click="copyApi">
      <Icon name="link" size="xs" class="h-3.5 w-3.5 text-muted" />
      {{ t('modelPlaza.export.copyApi') }}
    </UButton>
    <p class="px-2.5 pb-1 text-xs leading-4 text-muted">
      {{ t('modelPlaza.export.fullScopeHint') }}
    </p>
    <p class="mt-1 border-t border-default px-2.5 pb-1 pt-2 font-mono text-xs leading-4 text-muted">
      GET {{ apiUrl }}
    </p>
  </PlazaMenu>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import PlazaMenu from '../../../../../extensions/sources-ui/model-plaza/PlazaMenu.vue'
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
const exportMenu = ref<InstanceType<typeof PlazaMenu> | null>(null)
const apiUrl = plazaApiUrl()

function exportCsv(mode: 'view' | 'all-groups') {
  const rows = mode === 'all-groups' ? props.allRows : props.rows
  const stamp = new Date().toISOString().slice(0, 10)
  const suffix = mode === 'all-groups' ? 'all-groups' : props.filenameScope
  const tools = mode === 'all-groups' ? props.allToolRows : props.toolRows
  downloadCsv(`model-plaza-${safeFilename(suffix)}-${stamp}.csv`, buildPlazaCsv(rows, mode, tools))
  exportMenu.value?.close()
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
  exportMenu.value?.close()
}

async function copyApi() {
  await copyToClipboard(apiUrl, t('modelPlaza.export.copied'))
  exportMenu.value?.close()
}
</script>
