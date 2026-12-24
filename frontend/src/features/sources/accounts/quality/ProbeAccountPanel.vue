<script setup lang="ts">
import { computed, nextTick, ref, useId, useTemplateRef, watch } from 'vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import type { AdminGroup } from '@/types'
import GroupBadge from '@/components/common/GroupBadge.vue'
import type { ProbeBank } from './api'
import { bankLabel } from './probeBank'
import ProbeBankPicker from './ProbeBankPicker.vue'
import ProbeHistory from './ProbeHistory.vue'
import ProbeVerdict from './ProbeVerdict.vue'
import { probeDiagnostic } from './probeDiagnostics'
import { useProbeText } from './probeMessages'
import { maxProbeBanks, useProbeAccount } from './useProbeAccount'

const props = withDefaults(defineProps<{
  accountId: number
  accountName: string
  accountType?: string
  schedulable?: boolean
  assigned: AdminGroup[]
  view: 'run' | 'schedule'
  banks?: ProbeBank[]
  bankDirty: boolean
}>(), { schedulable: undefined })
const emit = defineEmits<{ changed: []; manage: []; history: [] }>()
const uid = useId()
const { tr, locale } = useProbeText()
const {
  details, pending, loadFailed, planUnverified, runError, planMessage, draft, dirty, target, selectedBankIds,
  missingBank, bankById, planBankIds, chooseBanks, guardApplies, heldIsolation, releaseGuard,
  models, invalidModel, unlistedDefault, validMinutes, plan, history, unresolved, needsReview, inProgress,
  planState, planEnabled, routingStopped, busy, ready, canEnableSchedule, canRun, canReview, canSave,
  chooseBank, load, run, acknowledge, savePlan,
  linkedSchedule, toggleGuard, toggleSchedule
} = useProbeAccount(props, () => emit('changed'))
defineExpose({ busy, ready, dirty, planState, selectedBankIds, chooseBank })

const modelOptions = computed(() => models.value.map(value => ({ value, label: value })))
const rotation = computed(() => selectedBankIds.value.length > 1 ? tr('rotateBanks') : '')
const scheduleHint = computed(() => tr(routingStopped.value ? 'routingStoppedHint' : linkedSchedule.value ? 'linkedHint' : 'planHint'))
const pausedReason = computed(() => {
  const reason = plan.value?.paused_reason
  if (!reason || needsReview.value) return ''
  return ['bank_missing', 'model_unavailable', 'account_unavailable'].includes(reason) ? tr(reason) : tr('planPaused')
})
const planBanks = computed(() => planBankIds.value.map(id => {
  const bank = bankById.value.get(id)
  return bank ? bankLabel(bank) : tr('unavailableBank', { id })
}).join(' / '))
const saveLabel = computed(() => {
  if (needsReview.value) return tr('savePlan')
  const liftsIsolation = releaseGuard.value && plan.value?.isolated
  if (draft.enabled && !planEnabled.value) return tr(liftsIsolation ? 'enableAndRelease' : 'enablePlan')
  if (!draft.enabled && planEnabled.value) return tr(liftsIsolation ? 'stopAndRelease' : 'stopPlan')
  if (liftsIsolation) return tr(dirty.value ? 'saveAndRelease' : 'release')
  if (releaseGuard.value) return tr('disableGuard')
  return tr(draft.guard_enabled && !plan.value?.guard_enabled ? 'enableGuard' : 'savePlan')
})
const planNote = computed(() => {
  if (!draft.enabled) {
    if (!dirty.value || releaseGuard.value || needsReview.value) return ''
    return tr(planEnabled.value ? 'stopHint' : 'saveOffHint')
  }
  if (!validMinutes.value) return ''
  const minutes = Number(draft.minutes)
  return tr('planCost', { minutes, daily: Math.ceil(1440 / minutes) })
})
const guardWarning = computed(() => {
  if (needsReview.value || !releaseGuard.value) return ''
  if (!plan.value?.isolated) return tr('guardOff')
  if (!draft.enabled) return tr('releaseMessage')
  return tr(draft.guard_enabled ? 'guardRelease' : 'guardOffAndRelease')
})
const panel = useTemplateRef<HTMLElement>('panel')
const offsets = { run: 0, schedule: 0 }
watch(() => props.view, (view, previous) => {
  offsets[previous] = panel.value?.scrollTop ?? 0
  nextTick(() => { if (panel.value) panel.value.scrollTop = offsets[view] })
})

