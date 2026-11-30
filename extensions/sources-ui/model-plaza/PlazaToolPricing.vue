<template>
  <section
    v-if="rows.length"
    class="border-t border-gray-100 dark:border-dark-700/60"
    :aria-labelledby="titleId"
  >
    <header class="space-y-1.5 border-b border-gray-100 px-5 py-3 dark:border-dark-700/60">
      <div class="flex flex-wrap items-center gap-2">
        <h3 :id="titleId" class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('modelPlaza.tools.title') }}
        </h3>
        <span class="text-xs text-gray-500 dark:text-dark-400">
          {{ t('modelPlaza.tools.count', { count: rows.length }) }}
        </span>
      </div>
      <p class="text-xs leading-5 text-gray-600 dark:text-dark-300">{{ t('modelPlaza.tools.apiHint') }}</p>
      <p v-if="hasWebTools" class="text-xs leading-5 text-gray-600 dark:text-dark-300">{{ t('modelPlaza.tools.hostedHint') }}</p>
      <p class="text-xs leading-5 text-gray-600 dark:text-dark-300">{{ t('modelPlaza.tools.fixedPriceHint') }}</p>
    </header>
    <div class="overflow-x-auto">
      <table class="w-full text-left text-sm">
        <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-900/30 dark:text-dark-400">
          <tr>
            <th scope="col" class="px-5 py-3 font-medium">{{ t('modelPlaza.tools.tool') }}</th>
            <th scope="col" class="px-5 py-3 font-medium">{{ t('modelPlaza.tools.price') }}</th>
            <th scope="col" class="px-5 py-3 font-medium">{{ t('modelPlaza.tools.group') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700/50">
          <template v-for="row in rows" :key="row.key">
            <tr>
              <th scope="row" class="px-5 py-3 font-medium text-gray-800 dark:text-dark-100">
                <code class="whitespace-nowrap font-mono text-xs">{{ t(`modelPlaza.tools.names.${row.pricing.tool}`) }}</code>
                <button
                  type="button"
                  class="mt-1 flex items-center gap-1 whitespace-nowrap rounded text-xs text-primary-700 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 dark:text-primary-300"
                  :aria-expanded="openExampleKey === row.key"
                  :aria-controls="`${titleId}-${row.key}`"
                  @click="openExampleKey = openExampleKey === row.key ? null : row.key"
                >
                  <span aria-hidden="true">{{ openExampleKey === row.key ? '▾' : '▸' }}</span>
                  <code class="font-mono">{{ plazaToolRequest(row.pricing.tool).method }} {{ plazaToolRequest(row.pricing.tool).endpoint }}</code>
                  <span class="sr-only">{{ t('modelPlaza.tools.requestExample') }}</span>
                </button>
              </th>
              <td class="px-5 py-3 text-gray-900 dark:text-white">
                <span class="whitespace-nowrap font-mono font-semibold">{{ formatPlazaToolPrice(row.pricing.price) }}</span>
                <span class="ml-1 whitespace-nowrap text-xs text-gray-500 dark:text-dark-400">{{ t(`modelPlaza.tools.units.${row.pricing.unit}`) }}</span>
              </td>
              <td class="px-5 py-2">
                <button
                  type="button"
                  class="min-h-11 rounded-lg px-2 py-2 text-left text-xs font-medium text-primary-700 transition hover:bg-primary-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 dark:text-primary-300 dark:hover:bg-primary-500/10"
                  :aria-label="t('modelPlaza.table.jumpToGroup', { group: row.group.name })"
                  @click="$emit('select-group', row.group.id)"
                >
                  {{ row.group.name }}
                </button>
              </td>
            </tr>
            <tr v-show="openExampleKey === row.key" :id="`${titleId}-${row.key}`">
              <td colspan="3" class="px-5 py-3">
                <pre class="w-fit max-w-[calc(100vw-5rem)] whitespace-pre-wrap break-words rounded-md bg-gray-50 p-3 font-mono text-xs text-gray-800 dark:bg-dark-900/50 dark:text-dark-200"><code>{{ plazaToolCurl(row.pricing.tool) }}</code></pre>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
    <p v-if="hasMediaTools" class="border-t border-gray-100 px-5 py-3 text-xs leading-5 text-gray-500 dark:border-dark-700/60 dark:text-dark-400">
      {{ t('modelPlaza.tools.quantityHint') }}
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'
import { formatPlazaToolPrice, plazaToolCurl, plazaToolRequest, type PlazaToolRow } from './plazaTools'

const props = defineProps<{ rows: PlazaToolRow[]; translate?: PlazaTranslate }>()
defineEmits<{ 'select-group': [groupId: number] }>()
const t: PlazaTranslate = (key, values) => (props.translate ?? translatePlazaTable)(key, values)
const titleId = useId()
const openExampleKey = ref<string | null>(null)
const hasWebTools = computed(() => props.rows.some(({ pricing }) => pricing.tool === 'search' || pricing.tool === 'fetch'))
const hasMediaTools = computed(() => props.rows.some(({ pricing }) => ['ocr', 'asr', 'tts'].includes(pricing.tool)))
</script>
