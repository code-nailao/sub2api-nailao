<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import UsageGroupBadge from '@/components/admin/usage/UsageGroupBadge.vue'
import type { UsagePage } from '@/types'
import UsageIdentifier from './UsageIdentifier.vue'
import { liveKey } from './liveRows'
import { useUsageLookupText } from './messages'
import { useLiveUsage, type LiveUsageProps } from './useLiveUsage'

const props = defineProps<LiveUsageProps>()
const paused = defineModel<boolean>('paused', { default: false })
const emit = defineEmits<{ refresh: [page: UsagePage] }>()
const { t } = useI18n()
const { t: text } = useUsageLookupText()
const heading = useId()
const panel = ref<HTMLElement>()
const expanded = ref(false)
const { scope, active, snapshot, unavailable, historyStale, rows, elapsed, retry, accountChanged } =
  useLiveUsage(props, panel, paused, page => emit('refresh', page))
const limit = 4
const displayed = computed(() => expanded.value ? rows.value : rows.value.slice(0, limit))
const status = computed(() => {
  if (accountChanged.value) return 'accountChanged'
  if (scope.value.reason) return scope.value.reason
  if (unavailable.value) return 'unavailable'
  if (snapshot.value?.truncated && !rows.value.length) return 'partialEmpty'
  if (paused.value) return 'paused'
  if (props.busy) return 'busy'
  if (!snapshot.value) return 'reading'
  if (historyStale.value) return 'historyStale'
  if (snapshot.value.truncated) return 'partial'
  if (rows.value.length) return ''
  return scope.value.query.request_id || scope.value.query.request_prefix ? 'liveIdEmpty' : 'liveEmpty'
})
const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' })
const time = (value: string) => clock.format(new Date(value))
function duration(start: string) {
  const seconds = Math.floor((elapsed.value - Date.parse(start)) / 1000)
  if (seconds < 0) return '—'
  const parts = [Math.floor(seconds / 60) % 60, seconds % 60]
  if (seconds >= 3600) parts.unshift(Math.floor(seconds / 3600))
  return parts.map(n => String(n).padStart(2, '0')).join(':')
}
watch(() => JSON.stringify(props.params), () => { expanded.value = false })
</script>