const confirmReset = ref(false)
function reloadPlan() {
  if (dirty.value) confirmReset.value = true
  else void load(true)
}
</script>

<template>
  <div v-if="!details" class="m-auto flex flex-col items-center gap-3 text-muted">
    <template v-if="loadFailed">
      <p role="alert" class="text-error">{{ tr('detailsFailed') }}</p>
      <button type="button" class="btn btn-secondary" @click="load()">{{ tr('retry') }}</button>
    </template>
    <span v-else role="status" class="probe-delayed">{{ tr('loading') }}</span>
  </div>

  <template v-else>
    <div ref="panel" class="probe-scroll min-h-0 flex-1 px-4 sm:px-6" :aria-busy="!!pending">
      <ProbeVerdict v-if="view === 'run'" :history="history" :plan="planUnverified ? null : plan" :account-type="accountType" :schedulable="schedulable" />
      <section v-if="needsReview || pausedReason" role="alert" class="flex flex-wrap items-center justify-between gap-2 border-b border-default py-3 text-xs leading-5 text-warning">
        <span class="min-w-40 flex-1">
          <strong v-if="unresolved?.error_code" class="block font-medium">{{ probeDiagnostic(unresolved.error_code, locale).text }}</strong>
          {{ needsReview ? tr('unknown_result') : pausedReason }}
        </span>
        <button v-if="view === 'schedule' && needsReview" type="button" class="btn btn-secondary btn-sm" @click="emit('history')">
          {{ tr('viewHistory') }}
        </button>
      </section>

      <div v-if="view === 'schedule'" class="flex items-center justify-between gap-4 border-b border-default py-5">
        <div class="min-w-0">
          <label :for="uid + '-enable'" class="font-medium text-highlighted">{{ tr('planToggle') }}</label>
          <p :id="uid + '-enable-note'" class="mt-1 text-xs leading-5 text-muted" aria-live="polite">{{ scheduleHint }}</p>
        </div>
        <Toggle :id="uid + '-enable'" :model-value="draft.enabled" :aria-label="tr('planToggle')"
          :disabled="!ready || (!draft.enabled && !canEnableSchedule)" :aria-describedby="uid + '-enable-note'"
          @update:model-value="toggleSchedule" />
      </div>

      <section :aria-label="accountName" class="space-y-2 border-b border-default py-4">
        <div v-if="banks?.length === 0" class="flex flex-wrap items-center justify-between gap-3">
          <span class="text-muted">{{ tr('noBank') }}</span>
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('manage')">
            <Icon name="plus" size="sm" aria-hidden="true" />{{ tr('newBank') }}
          </button>
        </div>
        <div v-else class="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end">
          <div class="min-w-0">
            <label class="input-label" :for="uid + '-bank'">{{ tr('bank') }}</label>
            <ProbeBankPicker
              :id="uid + '-bank'" :key="view" :model-value="selectedBankIds" :banks="banks" :limit="maxProbeBanks"
              :disabled="!ready || !banks" @update:model-value="chooseBanks"
            />
          </div>
          <div class="min-w-0">
            <label class="input-label" :for="uid + '-model'">{{ tr('model') }}</label>
            <Select
              :id="uid + '-model'" v-model="target.model" :options="modelOptions" :aria-label="tr('model')"
              searchable creatable :creatable-prefix="tr('useModel')" :disabled="!ready || !banks" :error="!!invalidModel"
              :placeholder="tr('chooseModel')" :search-placeholder="tr('enterModel')" :empty-text="tr('enterModel')"
            />
          </div>
          <button v-if="view === 'run'" type="button" class="btn btn-primary min-w-28"
            :disabled="!canRun" :aria-busy="pending === 'run'" :aria-label="pending === 'run' ? tr('running') : undefined"
            :aria-describedby="banks?.length ? uid + '-run-note' : undefined" @click="$event.detail <= 1 && run()">
            <Icon name="play" size="sm" aria-hidden="true" />
            {{ tr('runOnce') }}
          </button>
          <Input v-else :id="uid + '-minutes'" v-model="draft.minutes" class="min-w-0 sm:w-40" :label="tr('interval')"
            inputmode="numeric" :disabled="!ready" autocomplete="off" />
        </div>
        <div v-if="banks?.length && view === 'run'" :id="uid + '-run-note'" class="text-xs leading-5 text-muted">
          <p>{{ tr('runHint') }} {{ rotation }}</p>
          <p v-if="guardApplies && !needsReview && !planUnverified" class="text-amber-800 dark:text-amber-300">{{ tr('guardApplies') }}</p>
        </div>
        <p v-else-if="rotation" class="text-xs leading-5 text-muted">{{ rotation }}</p>
        <p v-if="missingBank" role="alert" class="text-xs text-error">{{ tr('missingBank') }}</p>
        <p v-if="bankDirty" class="text-xs text-warning">{{ tr('savedOnly') }}</p>
        <p v-if="invalidModel" role="alert" class="text-xs text-error">{{ tr(invalidModel) }}</p>
        <p v-else-if="unlistedDefault" class="text-xs text-warning">{{ tr('unlistedDefault') }}</p>
        <p v-if="view === 'schedule' && !validMinutes" role="alert" class="text-xs text-error">{{ tr('intervalHint') }}</p>
        <p v-if="runError" role="alert" class="flex flex-wrap items-center justify-between gap-2 text-xs text-error">
          {{ tr(runError) }}
          <button v-if="view === 'schedule'" type="button" class="btn btn-secondary btn-sm" @click="emit('history')">
            {{ tr('viewHistory') }}
          </button>
        </p>
        <p v-else-if="inProgress" role="status" class="text-xs text-muted">{{ tr('runningHint') }}</p>
      </section>

      <div v-if="loadFailed" role="alert" class="mt-3 flex items-center justify-between gap-2 text-xs text-error">
        {{ tr(planUnverified ? 'planUnverified' : 'refreshFailed') }}
        <button v-if="view === 'schedule'" type="button" class="btn btn-secondary btn-sm" @click="load()">{{ tr('retry') }}</button>
      </div>
      <ProbeHistory
        v-show="view === 'run'" :runs="history" :review-id="unresolved?.id"
        :disabled="!ready" :can-review="canReview" :reviewing="pending === 'review'" :loading="pending === 'load'"
        @refresh="load()" @review="acknowledge"
      />

      <template v-if="view === 'schedule'">
        <div class="flex items-center justify-between gap-4 pb-4 pt-5">
          <div class="min-w-0">
            <label :for="uid + '-guard'" class="font-medium text-highlighted">{{ tr('guard') }}</label>
            <p :id="uid + '-guard-note'" class="mt-1 text-xs leading-5 text-muted">{{ tr('guardHint') }}</p>
            <p v-if="heldIsolation && !draft.enabled" class="mt-1 text-xs leading-5 text-amber-800 dark:text-amber-300">{{ tr('heldIsolation') }}</p>
          </div>
          <Toggle :id="uid + '-guard'" :model-value="draft.guard_enabled"
            :disabled="!ready || (!draft.guard_enabled && !canEnableSchedule)" :aria-label="tr('guard')"
            :aria-describedby="uid + '-guard-note' + (routingStopped ? ' ' + uid + '-enable-note' : '')" @update:model-value="toggleGuard" />
        </div>

        <section class="rounded-[var(--su-panel-radius)] border border-default bg-elevated/40 p-4 text-xs leading-5">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Icon name="shield" size="sm" class="text-muted" aria-hidden="true" />
            <h4 class="text-[13px] font-medium text-highlighted">{{ tr('reserve') }}</h4>
            <span class="ml-auto flex items-center gap-1 text-muted">
              <Icon name="lock" size="xs" aria-hidden="true" />{{ tr('alwaysOn') }}
            </span>
          </div>
          <p class="mt-1.5 text-muted">{{ tr('reserveHint') }}</p>
          <div v-if="assigned.length" class="mt-3 flex flex-wrap items-center gap-2">
            <span v-for="group in assigned" :key="group.id" class="inline-flex min-w-0 max-w-full items-center gap-1.5">
              <GroupBadge :name="group.name" :platform="group.platform" :show-rate="false" :truncate="false" class="min-w-0" />
              <span v-if="group.account_count === 1" class="shrink-0 text-muted">{{ tr('sole') }}</span>
            </span>
          </div>
        </section>

        <dl v-if="plan && !planUnverified" class="grid grid-cols-2 gap-4 py-5 text-xs tabular-nums sm:grid-cols-4">
          <div v-if="dirty" class="col-span-full flex flex-wrap gap-x-3 [overflow-wrap:anywhere]">
            <dt class="text-muted">{{ tr('activePlan') }}</dt>
            <dd class="min-w-0 max-h-24 overflow-y-auto overscroll-contain" :tabindex="planBankIds.length > 1 ? 0 : undefined">
              {{ plan.model }} · {{ planBanks }}
            </dd>
          </div>
          <div>
            <dt class="text-muted">{{ tr('schedule') }}</dt>
            <dd class="mt-1.5 font-medium text-highlighted">{{ planState && tr(planState) }}</dd>
          </div>
          <div>
            <dt class="text-muted">{{ tr('guard') }}</dt>
            <dd class="mt-1.5 font-medium" :class="plan?.isolated ? 'text-warning' : 'text-highlighted'">
              {{ tr(plan?.isolated ? 'isolated' : plan?.guard_enabled ? 'notIsolated' : 'off') }}
            </dd>
          </div>
          <div>
            <dt class="text-muted">{{ tr('correctStreak') }}</dt>
            <dd class="mt-1.5 font-medium text-highlighted">{{ plan?.correct_streak ?? '—' }}</dd>
          </div>
          <div>
            <dt class="text-muted">{{ tr('wrongStreak') }}</dt>
            <dd class="mt-1.5 font-medium text-highlighted">{{ plan?.wrong_streak ?? '—' }}</dd>
          </div>
          <div v-if="planState === 'on' && plan?.next_run_at" class="col-span-full flex flex-wrap gap-x-3">
            <dt class="text-muted">{{ tr('next') }}</dt>
            <dd><time :datetime="plan.next_run_at">{{ formatDateTime(plan.next_run_at, undefined, locale) }}</time></dd>
            <dd class="basis-full text-muted">{{ tr('nextHint') }}</dd>
          </div>
        </dl>
      </template>
    </div>

    <div v-if="view === 'schedule'" class="flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-default px-4 py-3 sm:px-6">
      <div :id="uid + '-save-note'" class="min-w-40 flex-1 text-xs leading-5 text-muted">
        <p v-if="planMessage && planMessage !== 'saved'" role="alert" class="text-error">{{ tr(planMessage) }}</p>
        <span v-else role="status" class="mr-2 empty:hidden">{{ dirty ? tr('unsaved') : planMessage ? tr(planMessage) : '' }}</span>
        <template v-if="planMessage !== 'planConflict'">
          <span v-if="planNote" class="tabular-nums">{{ planNote }}</span>
          <p v-if="guardWarning" class="text-amber-800 dark:text-amber-300">{{ guardWarning }}</p>
        </template>
      </div>
      <button v-if="planMessage === 'planConflict'" type="button" class="btn btn-secondary ml-auto" :disabled="!ready" @click="reloadPlan">
        {{ tr('resetPlan') }}
      </button>
      <button v-else type="button" class="btn btn-primary ml-auto min-w-28" :disabled="!canSave" :aria-describedby="uid + '-save-note'"
        :aria-busy="pending === 'save'" :aria-label="pending === 'save' ? tr('saving') : undefined" @click="$event.detail <= 1 && savePlan()">
        {{ saveLabel }}
      </button>
    </div>
  </template>

  <ConfirmDialog
    v-if="confirmReset" show danger :title="tr('resetPlan')" :message="tr('resetPlanMessage')"
    :confirm-text="tr('resetPlan')" :cancel-text="tr('cancel')"
    @cancel="confirmReset = false" @confirm="confirmReset = false; load(true)"
  />
</template>
