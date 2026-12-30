<template>
  <p class="border-b border-default px-4 py-3 text-xs leading-5 text-muted md:px-5">
    {{ t('modelPlaza.hub.hint') }}
  </p>
  <table class="block w-full text-left text-sm md:table md:table-fixed">
    <thead class="hidden bg-muted text-xs text-muted md:table-header-group">
      <tr>
        <th class="w-[32%] px-5 py-3 font-medium" scope="col">{{ t('modelPlaza.table.model') }}</th>
        <th class="w-[24%] px-4 py-3 font-medium" scope="col">{{ t('modelPlaza.hub.usage') }}</th>
        <th class="px-4 py-3 font-medium" scope="col">{{ t('modelPlaza.hub.estimate') }}</th>
        <th class="px-4 py-3 font-medium" scope="col">{{ t('modelPlaza.table.groups') }}</th>
      </tr>
    </thead>
    <tbody class="block divide-y divide-default md:table-row-group">
      <tr v-for="{ key, name, primary: { group, hub, rate } } in rows" :key="key"
        class="grid min-w-0 grid-cols-2 items-center gap-x-3 gap-y-2 p-4 hover:bg-muted md:table-row">
        <th scope="row" class="col-span-full min-w-0 text-left font-medium text-highlighted md:px-5 md:py-3">
          <button type="button" data-copy-model
            class="inline-flex min-h-11 max-w-full items-center gap-2 rounded text-left hover:text-primary-600 md:min-h-8"
            :aria-label="t('modelPlaza.table.copyModelId', { model: name })"
            @click="$emit('copy-model', name)">
            <span class="min-w-0">{{ name }}</span>
            <svg class="size-4 shrink-0 text-muted" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
              <rect x="9" y="9" width="12" height="12" rx="2" />
              <path stroke-linecap="round" d="M15 6V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h1" />
            </svg>
          </button>
          <span v-if="hub?.name && hub.name !== name" class="block text-xs font-normal text-muted">{{ hub.name }}</span>
          <code class="block text-xs font-normal text-muted">POST {{ hubEndpoint(hub?.capability ?? '') }}</code>
        </th>
        <td class="col-span-full min-w-0 text-xs md:px-4 md:py-3">
          <span class="font-medium text-highlighted">{{ t(`modelPlaza.hub.capabilities.${hub?.capability}`) }}</span>
          <span class="ml-2 text-muted md:ml-0 md:mt-1 md:block">{{ formatHubUnits(hub?.units, t) }}</span>
        </td>
        <td class="min-w-0 md:px-4 md:py-3">
          <span class="block text-xs text-muted md:hidden">{{ t('modelPlaza.hub.estimate') }}</span>
          <span v-if="hub" class="font-mono font-semibold text-highlighted">${{ formatHubCredit(hub.estimated_max_credit) }}</span>
        </td>
        <td class="min-w-0 md:px-4 md:py-3">
          <button type="button" class="inline-flex min-h-11 max-w-full flex-wrap items-center gap-1.5 rounded text-left text-xs font-medium text-primary-700 hover:underline dark:text-primary-300"
            @click="$emit('select-group', group.id)">
            <ModelHubIcon :icon="group.model_hub?.icon" class="size-4" />
            <span>{{ group.name }}</span>
            <span class="font-mono text-muted">{{ rate }}x</span>
          </button>
        </td>
      </tr>
    </tbody>
  </table>
</template>

<script setup lang="ts">
import ModelHubIcon from './ModelHubIcon.vue'
import { hubEndpoint } from './hubTypes'
import { formatHubCredit, formatHubUnits, type PlazaRow } from './plazaDisplay'
import type { PlazaTranslate } from './tableMessages'

const { translate: t } = defineProps<{ rows: PlazaRow[]; translate: PlazaTranslate }>()
defineEmits<{ 'copy-model': [name: string]; 'select-group': [id: number] }>()
</script>
