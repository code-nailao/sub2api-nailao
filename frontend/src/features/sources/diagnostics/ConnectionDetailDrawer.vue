<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { formatDateTime } from '@/utils/format'
import { getConnection, type ConnectionDetail } from './api'
import ConnectionTimingBreakdown from './ConnectionTimingBreakdown.vue'
import DiagnosticId from './DiagnosticId.vue'
import { actualCost, coverageLabel, duration, outcomeClass, totalTiming, useDiagnosticText } from './messages'

const props = defineProps<{ id?: string }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
const { t: diagText, locale, te } = useDiagnosticText()
const detail = shallowRef<ConnectionDetail>()
const failure = ref('')
const retry = ref(0)

const milestoneStages = ['first_token', 'semantic', 'first_visible'] as const
const attemptStages = ['connect', 'first_byte', 'upstream', ...milestoneStages, 'forward'] as const
const coverage = computed(() => detail.value && coverageLabel(detail.value))
const outcome = computed(() => detail.value?.outcome === 'unknown' ? undefined : detail.value?.outcome)
const intervals = computed(() => detail.value?.intervals?.filter(interval => interval.ms > 0) ?? [])
const timing = computed(() => {
  const row = detail.value
  if (!row) return { primary: undefined, milestones: [], timeline: [] }

  const primary = totalTiming(row)
  // TTFT may use a different time origin. Keep the raw reading in
  // the stage list when the independent semantic observation is available.
  const milestones = milestoneStages
    .filter(stage => stage !== 'first_token' || row.semantic_ms == null)
    .map(stage => ({ stage, ms: row[`${stage}_ms`] }))
    .filter(point => point.ms != null)
  const timeline = (row.timeline ?? []).filter(point => {
    if (point.ms == null) return false
    if (point.stage === 'total' && primary) return false
    if (point.stage === 'forward' && primary?.label === 'forwardTotal' && primary.ms === point.ms) return false
    return !milestones.some(milestone => milestone.stage === point.stage && milestone.ms === point.ms)
  })
  if (row.gateway_ms != null && row.forward_ms != null && !timeline.some(point => point.stage === 'forward')) {
    timeline.push({ stage: 'forward', ms: row.forward_ms, source: null })
  }
  return { primary, milestones, timeline }
})

const ids = computed(() => {
  const row = detail.value
  const fields = [
    { key: 'requestId', value: row?.request_id },
    { key: 'upstreamId', value: row?.upstream_request_id },
    { key: 'clientId', value: row?.client_request_id },
    { key: 'usageId', value: row?.usage_request_id }
  ]
  const primary = new Map<string, string[]>()
  for (const { key, value } of fields) {
    if (!value) continue
    const labels = primary.get(value) ?? []
    labels.push(diagText(key))
    primary.set(value, labels)
  }

  const seen = new Set(primary.keys())
  function allocateCopy(value: string | null) {
    if (!value || seen.has(value)) return false
    seen.add(value)
    return true
  }
  return {
    primary: [...primary].map(([value, labels]) => ({ value, label: labels.join(' · ') })),
    events: row?.events.map(event => allocateCopy(event.upstream_request_id)) ?? [],
    attempts: row?.attempts.map(attempt => allocateCopy(attempt.upstream_request_id)) ?? []
  }
})

function time(value?: string | null) {
  return formatDateTime(value, undefined, locale.value)
}

function hasValue(field: { value?: string | number | null }) {
  return field.value != null && field.value !== ''
}

const metadata = computed(() => {
  const row = detail.value
  if (!row) return []
  return [
    { key: 'recorded', value: time(row.created_at), date: row.created_at },
    { key: 'started', value: time(row.started_at), date: row.started_at },
    { key: 'gatewayHttp', value: row.status_code },
    { key: 'upstreamHttp', value: row.upstream_status_code },
    { key: 'account', value: row.account_id },
    { key: 'sampleReason', value: row.sample_reason ? diagText('reason.' + row.sample_reason) : undefined },
    { key: 'origins', value: row.sources.map(source => diagText('source.' + source)).join(' · ') }
  ].filter(hasValue)
})

const billing = computed(() => {
  const row = detail.value
  if (!row) return []
  return [
    { key: 'cost', value: actualCost(row) },
    { key: 'billingType', value: row.billing_type ? diagText(row.billing_type) : undefined },
    { key: 'input', value: row.input_tokens },
    { key: 'output', value: row.output_tokens }
  ].filter(hasValue)
})

const attempts = computed(() => (detail.value?.attempts ?? []).map((attempt, index) => ({
  ...attempt,
  copyable: ids.value.attempts[index],
  title: [
    diagText('attempt', { n: attempt.index }),
    attempt.account_id != null ? diagText('account') + ' ' + attempt.account_id : '',
    attempt.status_code != null ? 'HTTP ' + attempt.status_code : '',
    attempt.outcome && attempt.outcome !== 'unknown' ? diagText('status.' + attempt.outcome) : ''
  ].filter(Boolean).join(' · '),
  timings: attemptStages
    .map(stage => ({ stage, ms: attempt[`${stage}_ms`] }))
    .filter(point => point.ms != null)
})))
const attemptCount = computed(() => detail.value?.attempt_count ?? attempts.value.length)
const omittedAttempts = computed(() => attemptCount.value > attempts.value.length)

