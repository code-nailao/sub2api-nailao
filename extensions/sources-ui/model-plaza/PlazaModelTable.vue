<template>
  <div class="model-table" role="region" :aria-label="t('modelPlaza.table.paidPrice')" tabindex="0">
    <table class="block w-full table-auto border-collapse text-sm tabular-nums md:table md:min-w-[980px]">
      <colgroup class="hidden md:table-column-group">
        <col class="w-[24%]" />
        <col class="w-[12%]" />
        <col class="w-[12%]" />
        <col class="w-[18%]" />
        <col class="w-[11%]" />
        <col class="w-[9%]" />
        <col v-if="showGroups" class="w-[14%]" />
      </colgroup>
      <thead class="hidden md:table-header-group">
        <tr class="text-xs font-semibold uppercase tracking-wider text-muted">
          <th scope="col" rowspan="2" class="border-r border-default py-2.5 pl-5 pr-4 text-left align-middle">
            {{ t('modelPlaza.table.model') }}
          </th>
          <th scope="colgroup" colspan="4" class="pt-2 text-center">
            <div class="border-b border-default pb-2">
              {{ t('modelPlaza.table.paidPrice') }}
              <span class="ml-1 font-normal normal-case text-muted">{{ tableUnit }}</span>
            </div>
          </th>
          <th scope="col" rowspan="2" class="border-l border-default py-2.5 text-center align-middle">
            {{ t('modelPlaza.table.rate') }}
          </th>
          <th v-if="showGroups" rowspan="2" class="border-l border-default py-2.5 pl-4 pr-5 text-left align-middle">
            {{ t('modelPlaza.table.groups') }}
          </th>
        </tr>
        <tr class="border-b border-default text-center text-[11px] font-medium leading-4 tracking-wide text-muted">
          <th v-for="column in tokenColumns" scope="col" :key="column.priceKey" class="px-3 py-2 font-medium">{{ t(column.labelKey) }}</th>
        </tr>
      </thead>
      <tbody class="block md:table-row-group">
        <tr
          v-for="row in sortedRows"
          :key="row.key"
          class="model-row border-b border-default align-top transition-colors last:border-b-0 hover:bg-muted"
        >
          <!-- 模型名与徽章 -->
          <td class="col-span-full border-r border-default py-3 pl-5 pr-4">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="inline-flex min-w-0 items-center gap-1 max-md:w-full max-md:justify-between">
                <span class="min-w-0 break-words font-medium text-highlighted">{{ row.name }}</span>
                <button
                  type="button"
                  data-copy-model
                  class="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-lg bg-primary-50 text-primary-700 transition-colors hover:bg-gray-100 hover:text-primary-600 dark:bg-primary-500/10 dark:text-primary-300 dark:hover:bg-dark-700 dark:hover:text-primary-400 md:h-8 md:w-8 md:rounded-md md:bg-transparent md:text-muted md:dark:bg-transparent"
                  :title="t('modelPlaza.table.copyModelId', { model: row.name })"
                  :aria-label="t('modelPlaza.table.copyModelId', { model: row.name })"
                  @click="emit('copy-model', row.name)"
                >
                  <svg class="h-4 w-4" aria-hidden="true" focusable="false" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z" />
                  </svg>
                </button>
              </span>
              <span v-if="isGroupMode" class="text-xs text-muted md:hidden">{{ row.primary.group.name }}</span>
              <span
                v-if="billingMode(row.primary.model) !== BILLING_MODE_TOKEN"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
              >
                {{ billingModeLabel(row.primary.model) }}
              </span>
              <span
                v-if="row.primary.model.long_context_basis === 'marginal'"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="t('modelPlaza.table.tierHintMarginal')"
              >
                {{ t('modelPlaza.table.marginalBadge') }}
              </span>
              <span
                v-for="[effort, multiplier] in reasoningEffortMultipliers(row.primary.model)"
                :key="effort"
                class="rounded-md bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
                :title="t('modelPlaza.table.reasoningMultiplierHint', { effort, multiplier })"
              >
                {{ t('modelPlaza.table.reasoningMultiplierBadge', { effort, multiplier }) }}
              </span>
              <span
                v-for="period in timePeriods(row.primary.model)"
                :key="period.start_time"
                class="rounded-md bg-sky-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-sky-700 dark:bg-sky-900/20 dark:text-sky-300"
                :title="timePricingHint(row, period)"
              >
                {{ formatTimeWindow(period) }} ×{{ period.multiplier }}
              </span>
            </div>
          </td>

          <!-- token 计价：输入 / 输出 / 缓存写 / 缓存读，多档时每档一组 -->
          <template v-if="billingMode(row.primary.model) === BILLING_MODE_TOKEN">
            <td v-for="column in tokenColumns" :key="column.priceKey" class="px-3 py-3">
              <span class="block text-xs text-muted md:hidden">
                <template v-if="column.priceKey.startsWith('cache_')">{{ t('modelPlaza.table.cache') }} </template>{{ t(column.labelKey) }}
              </span>
              <div
                v-for="(line, idx) in cellLines(row, column)"
                :key="idx"
                class="mb-1.5 last:mb-0"
              >
                <div v-if="line.paid" class="whitespace-nowrap leading-5">
                  <span
                    v-if="line.label"
                    :class="{ 'md:hidden': column.priceKey !== 'input_price' }"
                    class="mr-1 font-sans text-[11px] font-normal text-muted"
                  >{{ line.label }}</span>
                  <span class="font-mono font-semibold text-highlighted">{{ line.paid }}</span>
                </div>
                <div
                  v-if="line.extra"
                  class="whitespace-nowrap font-mono text-[11px] leading-4 text-muted"
                >
                  {{ line.extra }}
                </div>
                <div
                  v-if="line.official || line.officialExtra"
                  :title="officialHint(row)"
                  class="whitespace-nowrap font-mono text-[11px] leading-4 text-muted"
                >
                  {{ t('modelPlaza.table.officialShort') }} {{ line.official }}
                  <span v-if="line.officialExtra" class="ml-1">{{ line.officialExtra }}</span>
                </div>
              </div>
            </td>
          </template>

          <!-- 按次 / 按张计费：价格合并到实付分区 -->
          <td v-else colspan="4" class="col-span-full px-3 py-3">
            <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
              <span class="font-mono font-semibold text-highlighted">
                {{ paidRequestPrice(row.primary.model.pricing?.per_request_price ?? row.primary.model.pricing?.image_input_price, row.primary) }}
              </span>
              <span class="text-xs text-muted">{{ perUnitSuffix(row.primary.model) }}</span>
              <span
                v-if="showOfficial && row.official?.input_price != null"
                class="font-mono text-[10px] text-muted"
              >
                {{ t('modelPlaza.table.officialShort') }} {{ officialPrice(row.official.input_price, officialCurrency(row.official)) }}
                <span class="font-sans">{{ t('modelPlaza.table.unitPerMillionNeutral') }}</span>
              </span>
            </div>
            <div
              v-for="tier in imageConditionPrices(row.primary)"
              :key="tier.label"
              class="mt-1 flex flex-wrap items-baseline gap-x-2 text-xs"
            >
              <span class="text-muted">{{ tier.label }}</span>
              <span class="whitespace-nowrap font-mono text-highlighted">{{ tier.price }} {{ perUnitSuffix(row.primary.model) }}</span>
            </div>
          </td>

          <!-- 倍率（悬停给出「单价 × 倍率 = 实付」的算式） -->
          <td
            class="col-span-full row-start-2 border-l border-default px-2 py-3 text-center align-top font-mono text-xs max-md:flex max-md:flex-wrap max-md:items-center max-md:gap-1"
            :title="rateFormula(row)"
          >
            <span class="mr-auto font-sans text-muted md:hidden">
              {{ t('modelPlaza.table.paidPrice') }}
              <template v-if="billingMode(row.primary.model) === BILLING_MODE_TOKEN">{{ tableUnit }}</template>
            </span>
            <span class="font-sans text-muted md:hidden">{{ t('modelPlaza.table.rate') }}</span>
            <div v-if="row.primary.personal" class="text-muted line-through">
              {{ row.primary.group.rate_multiplier }}x
            </div>
            <div class="font-bold text-primary-600 dark:text-primary-400">{{ offeringRate(row.primary) }}x</div>
            <div v-if="!isGroupMode && row.offerings.length > 1 && hasComparableOfferings(row)" class="mt-0.5 font-sans text-[10px] font-normal text-muted">
              {{ t('modelPlaza.table.lowest') }}
            </div>
          </td>

          <!-- 可用分组：列出提供该模型的全部可见分组及各自倍率 -->
          <td v-if="showGroups" class="col-span-full border-l border-default py-3 pl-4 pr-5 align-top">
            <PlazaMenu inline-mobile>
              <template #trigger>
                <span class="sr-only">{{ row.name }}</span>
                <span class="shrink-0 md:sr-only">{{ t('modelPlaza.table.groups') }}</span>
                <span class="mr-auto min-w-0 text-primary-700 dark:text-primary-300 md:hidden">{{ row.primary.group.name }}</span>
                <span class="shrink-0">{{ t('modelPlaza.table.groupCount', { count: row.offerings.length }) }}</span>
                <svg class="h-3.5 w-3.5 transition-transform group-open:rotate-180" aria-hidden="true" focusable="false" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 8.25l-7.5 7.5-7.5-7.5" />
                </svg>
              </template>
              <template #default="{ close }">
                <button
                  v-for="offering in row.offerings"
                  :key="offering.group.id"
                  type="button"
                  class="flex w-full items-center justify-between gap-2 px-2 py-1.5 text-left text-xs"
                  :title="t('modelPlaza.table.jumpToGroup', { group: offering.group.name })"
                  @click="close(false); selectGroup($event, offering.group.id)"
                >
                  <span class="min-w-0">{{ offering.group.name }}</span>
                  <span class="shrink-0 font-mono font-semibold text-primary-600 dark:text-primary-400">{{ offeringRate(offering) }}x</span>
                </button>
              </template>
            </PlazaMenu>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick } from 'vue'
