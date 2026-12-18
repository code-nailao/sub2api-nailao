<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { formatDateTime } from '@/utils/format'
import { getConnection, type ConnectionDetail } from './api'
import { actualCost, duration, outcomeClass, useDiagnosticText } from './messages'

const props = defineProps<{ id?: string }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
const { t: diagText, locale, te } = useDiagnosticText()
const { copyToClipboard } = useClipboard()
const detail = shallowRef<ConnectionDetail>()
const failure = ref('')
const retry = ref(0)
const attemptStages = ['connect', 'first_byte', 'upstream', 'first_token', 'first_visible', 'forward'] as const
const ids = computed(() => [
  { label: diagText('requestId'), value: detail.value?.request_id },
  { label: diagText('upstreamId'), value: detail.value?.upstream_request_id },
  { label: diagText('clientId'), value: detail.value?.client_request_id },
  { label: diagText('usageId'), value: detail.value?.usage_request_id }
])

function time(value: string | null) {
  return formatDateTime(value, undefined, locale.value) || diagText('missing')
}

function eventLabel(group: 'kind' | 'phase', value: string | null) {
  const key = group + '.' + value
  return value && te(key) ? diagText(key) : diagText('missing')
}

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
  <BaseDialog :show="!!id" :title="diagText('detailTitle')" placement="right" body-class="[scrollbar-gutter:stable]"
    close-on-click-outside @close="$emit('close')">
    <p v-if="failure === 'expired'" role="alert" class="py-6 text-sm text-toned">{{ diagText('expired') }}</p>
    <SourcesAdminLoadError v-else-if="failure" :message="diagText(failure)" @retry="retry++" />
    <div v-else-if="!detail" class="space-y-5 pt-2" role="status">
      <span class="sr-only">{{ t('common.loading') }}</span>
      <div v-for="n in 12" :key="n" class="h-5 rounded bg-elevated" :class="n % 3 ? 'w-full' : 'w-2/3'" aria-hidden="true" />
    </div>
    <div v-else class="divide-y divide-default text-sm text-default tabular-nums [overflow-wrap:anywhere]">
      <section class="space-y-3 pb-4">
        <div class="flex flex-wrap items-center gap-2">
          <h4 class="min-w-0 flex-1 font-semibold text-highlighted">{{ detail.model || diagText('missing') }}</h4>
          <span v-if="detail.stream != null" class="text-xs text-muted">{{ diagText(detail.stream ? 'stream' : 'nonStream') }}</span>
          <span :class="['badge', outcomeClass[detail.outcome]]">{{ diagText('status.' + detail.outcome) }}</span>
        </div>
        <dl class="grid grid-cols-2 gap-3 text-xs">
          <div><dt class="text-muted">{{ diagText('recorded') }}</dt><dd>{{ time(detail.created_at) }}</dd></div>
          <div><dt class="text-muted">{{ diagText('started') }}</dt><dd>{{ time(detail.started_at) }}</dd></div>
          <div><dt class="text-muted">{{ diagText('gatewayHttp') }}</dt><dd>{{ detail.status_code ?? diagText('missing') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('upstreamHttp') }}</dt><dd>{{ detail.upstream_status_code ?? diagText('missing') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('account') }}</dt><dd>{{ detail.account_id ?? diagText('missing') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('origins') }}</dt><dd>{{ detail.sources.map(s => diagText('source.' + s)).join(' · ') || diagText('missing') }}</dd></div>
        </dl>
        <dl class="space-y-1 rounded-[var(--su-control-radius)] bg-muted p-3 text-xs">
          <div v-for="item in ids" :key="item.label" class="flex min-h-6 items-center justify-between gap-3">
            <dt class="max-w-24 shrink-0 text-muted">{{ item.label }}</dt>
            <dd class="flex min-w-0 items-center gap-1 text-right">
              <template v-if="item.value">
                <code>{{ item.value }}</code>
                <button type="button" class="btn btn-ghost shrink-0 p-1.5" :aria-label="diagText('copyId', { label: item.label })"
                  @click="copyToClipboard(item.value)">
                  <Icon name="copy" size="sm" aria-hidden="true" />
                </button>
              </template>
              <span v-else class="text-muted">{{ diagText('missing') }}</span>
            </dd>
          </div>
        </dl>
      </section>

      <section class="py-4">
        <h4 class="font-semibold text-highlighted">{{ diagText('timeline') }}</h4>
        <p class="mt-1 text-xs leading-5 text-muted">{{ diagText('sampling') }} {{ diagText('timingNote') }}</p>
        <ol class="mt-3 text-[13px]">
          <li v-for="point in detail.timeline" :key="point.stage" :data-stage="point.stage"
            class="step"
            :class="{ 'font-semibold': point.stage === 'total' }">
            <span class="absolute left-0 size-[9px] rounded-full border-2"
              :class="point.ms == null ? 'border-accented bg-default' : 'border-primary bg-primary'" aria-hidden="true" />
            <span class="mr-auto">{{ diagText('stage.' + point.stage) }}</span>
            <span v-if="point.source" class="shrink-0 text-xs text-muted">{{ diagText('source.' + point.source) }}</span>
            <span class="min-w-20 shrink-0 text-right" :class="{ 'text-muted': point.ms == null }">
              {{ point.ms == null ? diagText('missing') : duration(point.ms) }}
            </span>
          </li>
          <li class="step justify-between">
            <span class="absolute left-0 size-[9px] rounded-full border-2 border-accented bg-default" aria-hidden="true" />
            {{ diagText('outcome') }} <span :class="['badge', outcomeClass[detail.outcome]]">{{ diagText('status.' + detail.outcome) }}</span>
          </li>
        </ol>
      </section>

      <section class="space-y-3 py-4">
        <h4 class="font-semibold text-highlighted">{{ diagText('billing') }}</h4>
        <dl class="grid grid-cols-2 gap-3 text-[13px]">
          <div><dt class="text-muted">{{ diagText('billingType') }}</dt><dd>{{ detail.billing_type ? diagText(detail.billing_type) : diagText('missing') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('cost') }}</dt><dd class="font-semibold">{{ detail.actual_cost == null ? diagText('missing') : actualCost(detail) }}</dd></div>
          <div><dt class="text-muted">{{ diagText('input') }}</dt><dd>{{ detail.input_tokens ?? diagText('missing') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('output') }}</dt><dd>{{ detail.output_tokens ?? diagText('missing') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('zeroSignal') }}</dt><dd>{{ detail.zero_output == null ? diagText('missing') : diagText(detail.zero_output ? 'observed' : 'absent') }}</dd></div>
          <div><dt class="text-muted">{{ diagText('errorSignal') }}</dt><dd>{{ diagText(detail.has_error ? 'observed' : 'absent') }}</dd></div>
        </dl>
        <p class="text-xs leading-5 text-muted">{{ diagText('costNote') }} {{ diagText('signalNote') }}</p>
      </section>

      <section class="space-y-2 py-4">
        <h4 class="font-semibold text-highlighted">{{ diagText('attempts') }} · {{ detail.attempt_count ?? diagText('missing') }}</h4>
        <p v-if="detail.attempt_count != null && detail.attempt_count > detail.attempts.length" class="text-xs text-muted">
          {{ diagText('partial', { shown: detail.attempts.length, total: detail.attempt_count }) }}
        </p>
        <details v-for="attempt in detail.attempts" :key="attempt.index" class="card p-3 text-xs">
          <summary class="cursor-pointer leading-6">
            {{ diagText('attempt', { n: attempt.index }) }} · {{ diagText('account') }} {{ attempt.account_id ?? '—' }}
            · HTTP {{ attempt.status_code ?? '—' }} · {{ diagText('status.' + attempt.outcome) }}
          </summary>
          <p class="mt-2 text-muted">{{ diagText('upstreamId') }} <code class="text-default">{{ attempt.upstream_request_id || diagText('missing') }}</code></p>
          <dl class="mt-3 grid grid-cols-2 gap-3">
            <div v-for="stage in attemptStages" :key="stage">
              <dt class="text-muted">{{ diagText('stage.' + stage) }}</dt>
              <dd>{{ duration(attempt[`${stage}_ms`]) }}</dd>
            </div>
          </dl>
        </details>
      </section>

      <section class="space-y-2 py-4">
        <h4 class="font-semibold text-highlighted">{{ diagText('events') }}</h4>
        <p v-if="!detail.events.length" class="text-xs text-muted">{{ diagText('noEvents') }}</p>
        <article v-for="(event, index) in detail.events" :key="index" class="card space-y-1 p-3 text-xs leading-5">
          <div class="flex flex-wrap items-center justify-between gap-1">
            <span class="font-medium">{{ eventLabel('phase', event.phase) }} · {{ eventLabel('kind', event.kind) }}</span>
            <span class="text-muted">{{ time(event.at) }}</span>
          </div>
          <p>{{ diagText('account') }} {{ event.account_id ?? '—' }} · {{ diagText('gatewayHttp') }} {{ event.status_code ?? '—' }} · {{ diagText('upstreamHttp') }} {{ event.upstream_status_code ?? '—' }}</p>
          <p class="text-muted">{{ diagText('upstreamId') }} <code class="text-default">{{ event.upstream_request_id || diagText('missing') }}</code></p>
        </article>
      </section>
    </div>
  </BaseDialog>
</template>

<style scoped>
.step {
  @apply relative flex min-h-8 items-center gap-2 py-1 pl-5;
}
.step::before {
  content: '';
  position: absolute;
  inset: 0 auto 0 4px;
  width: 1px;
  background: var(--ui-border-accented);
}
.step:first-child::before { top: 50%; }
.step:last-child::before { bottom: 50%; }
</style>
