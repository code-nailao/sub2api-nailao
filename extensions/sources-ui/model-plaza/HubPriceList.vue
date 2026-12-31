<template>
  <p v-if="!prices.length" class="text-xs text-muted">
    {{ t('modelPlaza.hub.notQuoted') }}
  </p>
  <div v-else data-hub-prices>
    <div :id="listID" role="table" :aria-label="hub.id" class="text-xs leading-5">
      <div role="row" class="quote mb-1 text-muted" :class="{ official: showOfficial }">
        <span role="columnheader">{{ t('modelPlaza.hub.spec') }}</span>
        <span role="columnheader" class="text-right">{{ t('modelPlaza.hub.unitPrice') }}</span>
        <span v-if="showOfficial" role="columnheader" class="text-right">{{ t('modelPlaza.hub.officialPrice') }}</span>
      </div>
      <div
        v-for="(price, index) in visiblePrices" :key="index" role="row"
        class="quote border-t border-default py-1.5" :class="{ official: showOfficial }"
      >
        <span role="rowheader">
          <span v-if="label(price)" class="tier block font-medium text-default">{{ label(price) }}</span>
          <span class="text-muted">{{ hubPriceUnit(price, t) }}</span>
          <span v-if="price.estimated" class="ml-1 text-muted">· {{ t('modelPlaza.hub.approx') }}</span>
        </span>
        <span role="cell" class="text-right font-mono font-semibold tabular-nums text-highlighted">
          {{ t('modelPlaza.hub.credits', { amount: formatHubPrice(price.credit, price.unit) }) }}
        </span>
        <span v-if="showOfficial" role="cell" class="text-right font-mono tabular-nums text-muted">
          US${{ formatHubPrice(price.usd, price.unit) }}
        </span>
      </div>
    </div>
    <button
      v-if="prices.length > previewCount" type="button" :aria-expanded="expanded"
      :aria-controls="listID"
      class="inline-flex min-h-11 items-center gap-1 rounded text-xs font-medium text-primary-700 hover:underline focus-visible:outline focus-visible:outline-offset-2 md:min-h-8 dark:text-primary-300"
      @click="expanded = !expanded"
    >
      {{ expanded ? t('modelPlaza.hub.collapse') : t('modelPlaza.hub.expand', { count: prices.length - previewCount }) }}
      <svg class="size-3.5" :class="{ 'rotate-180': expanded }" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="m4 6 4 4 4-4" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </button>
    <p v-if="hasVideoEstimate" class="mt-1 text-xs leading-5 text-muted">{{ t('modelPlaza.hub.videoEstimate') }}</p>
    <p v-if="hasVideoInput" class="mt-1 text-xs leading-5 text-muted">{{ t('modelPlaza.hub.videoInput') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { formatHubPrice, hubPriceUnit, hubPriceVariant, hubReferencePrices } from './hubPrices'
import type { PlazaHubModel, PlazaHubReferencePrice } from './types'
import type { PlazaTranslate } from './tableMessages'

const { hub, translate: t, showOfficial } = defineProps<{
  hub: PlazaHubModel
  showOfficial: boolean
  translate: PlazaTranslate
}>()
const listID = useId()
const expanded = ref(false)
const previewCount = 3
// Keep a variant's resolutions together so the preview compares like-for-like rates.
const prices = computed(() => {
  const groups = new Map<string, PlazaHubReferencePrice[]>()
  for (const item of hubReferencePrices(hub)) {
    const name = [item.unit, item.variant, item.quality].join('/')
    const rows = groups.get(name)
    if (rows) rows.push(item)
    else groups.set(name, [item])
  }
  return [...groups.values()].flat()
})
const visiblePrices = computed(() => expanded.value ? prices.value : prices.value.slice(0, previewCount))
const hasVideoEstimate = computed(() => hub.capability === 'video'
  && prices.value.some(p => p.unit === 'second' && p.estimated))
const hasVideoInput = computed(() => prices.value.some(p => p.variant === 'video_input'))

function label(price: PlazaHubReferencePrice): string {
  return [hubPriceVariant(price, t), price.resolution, price.quality].filter(Boolean).join(' · ')
}
</script>

<style scoped>
[data-hub-prices] { container-type: inline-size; }
.quote {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 38%);
  column-gap: 0.5rem;
  align-items: center;
  overflow-wrap: anywhere;
}
.quote.official {
  grid-template-columns: minmax(0, 1fr) minmax(0, 31%) minmax(0, 28%);
}
/* The table can be narrow inside a dashboard even on a wide viewport. */
@container (max-width: 25rem) {
  .quote.official { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .quote.official [role="columnheader"]:first-child { display: none; }
  .quote.official [role="rowheader"] { grid-column: 1 / -1; }
  .quote.official > :nth-child(2) { text-align: left; }
  .quote.official .tier { display: inline; margin-right: 0.5rem; }
  .quote [role="cell"] { word-break: keep-all; }
}
</style>