import PlazaMenu from './PlazaMenu.vue'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'
import {
  BILLING_MODE_IMAGE,
  BILLING_MODE_TOKEN
} from './types'
import type { PlazaModel, PlazaTimePricingPeriod, UserPricingInterval } from './types'
import {
  billingMode,
  pricingCurrency,
  officialCurrency,
  currencySymbol,
  hasComparableOfferings,
  formatTimeWindow,
  offeringRate,
  officialIntervals,
  officialPrice,
  paidPrice,
  paidRequestPrice,
  sortPlazaRows,
  tierLabel,
  tokenIntervals,
  type PlazaOffering,
  type PlazaRow
} from './plazaDisplay'

const props = withDefaults(defineProps<{
  rows: PlazaRow[]
  /** 是否展示「可用分组」列：按最低价展示时才有意义。 */
  showGroups?: boolean
  /** 当前是否选中了单个分组（选中时分组信息已在页头展示）。 */
  isGroupMode?: boolean
  showOfficial?: boolean
  translate?: PlazaTranslate
}>(), { showOfficial: true })

const emit = defineEmits<{
  /** 点「可用分组」里的某个分组：整表切到该分组的实付价。 */
  'select-group': [id: number]
  'copy-model': [name: string]
}>()

const REASONING_EFFORT_LEVELS = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'] as const