function eventLabel(group: 'kind' | 'phase', value: string | null) {
  const key = group + '.' + value
  return value && te(key) ? diagText(key) : ''
}

const events = computed(() => (detail.value?.events ?? []).map((event, index) => ({
  ...event,
  copyable: ids.value.events[index],
  date: time(event.at),
  title: [eventLabel('phase', event.phase), eventLabel('kind', event.kind)].filter(Boolean).join(' · '),
  context: [
    event.account_id != null ? diagText('account') + ' ' + event.account_id : '',
    event.status_code != null ? diagText('gatewayHttp') + ' ' + event.status_code : '',
    event.upstream_status_code != null ? diagText('upstreamHttp') + ' ' + event.upstream_status_code : ''
  ].filter(Boolean).join(' · ')
})).filter(event => event.date || event.title || event.context || event.upstream_request_id))

watch([() => props.id, retry], async ([id], _, onCleanup) => {
  detail.value = undefined
  failure.value = ''
  if (!id) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    const data = await getConnection(id, controller.signal)
    if (!controller.signal.aborted) detail.value = data
  } catch (error) {
    if (controller.signal.aborted) return
    failure.value = (error as { status?: number })?.status === 404 ? 'expired' : 'detailFailed'
  }
}, { immediate: true })
</script>

