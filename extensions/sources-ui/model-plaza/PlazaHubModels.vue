<template>
  <p class="border-b border-default px-4 py-3 text-xs leading-5 text-muted md:px-5">
    {{ t('modelPlaza.hub.hint') }}
  </p>
  <table class="block w-full text-left text-sm md:table md:table-fixed">
    <thead class="hidden bg-muted text-xs text-muted md:table-header-group">
      <tr>
        <th class="w-[29%] px-5 py-3 font-medium" scope="col">{{ t('modelPlaza.table.model') }}</th>
        <th class="w-[49%] px-4 py-3 font-medium" scope="col">{{ t('modelPlaza.hub.priceDetails') }}</th>
        <th class="px-4 py-3 font-medium" scope="col">{{ t('modelPlaza.table.groups') }}</th>
      </tr>
    </thead>
    <tbody class="block divide-y divide-default md:table-row-group">
      <tr v-for="{ key, name, primary: { group, hub, rate } } in rows" :key="key"
        class="grid min-w-0 grid-cols-1 gap-3 p-4 align-top hover:bg-muted md:table-row [overflow-wrap:anywhere]">
        <th scope="row" class="min-w-0 text-left font-medium text-highlighted md:px-5 md:py-3">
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
          <span class="mt-2 block text-xs text-default">
            {{ t(`modelPlaza.hub.capabilities.${hub?.capability}`) }}
            <span class="ml-1 font-normal text-muted">{{ formatHubUnits(hub?.units, t) }}</span>
          </span>
        </th>
        <td class="min-w-0 md:px-4 md:py-3">
          <HubPriceList v-if="hub" :hub="hub" :show-official="showOfficial" :translate="t" />
        </td>
        <td class="flex min-w-0 flex-wrap items-center justify-between gap-x-3 border-t border-default text-xs md:table-cell md:border-0 md:px-4 md:py-3">
          <button type="button" class="inline-flex min-h-11 max-w-full flex-wrap items-center gap-1.5 rounded text-left text-xs font-medium text-primary-700 hover:underline dark:text-primary-300"
            @click="$emit('select-group', group.id)">
            <ModelHubIcon :icon="group.model_hub?.icon" class="size-4" />
            <span>{{ group.name }}</span>
            <span class="font-mono text-muted">{{ rate }}x</span>
          </button>
          <div v-if="hub" class="text-xs leading-5 text-muted">
            {{ t('modelPlaza.hub.estimate') }}
            <span class="ml-1 font-mono tabular-nums md:ml-0 md:block">{{ t('modelPlaza.hub.credits', { amount: formatHubCredit(hub.estimated_max_credit) }) }}</span>
          </div>
        </td>
      </tr>
    </tbody>
  </table>
</template>

<script setup lang="ts">
import ModelHubIcon from './ModelHubIcon.vue'
import HubPriceList from './HubPriceList.vue'
import { hubEndpoint } from './hubTypes'
import { formatHubCredit, formatHubUnits, type PlazaRow } from './plazaDisplay'
import type { PlazaTranslate } from './tableMessages'

const { translate: t, showOfficial = true } = defineProps<{ rows: PlazaRow[]; translate: PlazaTranslate; showOfficial?: boolean }>()
defineEmits<{ 'copy-model': [name: string]; 'select-group': [id: number] }>()
</script>
