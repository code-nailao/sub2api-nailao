<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { formatRelativeTime } from '@/utils/format'
import { failedTimeout, timeoutHint, timeoutLabel } from './probeDiagnostics'
import type { ProbePlan, ProbeRun } from './api'

const props = withDefaults(defineProps<{
  history: ProbeRun[]
  plan: ProbePlan | null
  accountType?: string
  schedulable?: boolean
}>(), { schedulable: undefined })

const zh = {
  scheduled: '系统抽题', manual: '手动检测', verdict: '判定：{result}',
  suspected: '疑似降智', passed: '正常', incorrect: '答案不符', empty: '未检测',
  running: '检测中', error: '请求失败', review: '待核对', reviewed: '结果未知（已核对）',
  interval: '每 {minutes} 分钟检测一次', otherInterval: '另有计划：每 {minutes} 分钟检测一次',
  paused: '定时检测已暂停', stopped: '账号已停调',
  fallback: '已暂停优先调度（仅保底）', recovery: '。连续答对 {target} 次恢复，还需 {remaining} 次'
}
const en: typeof zh = {
  scheduled: 'Scheduled draw', manual: 'Manual probe', verdict: 'Verdict: {result}',
  suspected: 'Possible degradation', passed: 'Normal', incorrect: 'Answer mismatch', empty: 'Not tested',
  running: 'Running', error: 'Request failed', review: 'Needs review', reviewed: 'Unknown result (reviewed)',
  interval: 'Every {minutes} minutes', otherInterval: 'Separate schedule: every {minutes} minutes',
  paused: 'Scheduled probes paused', stopped: 'Routing disabled',
  fallback: 'Priority routing paused (fallback only)', recovery: '. Priority resumes after {target} correct answers in a row. {remaining} more needed.'
}
const { t: tr, locale } = useI18n({ useScope: 'local', messages: { zh, en } })
const accountLabels: Record<string, string> = { apikey: 'API Key', oauth: 'OAuth', 'setup-token': 'Setup Token' }

// Both snapshots contain sorted pool IDs. A legacy run only proves a single-bank draw.
function bankIds(snapshot: ProbePlan | ProbeRun) {
  return snapshot.bank_ids?.length ? snapshot.bank_ids : [snapshot.bank_id]
}
function matchesPlan(row: ProbeRun, plan: ProbePlan) {
  const draw = bankIds(row)
  const banks = bankIds(plan)
  return row.model === plan.model && draw.length === banks.length && draw.every((id, i) => id === banks[i])
}

const unresolved = computed(() => props.history.find(r => r.status === 'unknown' && !r.reviewed_at))
const needsReview = computed(() => !!unresolved.value || props.plan?.paused_reason === 'unknown_result')
// The routing hold can survive a paused schedule. Neither streaks nor past guard actions prove it.
const isolated = computed(() => props.plan?.guard_enabled && props.plan.isolated)
const fallback = computed(() => isolated.value && props.schedulable !== false && props.plan?.paused_reason !== 'account_unavailable')
const run = computed(() => {
  if (needsReview.value) return unresolved.value
  const { plan, history } = props
  if (failedTimeout(history[0]) || !isolated.value || !plan) return history[0]
  // Keep unrelated manual probes out of the held plan's summary.
  return history.find(r => matchesPlan(r, plan))
})

const context = computed(() => {
  const type = props.accountType?.trim() ?? ''
  const row = run.value
  const model = row ? row.actual_model || row.model : props.plan?.model
  const summary = [accountLabels[type] ?? type, row && tr(row.source), model].filter(Boolean).join(' · ')
  const bank = row?.bank_name ? ' / ' + row.bank_name : ''
  return { summary, bank, title: summary + bank }
})

const verdict = computed(() => {
  if (needsReview.value) return 'review'
  const status = run.value?.status
  if (status === 'running' || status === 'error') return status
  if (status === 'unknown') return 'reviewed'
  if (isolated.value) return 'suspected'
  return status ?? 'empty'
})

const paused = computed(() => !!props.plan?.paused_reason || needsReview.value)
const schedule = computed(() => {
  if (props.schedulable === false) return tr('stopped')
  const plan = props.plan
  if (!plan) return ''
  if (paused.value || (isolated.value && !plan.enabled)) return tr('paused')
  if (plan.enabled && Number.isInteger(plan.interval_minutes) && plan.interval_minutes > 0) {
    const separate = run.value && !matchesPlan(run.value, plan)
    return tr(separate ? 'otherInterval' : 'interval', { minutes: plan.interval_minutes })
  }
  return ''
})

// Mirror updateProbeGuard's recovery threshold; only the server counts eligible answers.
const recoveryTarget = 3
const recovery = computed(() => {
  const plan = props.plan
  if (!plan?.enabled || paused.value) return ''
  const streak = plan.correct_streak
  if (!Number.isInteger(streak) || streak < 0 || streak >= recoveryTarget) return ''
  return tr('recovery', { target: recoveryTarget, remaining: recoveryTarget - streak })
})

const now = ref(Date.now())
function refreshClock() { now.value = Date.now() }
watch([() => run.value?.started_at, () => props.plan?.isolated_at], refreshClock)
useIntervalFn(refreshClock, 30_000)
function relative(iso?: string | null) {
  return iso && Date.parse(iso) <= now.value ? { iso, text: formatRelativeTime(iso) } : null
}
const checkedAt = computed(() => relative(run.value?.started_at))
const isolatedAt = computed(() => relative(props.plan?.isolated_at))
</script>

<template>
  <div data-test="probe-verdict" class="min-w-0 space-y-1 border-b border-default py-3 text-xs leading-5 text-muted [overflow-wrap:anywhere]">
    <p v-if="context.title" class="flex min-w-0" :title="context.title">
      <span class="truncate">{{ context.summary }}</span>
      <span v-if="context.bank" class="max-w-[40%] shrink-0 truncate pl-1">{{ context.bank }}</span>
    </p>
    <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 tabular-nums">
      <p>
        <strong aria-live="polite" class="text-sm font-semibold" :class="verdict === 'suspected' ? 'text-amber-800 dark:text-amber-300' : 'text-highlighted'">
          {{ tr('verdict', { result: failedTimeout(run) ? timeoutLabel(locale) : tr(verdict) }) }}
        </strong>
        <template v-if="checkedAt"> · <time :datetime="checkedAt.iso">{{ checkedAt.text }}</time></template>
      </p>
      <span v-if="schedule">{{ schedule }}</span>
    </div>
    <p v-if="failedTimeout(run)">{{ timeoutHint(locale, run) }}</p>
    <p v-if="fallback" data-test="probe-isolation"
      class="rounded-[var(--su-control-radius)] bg-amber-50 px-2.5 py-1.5 tabular-nums text-amber-900 dark:bg-amber-400/10 dark:text-amber-200">
      <span class="font-medium">{{ tr('fallback') }}</span>
      <template v-if="isolatedAt"> · <time :datetime="isolatedAt.iso">{{ isolatedAt.text }}</time></template>{{ recovery }}
    </p>
  </div>
</template>
