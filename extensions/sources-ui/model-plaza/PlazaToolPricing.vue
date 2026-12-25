<template>
  <section
    v-if="rows.length"
    class="border-t border-default"
    :aria-labelledby="titleId"
  >
    <header class="space-y-1.5 border-b border-default px-5 py-3">
      <div class="flex flex-wrap items-center gap-2">
        <h3 :id="titleId" class="text-sm font-semibold text-highlighted">
          {{ t('modelPlaza.tools.title') }}
        </h3>
        <span class="text-xs text-muted">
          {{ t('modelPlaza.tools.count', { count: rows.length }) }}
        </span>
      </div>
      <dl class="grid min-w-0 gap-x-3 gap-y-1 text-xs leading-5 text-default sm:grid-cols-[max-content_minmax(0,1fr)]">
        <dt class="font-medium text-highlighted">{{ t('modelPlaza.tools.apiTitle') }}</dt>
        <dd>{{ t('modelPlaza.tools.apiHint') }}</dd>
        <dt class="font-medium text-highlighted">{{ t('modelPlaza.tools.billingTitle') }}</dt>
        <dd>{{ t('modelPlaza.tools.rateHint') }}</dd>
      </dl>
    </header>
    <div class="min-w-0 md:overflow-x-auto">
      <table class="block w-full text-left text-sm md:table">
        <thead class="block bg-muted text-xs text-muted md:table-header-group">
          <tr class="block md:table-row">
            <th scope="col" class="block px-4 font-medium md:table-cell md:px-5">
              <div class="flex items-center">
                {{ t('modelPlaza.tools.tool') }}
                <PlazaMenu :label="t('modelPlaza.tools.idHelp')" :hint="t('modelPlaza.tools.idHint')">
                  <template #trigger>
                    <span aria-hidden="true" class="inline-flex size-4 items-center justify-center rounded-full border border-current font-semibold">?</span>
                  </template>
                </PlazaMenu>
              </div>
            </th>
            <th scope="col" class="hidden px-5 py-3 font-medium md:table-cell">{{ t('modelPlaza.tools.price') }}</th>
            <th scope="col" class="hidden px-5 py-3 font-medium md:table-cell">{{ t('modelPlaza.tools.group') }}</th>
          </tr>
        </thead>
        <tbody class="block divide-y divide-default md:table-row-group">
          <template v-for="row in rows" :key="row.key">
            <tr class="tool-row hover:bg-muted focus-within:bg-muted">
              <th scope="row" class="col-span-full px-5 py-3 font-medium text-highlighted">
                <code class="whitespace-nowrap font-mono text-xs">{{ t(`modelPlaza.tools.names.${row.pricing.tool}`) }}</code>
                <button
                  type="button"
                  class="relative mt-1 flex items-center gap-1 whitespace-nowrap rounded text-xs text-primary-700 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 dark:text-primary-300 max-md:min-h-11"
                  :aria-expanded="openExampleKey === row.key"
                  :aria-controls="`${titleId}-${row.key}`"
                  @click="openExampleKey = openExampleKey === row.key ? null : row.key"
                  @keydown.esc="closeExample($event, row.key)"
                >
                  <span aria-hidden="true">{{ openExampleKey === row.key ? '▾' : '▸' }}</span>
                  <code class="font-mono">{{ plazaToolRequest(row.pricing.tool).method }} {{ plazaToolRequest(row.pricing.tool).endpoint }}</code>
                  <span class="sr-only">{{ t('modelPlaza.tools.requestExample') }}</span>
                </button>
              </th>
              <td class="px-5 py-3 text-highlighted">
                <span class="block text-xs text-muted md:hidden">{{ t('modelPlaza.tools.price') }}</span>
                <span class="whitespace-nowrap font-mono font-semibold">{{ formatPlazaToolPrice(row.pricing.price) }}</span>
                <span class="ml-1 whitespace-nowrap text-xs text-muted">{{ t(`modelPlaza.tools.units.${row.pricing.unit}`) }}</span>
                <span v-if="row.pricing.base_price != null" class="block text-xs text-muted">
                  {{ formatPlazaToolPrice(row.pricing.base_price) }} × {{ row.pricing.rate_multiplier }}
                </span>
              </td>
              <td class="px-5 py-2">
                <span class="block text-xs text-muted md:hidden">{{ t('modelPlaza.tools.group') }}</span>
                <button
                  type="button"
                  class="min-h-11 rounded-lg py-2 text-left text-xs font-medium text-primary-700 transition-colors hover:bg-primary-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 dark:text-primary-300 dark:hover:bg-primary-500/10 md:px-2"
                  :aria-label="t('modelPlaza.table.jumpToGroup', { group: row.group.name })"
                  @click="$emit('select-group', row.group.id)"
                >
                  {{ row.group.name }}
                </button>
              </td>
            </tr>
            <tr v-show="openExampleKey === row.key" :id="`${titleId}-${row.key}`" class="block md:table-row">
              <td colspan="3" class="block min-w-0 px-4 py-3 md:table-cell md:px-5">
                <pre class="w-fit max-w-[calc(100vw-5rem)] whitespace-pre-wrap break-words rounded-md bg-muted p-3 font-mono text-xs text-default"><code>{{ plazaToolCurl(row.pricing.tool) }}</code></pre>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
    <p v-if="hasMediaTools" class="border-t border-default px-5 py-3 text-xs leading-5 text-muted">
      {{ t('modelPlaza.tools.quantityHint') }}
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import PlazaMenu from './PlazaMenu.vue'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'
import { formatPlazaToolPrice, plazaToolCurl, plazaToolRequest, type PlazaToolRow } from './plazaTools'

const props = defineProps<{ rows: PlazaToolRow[]; translate?: PlazaTranslate }>()
defineEmits<{ 'select-group': [groupId: number] }>()
const t: PlazaTranslate = (key, values) => (props.translate ?? translatePlazaTable)(key, values)
const titleId = useId()
const openExampleKey = ref<string | null>(null)
const hasMediaTools = computed(() => props.rows.some(({ pricing }) => ['ocr', 'asr', 'tts'].includes(pricing.tool)))

function closeExample(event: KeyboardEvent, key: string) {
  if (openExampleKey.value !== key || event.isComposing) return
  event.stopPropagation()
  event.preventDefault()
  openExampleKey.value = null
}
</script>

<style scoped>
.tool-row td, pre { overflow-wrap: anywhere; }
.tool-row button { max-width: 100%; overflow-wrap: anywhere; }
@media (max-width: 767px) {
  .tool-row {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 1rem;
    padding: 0.75rem 1rem;
    overflow-wrap: anywhere;
  }

  .tool-row > :is(th, td) { min-width: 0; padding: 0; }
  .tool-row .whitespace-nowrap { white-space: normal; }
  pre { width: 100%; max-width: 100%; }
}
</style>