<template>
  <BaseDialog :show="!!id" :title="diagText('detailTitle')" placement="right" body-class="connection-detail-body [scrollbar-gutter:stable]"
    close-on-click-outside @close="$emit('close')">
    <p v-if="failure === 'expired'" role="alert" class="py-6 text-sm text-toned">{{ diagText('expired') }}</p>
    <SourcesAdminLoadError v-else-if="failure" :message="diagText(failure)" @retry="retry++" />
    <div v-else-if="!detail" role="status" class="console-skeleton space-y-3">
      <span class="sr-only">{{ t('common.loading') }}</span>
      <div class="h-5 w-2/5 rounded bg-elevated" aria-hidden="true" />
      <div class="h-32 rounded-[var(--su-panel-radius)] bg-elevated" aria-hidden="true" />
      <div class="h-5 w-2/3 rounded bg-elevated" aria-hidden="true" />
    </div>
    <div v-else class="space-y-4 text-sm text-default tabular-nums [overflow-wrap:anywhere]">
      <div v-if="detail.model || detail.stream != null || coverage || outcome || detail.slow || detail.has_error || detail.zero_output === true"
        class="space-y-2">
        <div v-if="detail.model || detail.stream != null" class="flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
          <h4 v-if="detail.model" class="font-semibold text-highlighted">{{ detail.model }}</h4>
          <span v-if="detail.stream != null" class="text-xs text-muted">{{ diagText(detail.stream ? 'stream' : 'nonStream') }}</span>
        </div>
        <div v-if="coverage || outcome || detail.slow || detail.has_error || detail.zero_output === true" class="flex flex-wrap items-center gap-1.5">
          <span v-if="coverage" :class="['badge', detail.coverage === 'full' ? 'badge-primary' : 'badge-gray']">{{ diagText(coverage) }}</span>
          <span v-if="outcome" :class="['badge', outcomeClass[outcome]]">{{ diagText('status.' + outcome) }}</span>
          <span v-if="detail.slow" class="badge badge-primary">{{ diagText('slowSignal') }}</span>
          <span v-if="detail.has_error" class="badge badge-warning">{{ diagText('errorSignal') }}</span>
          <span v-if="detail.zero_output === true" class="badge badge-gray">{{ diagText('zeroSignal') }}</span>
        </div>
      </div>

      <section v-if="timing.primary || timing.milestones.length || intervals.length || timing.timeline.length" :aria-label="diagText('latency')"
        class="space-y-3 rounded-[var(--su-panel-radius)] border border-default bg-muted p-3.5 sm:p-4">
        <dl v-if="timing.primary || timing.milestones.length" class="grid grid-cols-2 gap-x-3 gap-y-3 min-[370px]:grid-cols-3">
          <div v-if="timing.primary" data-stage="total">
            <dt class="text-xs text-muted">{{ diagText(timing.primary.label) }}</dt>
            <dd class="mt-1 text-lg leading-6 font-semibold tracking-tight text-highlighted">{{ duration(timing.primary.ms) }}</dd>
          </div>
          <div v-for="point in timing.milestones" :key="point.stage" :data-stage="point.stage">
            <dt class="text-xs text-muted">{{ diagText('stage.' + point.stage) }}</dt>
            <dd class="mt-1 text-base leading-6 font-medium text-highlighted">{{ duration(point.ms) }}</dd>
          </div>
        </dl>
        <ConnectionTimingBreakdown v-if="intervals.length || timing.timeline.length" :intervals="intervals"
          :readings="timing.timeline" :total-ms="timing.primary?.ms" />
        <p v-if="detail.coverage === 'usage'" class="text-xs leading-5 text-muted">{{ diagText('usageNote') }}</p>
        <p v-else-if="intervals.some(p => p.phase === 'wait_first' || p.phase === 'after_first')" class="text-xs leading-5 text-muted">
          {{ diagText('usageIntervals') }}
        </p>
        <p v-else-if="detail.semantic_ms != null || detail.first_visible_ms != null" class="text-xs leading-5 text-muted">
          {{ diagText('observedMilestones') }}
        </p>
      </section>

      <section v-if="metadata.length || ids.primary.length" class="space-y-3 border-t border-default pt-3.5">
        <dl v-if="metadata.length" class="grid grid-cols-2 gap-x-3 gap-y-2.5 text-xs sm:grid-cols-3">
          <div v-for="field in metadata" :key="field.key">
            <dt class="text-muted">{{ diagText(field.key) }}</dt>
            <dd class="mt-0.5">
              <time v-if="field.date" :datetime="field.date">{{ field.value }}</time>
              <template v-else>{{ field.value }}</template>
            </dd>
          </div>
        </dl>
        <dl v-if="ids.primary.length" class="divide-y divide-default rounded-[var(--su-control-radius)] bg-muted px-3 text-xs">
          <div v-for="item in ids.primary" :key="item.value" class="flex items-center justify-between gap-3 py-0.5">
            <dt class="max-w-32 shrink-0 text-muted">{{ item.label }}</dt>
            <dd class="min-w-0 text-right">
              <DiagnosticId :value="item.value" :label="item.label" truncate />
            </dd>
          </div>
        </dl>
      </section>

      <section v-if="attemptCount > 0" class="space-y-2 border-t border-default pt-3.5">
        <h4 class="font-semibold text-highlighted">
          {{ diagText('attempts') }}
          <span v-if="!omittedAttempts" class="ml-1 text-xs font-normal text-muted">{{ attemptCount }}</span>
        </h4>
        <p v-if="omittedAttempts" class="text-xs text-muted">
          {{ diagText('retainedAttempts', { shown: attempts.length, total: attemptCount }) }}
        </p>
        <template v-for="attempt in attempts" :key="attempt.index">
          <details v-if="attempt.upstream_request_id || attempt.timings.length" class="rounded-[var(--su-control-radius)] border border-default text-xs">
            <summary class="cursor-pointer rounded-[inherit] px-3 py-2.5 leading-5 hover:bg-elevated">{{ attempt.title }}</summary>
            <div class="space-y-2 border-t border-default px-3 py-2.5">
              <DiagnosticId v-if="attempt.upstream_request_id" :value="attempt.upstream_request_id" :label="diagText('upstreamId')"
                :copyable="attempt.copyable" truncate />
              <dl v-if="attempt.timings.length" class="grid grid-cols-2 gap-2.5">
                <div v-for="point in attempt.timings" :key="point.stage" :data-attempt-stage="point.stage">
                  <dt class="text-muted">{{ diagText('stage.' + point.stage) }}</dt>
                  <dd>{{ duration(point.ms) }}</dd>
                </div>
              </dl>
            </div>
          </details>
          <p v-else class="px-3 py-2 text-xs text-toned">{{ attempt.title }}</p>
        </template>
      </section>

      <section v-if="events.length" class="space-y-2 border-t border-default pt-3.5">
        <h4 class="font-semibold text-highlighted">{{ diagText('events') }}</h4>
        <article v-for="(event, index) in events" :key="index" class="space-y-1 rounded-[var(--su-control-radius)] bg-muted px-3 py-2 text-xs leading-5">
          <div v-if="event.title || event.date" class="flex flex-wrap items-center justify-between gap-1">
            <span v-if="event.title" class="font-medium">{{ event.title }}</span>
            <time v-if="event.date" :datetime="event.at ?? undefined" class="text-muted">{{ event.date }}</time>
          </div>
          <p v-if="event.context" class="text-toned">{{ event.context }}</p>
          <DiagnosticId v-if="event.upstream_request_id" :value="event.upstream_request_id" :label="diagText('upstreamId')"
            :copyable="event.copyable" truncate />
        </article>
      </section>

      <section v-if="billing.length" class="space-y-2 border-t border-default pt-3.5">
        <h4 class="font-semibold text-highlighted">{{ diagText('billing') }}</h4>
        <dl class="grid grid-cols-2 gap-x-3 gap-y-2.5 text-xs">
          <div v-for="field in billing" :key="field.key">
            <dt class="text-muted">{{ diagText(field.key) }}</dt>
            <dd class="mt-0.5" :class="{ 'font-semibold': field.key === 'cost' }">{{ field.value }}</dd>
          </div>
        </dl>
      </section>
    </div>
  </BaseDialog>
</template>

<style scoped>
:global(.sources-drawer-panel:has(.connection-detail-body)) {
  width: min(100%, 35rem);
  max-width: 35rem;
}
@media (prefers-reduced-motion: no-preference) {
  details[open] > div { animation: reveal-timing 160ms ease-out; }
  @keyframes reveal-timing {
    from { opacity: 0; transform: translateY(-3px); }
    to { opacity: 1; transform: translateY(0); }
  }
}
</style>
