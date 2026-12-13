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
      <p class="text-xs leading-5 text-gray-600 dark:text-dark-300">{{ t('modelPlaza.tools.fixedPriceHint') }}</p>
    </header>
    <div class="md:overflow-x-auto">
      <table class="block w-full text-left text-sm md:table">
        <thead class="hidden bg-gray-50 text-xs text-gray-500 dark:bg-dark-900/30 dark:text-dark-400 md:table-header-group">
          <tr>
            <th scope="col" class="px-5 py-3 font-medium">{{ t('modelPlaza.tools.tool') }}</th>
            <th scope="col" class="px-5 py-3 font-medium">{{ t('modelPlaza.tools.price') }}</th>
            <th scope="col" class="px-5 py-3 font-medium">{{ t('modelPlaza.tools.group') }}</th>
          </tr>
        </thead>
        <tbody class="block divide-y divide-gray-100 dark:divide-dark-700/50 md:table-row-group">
          <template v-for="row in rows" :key="row.key">
            <tr class="tool-row">
              <th scope="row" class="col-span-full px-5 py-3 font-medium text-gray-800 dark:text-dark-100">
                <code class="whitespace-nowrap font-mono text-xs">{{ t(`modelPlaza.tools.names.${row.pricing.tool}`) }}</code>
                <button
                  type="button"
                  class="mt-1 flex items-center gap-1 whitespace-nowrap rounded text-xs text-primary-700 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 dark:text-primary-300 max-md:min-h-11"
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
                <span class="block text-xs text-gray-500 dark:text-dark-400 md:hidden">{{ t('modelPlaza.tools.price') }}</span>
                <span class="whitespace-nowrap font-mono font-semibold">{{ formatPlazaToolPrice(row.pricing.price) }}</span>
                <span class="ml-1 whitespace-nowrap text-xs text-gray-500 dark:text-dark-400">{{ t(`modelPlaza.tools.units.${row.pricing.unit}`) }}</span>
              </td>
              <td class="px-5 py-2">
                <span class="block text-xs text-gray-500 dark:text-dark-400 md:hidden">{{ t('modelPlaza.tools.group') }}</span>
                <button
                  type="button"
                  class="min-h-11 rounded-lg py-2 text-left text-xs font-medium text-primary-700 transition hover:bg-primary-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 dark:text-primary-300 dark:hover:bg-primary-500/10 md:px-2"
                  :aria-label="t('modelPlaza.table.jumpToGroup', { group: row.group.name })"
                  @click="$emit('select-group', row.group.id)"
                >
                  {{ row.group.name }}
                </button>
              </td>
            </tr>
            <tr v-show="openExampleKey === row.key" :id="`${titleId}-${row.key}`" class="block md:table-row">
              <td colspan="3" class="block px-5 py-3 md:table-cell">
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
const hasMediaTools = computed(() => props.rows.some(({ pricing }) => ['ocr', 'asr', 'tts'].includes(pricing.tool)))
</script>

<style scoped>
@media (max-width: 767px) {
  .tool-row {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 1rem;
    padding: 0.75rem 1rem;
    overflow-wrap: anywhere;
  }

  .tool-row > :is(th, td) { padding: 0; }
  .tool-row .whitespace-nowrap { white-space: normal; }
  .tool-row button { max-width: 100%; overflow-wrap: anywhere; }
  pre { width: 100%; max-width: 100%; overflow-wrap: anywhere; }
}
</style>
