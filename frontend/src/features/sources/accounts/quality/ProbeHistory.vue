<script setup lang="ts">
import { ref, useId, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { cancelDisclosure, collapseHeight, disposeDisclosure, expandHeight } from '@/features/sources/key-settings/disclosureMotion'
import { useAuthStore } from '@/stores/auth'
import { formatDateTime } from '@/utils/format'
import type { ProbeRun } from './api'
import { failedTimeout, localTimeout, probeDiagnostic, timeoutHint, timeoutLabel } from './probeDiagnostics'
import { useProbeText } from './probeMessages'

const props = defineProps<{
  runs: ProbeRun[]
  reviewId?: number
  canReview?: (row: ProbeRun) => boolean
  reviewing?: boolean
  disabled: boolean
  loading: boolean
}>()
const emit = defineEmits<{ refresh: []; review: [runId: number] }>()
const auth = useAuthStore()
const { tr, locale } = useProbeText()
const uid = useId()
const vDisposeDisclosure = { beforeUnmount: disposeDisclosure }
const expanded = ref<number>()
watch(() => props.runs, rows => {
  if (expanded.value != null && !rows.some(row => row.id === expanded.value)) expanded.value = undefined
})
const tone = {
  running: 'text-muted', passed: 'text-success', incorrect: 'text-error', error: 'text-warning', unknown: 'text-warning'
} satisfies Record<ProbeRun['status'], string>
const usageFields = ['input_tokens', 'output_tokens', 'total_tokens', 'cache_read_tokens', 'cache_write_tokens'] as const
function tokens(value?: number) {
  return value != null && Number.isSafeInteger(value) && value >= 0 ? value.toLocaleString(locale.value) : '—'
}
function ms(value: number | null) {
  return value == null ? '—' : value + ' ms'
}
</script>

<template>
  <section class="pb-4">
    <div class="flex flex-wrap items-center justify-between gap-2 py-3">
      <div class="flex flex-wrap items-baseline gap-x-2">
        <h4 class="font-medium text-highlighted">{{ tr('history') }}</h4>
        <span class="text-xs text-muted">{{ tr('historyScope') }}</span>
      </div>
      <button type="button" class="btn btn-ghost btn-sm" :disabled="disabled" :aria-label="tr('refresh')" :title="tr('refresh')" @click="emit('refresh')">
        <Icon name="refresh" size="sm" aria-hidden="true" :class="{ 'motion-safe:animate-spin': loading }" />
        <span class="max-sm:sr-only">{{ tr('refresh') }}</span>
      </button>
    </div>
    <div v-if="!runs.length" role="status" class="grid min-h-40 place-content-center justify-items-center gap-2 rounded-[var(--su-panel-radius)] border border-dashed border-default text-muted">
      <Icon name="clock" size="lg" aria-hidden="true" />{{ tr('emptyHistory') }}
    </div>
    <ul v-else class="divide-y divide-default overflow-hidden rounded-[var(--su-panel-radius)] border border-default text-[13px] leading-5">
      <li v-for="row in runs" :key="row.id">
        <button type="button" class="history-row w-full text-left hover:bg-elevated" :class="{ 'bg-elevated': expanded === row.id }"
          :aria-expanded="expanded === row.id" :aria-controls="uid + '-run-' + row.id"
          @click="expanded = expanded === row.id ? undefined : row.id">
          <span class="inline-flex items-center gap-1.5 font-medium" :class="tone[row.status]">
            <span class="size-1.5 shrink-0 rounded-full bg-current"></span>{{ failedTimeout(row) ? timeoutLabel(locale) : tr('status.' + row.status) }}
          </span>
          <time :datetime="row.started_at" class="tabular-nums text-muted">{{ formatDateTime(row.started_at, undefined, locale) }}</time>
          <span class="min-w-0">
            <span class="block truncate font-medium text-highlighted">{{ row.question.title }}</span>
            <span v-if="row.error_code" class="block truncate text-xs text-muted">
              {{ probeDiagnostic(row.error_code, locale).text }}
            </span>
          </span>
          <span class="flex min-w-0 items-center gap-2 text-xs text-muted">
            <span v-if="row.guard_action === 'isolated' || row.guard_action === 'restored'" :class="row.guard_action === 'isolated' ? 'text-warning' : 'text-success'">
              {{ tr(row.guard_action) }}
            </span>
            <span v-else-if="row.id === reviewId" class="text-warning">{{ tr('pendingReview') }}</span>
            <span v-else-if="row.reviewed_at">{{ tr('reviewed') }}</span>
            <span v-else>{{ tr(row.source) }}</span>
            <span class="truncate tabular-nums">TTFT {{ ms(row.first_token_ms) }}</span>
          </span>
          <Icon name="chevronDown" size="sm" aria-hidden="true" class="indicator text-muted" />
        </button>

        <Transition
          :css="false" @enter="expandHeight" @leave="collapseHeight"
          @enter-cancelled="cancelDisclosure" @leave-cancelled="cancelDisclosure"
        >
          <!-- A stable, unpadded node can reverse at any height. The divider stays on the row. -->
          <div v-show="expanded === row.id" :id="uid + '-run-' + row.id" v-dispose-disclosure :inert="expanded !== row.id || undefined">
            <div class="history-detail space-y-3 p-3 [overflow-wrap:anywhere] sm:p-4">
              <div v-if="row.id === reviewId || (localTimeout(row) && !row.reviewed_at)" class="flex flex-wrap items-center justify-between gap-2">
                <p :id="uid + '-review-' + row.id" class="min-w-40 flex-1 text-xs leading-5 text-muted">{{ tr('reviewMessage') }}</p>
                <button type="button" class="btn btn-secondary btn-sm ml-auto" :disabled="disabled || !canReview?.(row) || expanded !== row.id"
                  :aria-busy="reviewing" :aria-describedby="uid + '-review-' + row.id" @click="emit('review', row.id)">
                  {{ tr('review') }}
                </button>
              </div>
              <dl class="history-metrics grid grid-cols-2 gap-3 text-xs sm:grid-cols-3 md:grid-cols-5">
                <div><dt>{{ tr('requestedModel') }}</dt><dd>{{ row.model }}</dd></div>
                <div><dt>{{ tr('actualModel') }}</dt><dd>{{ row.actual_model || '—' }}</dd></div>
                <div><dt>{{ tr('format') }}</dt><dd>{{ row.format || '—' }}</dd></div>
                <div><dt>{{ tr('ttft') }}</dt><dd>{{ ms(row.first_token_ms) }}</dd></div>
                <div><dt>{{ tr('duration') }}</dt><dd>{{ row.duration_ms === 0 ? '< 1 ms' : ms(row.duration_ms) }}</dd></div>
              </dl>
              <dl v-if="auth.isAdmin && expanded === row.id && row.usage"
                class="history-usage flex flex-wrap gap-x-3 gap-y-1 text-xs tabular-nums sm:gap-x-5"
                :aria-label="tr('usage.hint')" :title="tr('usage.hint')">
                <div v-for="key in usageFields" :key="key" class="flex items-baseline gap-1">
                  <dt class="text-muted">{{ tr('usage.' + key) }}</dt>
                  <dd class="font-medium text-highlighted">{{ tokens(row.usage[key]) }}</dd>
                </div>
              </dl>
              <div class="space-y-1 border-t border-default pt-3">
                <p class="text-xs leading-5 text-muted">
                  {{ [row.bank_name, row.bank_version, row.bank_revision && tr('revision', { n: row.bank_revision }), row.category,
                    tr(row.source), tr('draw', { n: row.draw_no })].filter(Boolean).join(' · ') }}
                </p>
                <p class="font-medium text-highlighted">{{ row.question.code }} · {{ row.question.title }}</p>
                <p class="whitespace-pre-wrap">{{ row.question.prompt }}</p>
              </div>
              <dl class="grid gap-3 sm:grid-cols-2">
                <div>
                  <dt class="mb-1 text-xs text-muted">{{ tr('output') }}</dt>
                  <dd class="whitespace-pre-wrap">{{ row.output || (row.status === 'running' ? '—' : tr(row.error_code ? 'notGraded' : 'noOutput')) }}</dd>
                </div>
                <div>
                  <dt class="mb-1 text-xs text-muted">{{ tr('answer') }}</dt>
                  <dd class="whitespace-pre-wrap">{{ row.question.answer }}</dd>
                </div>
              </dl>
              <div v-if="row.error_code" class="space-y-1 border-t border-default pt-3 text-xs leading-5 text-muted">
                <div class="flex flex-wrap items-baseline gap-x-2">
                  <span class="font-medium text-highlighted">{{ probeDiagnostic(row.error_code, locale).text }}</span>
                  <code class="select-all">{{ probeDiagnostic(row.error_code, locale).code }}</code>
                </div>
                <p>{{ failedTimeout(row) ? timeoutHint(locale, row) : tr(row.status === 'unknown' ? 'uncertainHint' : 'failedHint') }}</p>
              </div>
              <p v-if="row.reviewed_at" class="text-xs text-muted">
                {{ tr('reviewed') }} · <time :datetime="row.reviewed_at">{{ formatDateTime(row.reviewed_at, undefined, locale) }}</time>
              </p>
            </div>
          </div>
        </Transition>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.history-row {
  display: grid;
  grid-template-columns: 7rem max-content minmax(0, 1fr) auto 1rem;
  align-items: center;
  gap: .75rem;
  padding: .75rem 1rem;
}
.history-metrics dt { color: var(--ui-text-muted); }
.history-metrics dd { margin-top: .25rem; font-weight: 500; font-variant-numeric: tabular-nums; }
.history-row[aria-expanded="true"] .indicator { transform: rotate(180deg); }
@media (prefers-reduced-motion: no-preference) {
  .history-row .indicator { transition: transform 220ms cubic-bezier(.23, 1, .32, 1); }
  .history-row { transition: background-color var(--su-transition); }
}
@media (max-width: 767px) {
  .history-row { grid-template-columns: minmax(0, 1fr) auto 1rem; padding: .75rem; gap: .25rem .5rem; }
  .history-row time { font-size: 12px; }
  .history-row .indicator { grid-column: 3; grid-row: 1 / 3; }
}
.history-detail { container: probe-detail / inline-size; }
@container probe-detail (max-width: 17.5rem) {
  .history-usage { column-gap: .375rem; font-size: 11px; letter-spacing: -.025em; }
  .history-usage > div { gap: .125rem; }
}
@media (max-width: 460px) {
  .history-row { grid-template-columns: minmax(0, 1fr) 1rem; }
  .history-row .indicator { grid-column: 2; grid-row: 1 / 5; }
}
</style>