function t(key: string, values?: Record<string, string | number>): string {
  return (props.translate ?? translatePlazaTable)(key, values)
}

function selectGroup(event: MouseEvent, id: number) {
  // The group column disappears after selection. Keep keyboard focus in the same row.
  const row = (event.currentTarget as HTMLElement).closest('tr')
  emit('select-group', id)
  if (event.detail === 0) void nextTick(() => row?.querySelector<HTMLButtonElement>('[data-copy-model]')?.focus())
}

type PriceKey = 'input_price' | 'output_price' | 'cache_write_price' | 'cache_read_price'

interface PriceColumn {
  priceKey: PriceKey
  labelKey: string
}

const tokenColumns: PriceColumn[] = [
  { priceKey: 'input_price', labelKey: 'modelPlaza.table.input' },
  { priceKey: 'output_price', labelKey: 'modelPlaza.table.output' },
  { priceKey: 'cache_write_price', labelKey: 'modelPlaza.table.cacheWrite' },
  { priceKey: 'cache_read_price', labelKey: 'modelPlaza.table.cacheRead' }
]

/** 单元格内的一行：档位标签 + 实付价 + 附加价（1h/12h 缓存写入）+ 官方参考价。 */
interface CellLine {
  label: string
  paid: string
  extra: string
  official: string
  officialExtra?: string
}