<template>
  <section
    ref="panel"
    :aria-labelledby="heading"
    class="@container min-w-0 px-4 sm:px-6"
    :class="admin ? 'border-b border-default' : 'card'"
    data-testid="usage-live"
  >
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5">
      <h2 :id="heading" class="inline-flex items-center gap-2 text-sm font-medium text-highlighted">
        <span class="size-2 rounded-full" :class="active && snapshot && !unavailable ? 'bg-emerald-500' : 'bg-muted'" aria-hidden="true" />
        {{ text('live') }}
        <span v-if="rows.length" class="rounded bg-primary/10 px-1.5 text-xs tabular-nums text-primary">{{ rows.length }}{{ snapshot?.truncated ? '+' : '' }}</span>
      </h2>
      <time v-if="snapshot && !unavailable" class="text-xs tabular-nums text-muted" :datetime="snapshot.as_of">
        {{ text('updated', { time: time(snapshot.as_of) }) }}
      </time>
      <span v-if="status" class="order-last basis-full text-xs text-muted @min-[36rem]:order-none @min-[36rem]:basis-auto" role="status">
        {{ text(status) }}
      </span>
      <div v-if="!scope.reason && !accountChanged" class="ml-auto flex items-center gap-2">
        <button v-if="unavailable && active" type="button" class="rounded px-1 py-1 text-xs text-primary hover:underline" @click="retry">
          {{ text('retry') }}
        </button>
        <button
          type="button"
          class="inline-flex min-h-8 items-center gap-1.5 whitespace-nowrap rounded-[var(--su-control-radius)] px-2 text-xs font-medium text-toned hover:bg-elevated hover:text-highlighted focus-visible:ring-2 focus-visible:ring-primary"
          :aria-pressed="paused"
          data-testid="usage-live-pause"
          @click="paused = !paused"
        >
          <Icon v-if="paused" name="play" size="xs" aria-hidden="true" />
          <span v-else class="mx-0.5 h-2.5 w-2 border-x-2 border-current" aria-hidden="true" />
          {{ text(paused ? 'resume' : 'pause') }}
        </button>
      </div>
    </div>
    <template v-if="rows.length">
      <ul class="divide-y divide-default border-t border-default">
        <li
          v-for="item in displayed" :key="liveKey(item)"
          class="grid min-w-0 grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)] items-center gap-x-4 gap-y-2 py-3 text-xs @min-[48rem]:grid-cols-[7rem_minmax(0,1.2fr)_minmax(0,1fr)_minmax(0,1fr)_auto]"
          data-testid="usage-live-row"
        >
          <div class="flex flex-wrap items-center gap-2 @min-[48rem]:block">
            <span class="font-medium" :class="item.stage === 'settling' ? 'text-amber-700 dark:text-amber-400' : item.stage === 'waiting' ? 'text-toned' : 'text-primary'">
              {{ text(item.stage) }}
            </span>
            <div class="flex w-14 gap-1 @min-[48rem]:mt-1.5" aria-hidden="true">
              <span
                v-for="step in ['waiting', 'streaming', 'settling']" :key="step"
                class="h-1 flex-1 rounded-full"
                :class="step === item.stage ? [item.stage === 'settling' ? 'bg-amber-500' : 'bg-primary', { 'live-step': active && !unavailable }] : 'bg-accented'"
              />
            </div>
          </div>
          <div class="row-start-2 min-w-0 @min-[48rem]:row-auto">
            <p class="font-medium text-highlighted [overflow-wrap:anywhere]">{{ item.model }}</p>
            <UsageIdentifier v-if="item.request_id" class="!max-w-full" :value="item.request_id" :diagnostics="admin" />
          </div>
          <div class="min-w-0 space-y-1 text-muted [overflow-wrap:anywhere]">
            <p v-if="admin && (item.user_email || item.user_id)" class="text-toned">
              <bdi>{{ item.user_email || '#' + item.user_id }}</bdi>
            </p>
            <p>{{ t('usage.apiKeyFilter') }} #{{ item.api_key_id }} · {{ t(item.stream ? 'usage.stream' : 'usage.sync') }}</p>
            <p v-if="item.turn != null">{{ text('turn', { n: item.turn }) }}</p>
          </div>
          <div class="min-w-0 space-y-1 text-right text-muted [overflow-wrap:anywhere] @min-[48rem]:text-left">
            <p v-if="admin && (item.account_name || item.account_id)" class="text-toned">
              {{ t('admin.usage.account') }} <bdi>{{ item.account_name || '#' + item.account_id }}</bdi>
            </p>
            <UsageGroupBadge v-if="item.group_name" :name="item.group_name" compact />
            <p v-else-if="item.group_id">{{ t('admin.usage.group') }} #{{ item.group_id }}</p>
            <p v-if="admin && item.attempt_count != null">{{ text('attempts', { n: item.attempt_count }) }}</p>
          </div>
          <div class="col-start-2 row-span-2 row-start-1 space-y-1 text-right tabular-nums text-muted @min-[48rem]:col-auto @min-[48rem]:row-auto">
            <p class="font-medium text-highlighted">
              <span class="sr-only">{{ text('elapsed') }}</span>
              <span class="font-mono text-sm">{{ duration(item.started_at) }}</span>
            </p>
            <time class="block" :datetime="item.started_at">{{ text('started', { time: time(item.started_at) }) }}</time>
            <p v-if="item.first_token_ms != null">{{ text('firstToken') }} {{ item.first_token_ms }} ms</p>
            <div v-if="item.input_tokens != null || item.output_tokens != null" class="flex flex-wrap justify-end gap-x-2">
              <span v-if="item.input_tokens != null" class="inline-flex items-center gap-0.5">
                <Icon name="arrowDown" size="xs" class="text-emerald-500" aria-hidden="true" />
                <span class="sr-only">{{ t('admin.usage.inputTokens') }}</span>{{ item.input_tokens.toLocaleString() }}
              </span>
              <span v-if="item.output_tokens != null" class="inline-flex items-center gap-0.5">
                <Icon name="arrowUp" size="xs" class="text-violet-500" aria-hidden="true" />
                <span class="sr-only">{{ t('admin.usage.outputTokens') }}</span>{{ item.output_tokens.toLocaleString() }}
              </span>
            </div>
          </div>
        </li>
      </ul>
      <div class="flex flex-wrap items-center justify-between gap-2 border-t border-default py-2.5 text-xs text-muted">
        <span>{{ text('liveHint') }}</span>
        <button v-if="rows.length > limit" type="button" class="rounded py-1 text-primary hover:underline" :aria-expanded="expanded" @click="expanded = !expanded">
          {{ text(expanded ? 'showLess' : 'showMore') }}
        </button>
      </div>
    </template>
  </section>
</template>

<style scoped>
@media (prefers-reduced-motion: no-preference) {
  .live-step { animation: usage-step 2.4s ease-in-out infinite alternate; }
  @keyframes usage-step { to { opacity: .55; } }
}
</style>
