<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import Icon from '@/components/icons/Icon.vue'
import type { ProbeBatchInput, ProbeBatchSummary } from './api'
import { changesInterval, probeRunsPerDay } from './probeBatches'
import { useProbePolicyText } from './probePolicyMessages'

const props = defineProps<{
  result: ProbeBatchSummary
  input: ProbeBatchInput
  scope: string
  parts: number
  bankLabels: string[]
}>()
const { tr } = useProbePolicyText()
const action = computed(() => props.input.existing_action ?? 'interval')
const groupNames = computed(() => props.result.group_scope?.groups.map(group => group.name) ?? [])
const labels = computed(() => ({
  create: tr('action.create'), update: tr('action.' + action.value), skip: tr('action.skip')
}))
const stats = computed(() => [
  ...(props.input.create_missing ? [['creates', labels.value.create] as const] : []),
  ['updates', labels.value.update], ['skips', labels.value.skip], ['daily_runs', tr('daily')]
] as const)

// Pagination and search are local to the details. Totals and cost approval
// always refer to the complete, unchanged server preview.
const pageSize = 50
const paged = computed(() => props.result.items.length > pageSize)
const query = ref('')
const page = ref(1)
const list = useTemplateRef<HTMLUListElement>('list')
const filtered = computed(() => {
  const term = query.value.trim().toLowerCase()
  if (!term) return props.result.items
  const actions = Object.entries(labels.value).filter(([, label]) => label.toLowerCase().includes(term)).map(([key]) => key)
  return props.result.items.filter(item => actions.includes(item.action) ||
    item.name.toLowerCase().includes(term) || String(item.account_id).includes(term))
})
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const rows = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize))

watch(() => props.result, () => { query.value = '' })
watch(filtered, () => { page.value = 1 })
watch(rows, () => { if (list.value) list.value.scrollTop = 0 }, { flush: 'post' })
</script>