const sortedRows = computed(() => sortPlazaRows(props.rows))

const tableUnit = computed(() => {
  const currencies = new Set(props.rows.map((row) => pricingCurrency(row.primary.model)))
  if (currencies.size === 1 && currencies.has('CREDIT')) return t('modelPlaza.table.creditUnitPerMillion')
  return `${currencies.size === 1 ? currencySymbol([...currencies][0]) + ' ' : ''}${t('modelPlaza.table.unitPerMillionNeutral')}`
})

/** Only matching tier sets share rows; all other reference tiers get their own labelled lines. */
function referenceTiersAlign(model: PlazaModel): boolean {
  const paid = tokenIntervals(model)
  const reference = officialIntervals(model)
  return paid.length > 0 && paid.length === reference.length && paid.every((tier, index) =>
    tier.min_tokens === reference[index].min_tokens && tier.max_tokens === reference[index].max_tokens,
  )
}

function officialHint(row: PlazaRow): string {
  const reference = row.official
  return [reference?.basis, reference?.verified_at, reference?.source_url].filter(Boolean).join(' · ')
}

function officialCacheExtra(source: Pick<UserPricingInterval, 'cache_write_1h_price' | 'cache_write_12h_price'> | null | undefined, row: PlazaRow): string {
  if (!source) return ''
  const currency = officialCurrency(row.official)
  return [
    source.cache_write_1h_price != null ? `1h ${officialPrice(source.cache_write_1h_price, currency)}` : '',
    source.cache_write_12h_price != null ? `12h ${officialPrice(source.cache_write_12h_price, currency)}` : '',
  ].filter(Boolean).join(' · ')
}

/** 缓存写入的长时段单价：1h / 12h 只在配置了独立价格时展示。 */
function extraCache(
  source: { cache_write_1h_price?: number | null; cache_write_12h_price?: number | null } | null | undefined,
  offering: PlazaOffering
): string {
  if (!source) return ''
  const parts: string[] = []
  if (source.cache_write_1h_price != null) parts.push(`1h ${paidPrice(source.cache_write_1h_price, offering)}`)
  if (source.cache_write_12h_price != null) parts.push(`12h ${paidPrice(source.cache_write_12h_price, offering)}`)
  return parts.join(' · ')
}

