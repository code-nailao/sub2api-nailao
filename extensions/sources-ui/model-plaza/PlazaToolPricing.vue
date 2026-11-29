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
          <tr v-for="row in rows" :key="row.key">
            <th scope="row" class="px-5 py-3 font-medium text-gray-800 dark:text-dark-100">
              {{ t(`modelPlaza.tools.names.${row.pricing.tool}`) }}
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
        </tbody>
      </table>
    </div>
    <p v-if="hasMediaTools" class="border-t border-gray-100 px-5 py-3 text-xs leading-5 text-gray-500 dark:border-dark-700/60 dark:text-dark-400">
      {{ t('modelPlaza.tools.quantityHint') }}
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'
import { formatPlazaToolPrice, type PlazaToolRow } from './plazaTools'

const props = defineProps<{ rows: PlazaToolRow[]; translate?: PlazaTranslate }>()
defineEmits<{ 'select-group': [groupId: number] }>()
const t: PlazaTranslate = (key, values) => (props.translate ?? translatePlazaTable)(key, values)
const titleId = useId()
const hasMediaTools = computed(() => props.rows.some(({ pricing }) => ['ocr', 'asr', 'tts'].includes(pricing.tool)))
</script>