<template>
  <div :class="{ 'probe-policy-pages': paged }">
    <header class="space-y-2 border-b border-default bg-default py-2 sm:py-3">
      <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <h4 class="font-medium text-highlighted">{{ tr('previewTitle') }}</h4>
        <span class="text-xs text-muted">{{ scope }}</span>
      </div>
      <p v-if="groupNames.length" class="max-h-16 overflow-y-auto overscroll-contain text-[13px] text-toned [overflow-wrap:anywhere]"
        :tabindex="groupNames.length > 1 ? 0 : undefined">{{ groupNames.join(' / ') }}</p>
      <dl class="grid gap-x-3 gap-y-1 tabular-nums" :class="input.create_missing ? 'grid-cols-2 sm:grid-cols-4' : 'grid-cols-3'">
        <div v-for="[key, label] in stats" :key="key">
          <dt class="text-xs text-muted">{{ label }}</dt>
          <dd class="text-base font-semibold sm:mt-1 sm:text-xl" :class="key === 'daily_runs' ? 'text-primary' : 'text-highlighted'">
            {{ result[key] }}
          </dd>
        </div>
      </dl>
      <div v-if="bankLabels.length" class="rounded-[var(--su-control-radius)] bg-elevated/50 px-3 py-2 text-xs leading-5 text-toned [overflow-wrap:anywhere]">
        <div class="flex flex-wrap items-baseline gap-x-4">
          <span class="font-medium text-highlighted">{{ tr(action === 'replace' ? 'appliedConfig' : 'newOnly') }}</span>
          <span>{{ tr('model') }} · {{ input.model }}</span>
          <span>{{ tr('guard') }} · {{ tr(input.guard_enabled ? 'on' : 'off') }}</span>
        </div>
        <p class="max-h-20 overflow-y-auto overscroll-contain" :tabindex="bankLabels.length > 1 ? 0 : undefined">
          {{ tr('bank') }} · {{ bankLabels.join(' / ') }}
        </p>
      </div>
      <div class="text-xs leading-4 text-muted sm:leading-5">
        <p v-if="result.updates">{{ tr('hint.' + action) }}</p>
        <p v-if="groupNames.length && (result.updates || result.creates)">{{ tr('groupEffect') }}</p>
        <p v-if="action !== 'disable'">{{ tr(action === 'interval' ? 'intervalDailyHint' : 'dailyHint') }}</p>
        <p v-if="parts > 1">{{ tr('multi', { total: result.items.length, count: parts }) }}</p>
      </div>
    </header>

    <div v-if="paged" class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 border-b border-default py-2 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
      <input v-model="query" type="search" class="input h-8 min-w-0 px-2 text-sm" autocomplete="off" @keydown.esc="query && $event.stopPropagation()"
        :aria-label="tr('find')" :placeholder="tr('find')" />
      <span role="status" class="col-span-full row-start-2 text-xs tabular-nums text-muted sm:col-span-1 sm:row-auto sm:w-48 sm:text-right">
        {{ tr(query.trim() ? 'matches' : 'total', { count: filtered.length }) }}
      </span>
      <nav :aria-label="tr('details')" class="flex items-center gap-1">
        <UButton type="button" size="sm" color="neutral" variant="ghost" class="hidden sm:inline-flex"
          :disabled="page <= 1" @click="page = 1">{{ tr('first') }}</UButton>
        <UButton type="button" size="sm" color="neutral" variant="outline" square :aria-label="tr('previous')" :title="tr('previous')"
          :disabled="page <= 1" @click="page--"><Icon name="chevronLeft" size="sm" aria-hidden="true" /></UButton>
        <span aria-live="polite" class="w-16 text-center text-xs tabular-nums">{{ page }} / {{ pages }}</span>
        <UButton type="button" size="sm" color="neutral" variant="outline" square :aria-label="tr('next')" :title="tr('next')"
          :disabled="page >= pages" @click="page++"><Icon name="chevronRight" size="sm" aria-hidden="true" /></UButton>
        <UButton type="button" size="sm" color="neutral" variant="ghost" class="hidden sm:inline-flex"
          :disabled="page >= pages" @click="page = pages">{{ tr('last') }}</UButton>
      </nav>
    </div>

    <ul v-if="rows.length" ref="list" :aria-label="tr('details')" :tabindex="paged ? 0 : undefined"
      class="divide-y divide-default" :class="{ 'overflow-y-auto overscroll-contain [overflow-anchor:none] [scrollbar-gutter:stable]': paged }">
      <li v-for="row in rows" :key="row.account_id"
        class="grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-4 gap-y-1 py-2.5 sm:grid-cols-[minmax(0,1fr)_9rem_13rem]">
        <span class="font-medium text-highlighted [overflow-wrap:anywhere]">{{ row.name || tr('account', { id: row.account_id }) }}</span>
        <span class="text-[13px]" :class="row.action === 'create' ? 'text-success' : row.action === 'skip' ? 'text-muted' : 'text-default'">
          {{ labels[row.action] }}
        </span>
        <span v-if="row.action !== 'create'" class="col-span-full text-xs tabular-nums text-muted sm:col-span-1 sm:text-right">
          <template v-if="row.action === 'skip'">{{ tr('reason.' + (row.reason || 'other')) }}</template>
          <template v-else-if="changesInterval(action)">
            {{ row.interval_minutes === input.interval_minutes
              ? tr('every', { minutes: row.interval_minutes })
              : tr('intervalChange', { from: row.interval_minutes, to: input.interval_minutes }) }}
            · {{ tr(row.enabled ? 'keepOn' : 'keepOff') }}
          </template>
          <template v-else>
            {{ tr(row.enabled ? 'every' : 'retained', { minutes: row.interval_minutes }) }} ·
            {{ tr('perDay', { daily: row.enabled ? probeRunsPerDay(row.interval_minutes) : 0 }) }}
          </template>
        </span>
      </li>
    </ul>
    <p v-else class="py-6 text-center text-muted">{{ tr(paged ? 'noMatch' : 'empty') }}</p>
  </div>
</template>

<style scoped>
/* A short last page must not collapse the scroller or move the dialog. */
:global(section:has(> .probe-policy-pages)) { height: 100%; }
.probe-policy-pages {
  display: grid;
  height: 100%;
  grid-template-rows: auto auto minmax(10rem, 1fr);
}
</style>