function cellLines(row: PlazaRow, column: PriceColumn): CellLine[] {
  const model = row.primary.model
  const intervals = tokenIntervals(model)
  const references = props.showOfficial ? officialIntervals(model) : []
  const separateReferences = references.length > 0 && !referenceTiersAlign(model)
  const paidLines: CellLine[] = (intervals.length ? intervals : [model.pricing]).map((pricing, index) => {
    const official = !props.showOfficial || separateReferences ? null
      : references.length ? references[index] : row.official
    return {
      label: intervals.length ? tierLabel(intervals[index]) : '',
      paid: paidPrice(pricing?.[column.priceKey], row.primary),
      extra: column.priceKey === 'cache_write_price' ? extraCache(pricing, row.primary) : '',
      official: official?.[column.priceKey] != null ? officialPrice(official[column.priceKey], officialCurrency(row.official)) : '',
      officialExtra: column.priceKey === 'cache_write_price' ? officialCacheExtra(official, row) : '',
    }
  })
  if (separateReferences) {
    for (const reference of references) {
      const value = reference[column.priceKey]
      paidLines.push({
        label: '', paid: '', extra: '',
        official: `${tierLabel(reference)} ${officialPrice(value, officialCurrency(row.official))}`,
        officialExtra: column.priceKey === 'cache_write_price' ? officialCacheExtra(reference, row) : '',
      })
    }
  }
  return paidLines
}

function billingModeLabel(model: PlazaModel): string {
  return billingMode(model) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perImage')
    : t('modelPlaza.table.perRequest')
}

function perUnitSuffix(model: PlazaModel): string {
  return billingMode(model) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perUnitImage')
    : t('modelPlaza.table.perUnitRequest')
}

function imageConditionPrices(offering: PlazaOffering) {
  const { model } = offering
  if (model.platform !== 'openai' || billingMode(model) !== BILLING_MODE_IMAGE) return []
  const intervals = model.pricing?.intervals ?? []
  const lines: { label: string; price: string }[] = []
  const large = intervals.find(iv => iv.tier_label === 'size>2560')
  if (large?.per_request_price != null) {
    lines.push({ label: t('modelPlaza.table.imageLargeSize'), price: paidRequestPrice(large.per_request_price, offering) })
  }
  const qualities = new Map<number, string[]>()
  for (const quality of ['high', 'xhigh', 'max']) {
    const tier = intervals.find(iv => iv.tier_label === 'quality=' + quality)
    if (tier?.per_request_price == null) continue
    const price = tier.per_request_price
    qualities.set(price, [...(qualities.get(price) ?? []), quality])
  }
  for (const [price, names] of qualities) {
    lines.push({ label: 'quality=' + names.join(' / '), price: paidRequestPrice(price, offering) })
  }
  return lines
}

function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap((effort) => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

function timePeriods(model: PlazaModel): PlazaTimePricingPeriod[] {
  return model.time_pricing?.periods ?? []
}

function timePricingHint(row: PlazaRow, period: PlazaTimePricingPeriod): string {
  return t('modelPlaza.table.timePricingRowHint', {
    timezone: row.primary.model.time_pricing?.timezone ?? '',
    rate: offeringRate(row.primary),
    multiplier: period.multiplier
  })
}

/** 倍率单元格的算式：标价 × 倍率 = 实付，按 token 取首档输入价。 */
function rateFormula(row: PlazaRow): string {
  const model = row.primary.model
  const first = tokenIntervals(model)[0]
  const base = first ? first.input_price : model.pricing?.input_price
  if (base == null) return ''
  return t('modelPlaza.table.rateFormula', {
    base: officialPrice(base, pricingCurrency(model)),
    rate: offeringRate(row.primary),
    paid: paidPrice(base, row.primary)
  })
}
</script>

<style scoped>
.model-table:focus-visible { outline-offset: -2px; }
.model-row > td { overflow-wrap: anywhere; }
.model-row:focus-within { background: var(--console-page); }
@media (min-width: 768px) {
  .model-table { overflow-x: auto; }
}

/* Reflow the existing cells so both layouts share every price, tier and action. */
@media (max-width: 767px) {
  .model-row {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.5rem 1rem;
    padding: 0.75rem 1rem;
    overflow-wrap: anywhere;
  }

  .model-row > td {
    min-width: 0;
    padding: 0;
    border-width: 0;
  }

  .model-row .whitespace-nowrap {
    white-space: normal;
  }
}
</style>
