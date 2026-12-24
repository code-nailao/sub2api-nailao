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
  details, pending, loadFailed, planUnverified, runError, reviewSent, planMessage, draft, dirty, target, selectedBankIds,
  selectedBanks, missingBank, bankById, planBankIds, chooseBanks, guardApplies, heldIsolation, releaseGuard,
  models, invalidModel, unlistedDefault, validMinutes, plan, history, unresolved, needsReview, inProgress,
  planState, busy, ready, canStart, canRun, canSave, chooseBank, load, run, acknowledge, savePlan,
  linkedSchedule, toggleGuard, toggleSchedule
} = useProbeAccount(props, () => emit('changed'))
defineExpose({ busy, ready, dirty, planState, selectedBankIds, chooseBank })

const modelOptions = computed(() => models.value.map(value => ({ value, label: value })))
const rotation = computed(() => selectedBankIds.value.length > 1 ? tr('rotateBanks') : '')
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
  if (heldIsolation.value && !draft.enabled) return tr(dirty.value ? 'saveAndRelease' : 'release')
  return tr(draft.enabled && !plan.value?.enabled ? 'enablePlan' : 'savePlan')
})
const guardWarning = computed(() => tr(plan.value?.isolated ? 'guardRelease' : 'guardOff'))
const panel = useTemplateRef<HTMLElement>('panel')
const offsets = { run: 0, schedule: 0 }
watch(() => props.view, (view, previous) => {
  offsets[previous] = panel.value?.scrollTop ?? 0
  nextTick(() => { if (panel.value) panel.value.scrollTop = offsets[view] })
})

const confirmation = ref<'run' | 'enable' | 'release' | 'review' | 'reset'>()
const confirmText = computed(() => {
  switch (confirmation.value) {
    case 'run': return {
      title: tr('runTitle'), message: [tr('runHint'), rotation.value, tr('runCost')].filter(Boolean).join(' '), action: tr('runOnce')
    }
    case 'enable': {
      const minutes = Number(draft.minutes)
      return {
        title: tr(plan.value?.enabled ? 'updatePlanTitle' : 'planTitle'),
        message: [tr('planCost', { minutes, daily: Math.ceil(1440 / minutes) }), rotation.value].filter(Boolean).join(' '),
        action: saveLabel.value
      }
    }
    case 'release': return plan.value?.isolated
      ? { title: tr('releaseTitle'), message: tr('releaseMessage'), action: tr(dirty.value ? 'saveAndRelease' : 'release') }
      : { title: tr('stopPlanTitle'), message: guardWarning.value, action: tr('savePlan') }
    case 'review': return { title: tr('reviewTitle'), message: tr('reviewMessage'), action: tr('review') }
    case 'reset': return { title: tr('resetPlan'), message: tr('resetPlanMessage'), action: tr('resetPlan') }
    default: return undefined
  }
})
function requestSave() {
  if (!canSave.value) return
  if (draft.enabled) confirmation.value = 'enable'
  else if (releaseGuard.value) confirmation.value = 'release'
  else void savePlan()
}
function confirm() {
  const action = confirmation.value
  confirmation.value = undefined
  if (action === 'run') void run()
  if ((action === 'enable' && draft.enabled) || (action === 'release' && !draft.enabled)) void savePlan()
  if (action === 'review' && unresolved.value) void acknowledge(unresolved.value.id)
  if (action === 'reset') void load(true)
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
        <span class="min-w-40 flex-1">{{ needsReview ? tr('unknown_result') : pausedReason }}</span>
        <button v-if="view === 'schedule' && needsReview" type="button" class="btn btn-secondary btn-sm" @click="emit('history')">
          {{ tr('viewHistory') }}
        </button>
      </section>

      <div v-if="view === 'schedule'" class="flex items-center justify-between gap-4 border-b border-default py-5">
        <div class="min-w-0">
          <label :for="uid + '-enable'" class="font-medium text-highlighted">{{ tr('planToggle') }}</label>
          <p class="mt-1 text-xs leading-5 text-muted" aria-live="polite">{{ tr(linkedSchedule ? 'linkedHint' : 'planHint') }}</p>
        </div>
        <Toggle :id="uid + '-enable'" :model-value="draft.enabled" :aria-label="tr('planToggle')"
          :disabled="!ready || (!draft.enabled && !canStart)" @update:model-value="toggleSchedule" />
      </div>

      <section class="space-y-2 border-b border-default py-4">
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
            @click="confirmation = 'run'">
            <Icon name="play" size="sm" aria-hidden="true" />
            {{ tr('runOnce') }}
          </button>
          <Input v-else :id="uid + '-minutes'" v-model="draft.minutes" class="min-w-0 sm:w-40" :label="tr('interval')"
            inputmode="numeric" :disabled="!ready" autocomplete="off" />
        </div>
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
        <p v-else-if="banks?.length && (view === 'run' || rotation)" class="text-xs leading-5 text-muted">
          <span v-if="view === 'run'">{{ tr('runHint') }}</span> {{ rotation }}
        </p>
      </section>

      <div v-if="loadFailed" role="alert" class="mt-3 flex items-center justify-between gap-2 text-xs text-error">
        {{ tr(planUnverified ? 'planUnverified' : 'refreshFailed') }}
        <button v-if="view === 'schedule'" type="button" class="btn btn-secondary btn-sm" @click="load()">{{ tr('retry') }}</button>
      </div>
      <ProbeHistory
        v-show="view === 'run'" :runs="history" :review-id="unresolved?.id"
        :disabled="!ready" :review-sent="reviewSent" :loading="pending === 'load'"
        @refresh="load()" @review="confirmation = 'review'"
      />

      <template v-if="view === 'schedule'">
        <div class="flex items-center justify-between gap-4 pb-4 pt-5">
          <div class="min-w-0">
            <label :for="uid + '-guard'" class="font-medium text-highlighted">{{ tr('guard') }}</label>
            <p :id="uid + '-guard-note'" class="mt-1 text-xs leading-5 text-muted">{{ tr('guardHint') }}</p>
            <p v-if="heldIsolation && !draft.enabled" class="mt-1 text-xs leading-5 text-warning">{{ tr('heldIsolation') }}</p>
            <p v-else-if="releaseGuard && !needsReview" class="mt-1 text-xs leading-5 text-warning">{{ guardWarning }}</p>
          </div>
          <Toggle :id="uid + '-guard'" :model-value="draft.guard_enabled"
            :disabled="!ready || (!draft.guard_enabled && !canStart)" :aria-label="tr('guard')"
            :aria-describedby="uid + '-guard-note'" @update:model-value="toggleGuard" />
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
          </div>
        </dl>
      </template>
    </div>

    <div v-if="view === 'schedule'" class="flex flex-wrap items-center justify-between gap-3 border-t border-default px-4 py-3 sm:px-6">
      <p v-if="planMessage && planMessage !== 'saved'" role="alert" class="min-w-32 flex-1 text-xs text-error">{{ tr(planMessage) }}</p>
      <span v-else role="status" class="text-xs text-muted">{{ dirty ? tr('unsaved') : planMessage ? tr(planMessage) : '' }}</span>
      <button v-if="planMessage === 'planConflict'" type="button" class="btn btn-secondary" :disabled="!ready" @click="confirmation = 'reset'">
        {{ tr('resetPlan') }}
      </button>
      <button v-else type="button" class="btn btn-primary min-w-28" :disabled="!canSave"
        :aria-busy="pending === 'save'" :aria-label="pending === 'save' ? tr('saving') : undefined" @click="requestSave">
        {{ saveLabel }}
      </button>
    </div>
  </template>

  <ConfirmDialog
    v-if="confirmText" show :title="confirmText.title" :message="confirmText.message"
    :confirm-text="confirmText.action" :cancel-text="tr('cancel')" :danger="confirmation === 'reset' || confirmation === 'release'"
    @cancel="confirmation = undefined" @confirm="confirm"
  >
    <div v-if="confirmation === 'review' && unresolved" class="space-y-1 text-sm [overflow-wrap:anywhere]">
      <p>{{ tr('account') }} · {{ accountName }}</p>
      <p>{{ formatDateTime(unresolved.started_at, undefined, locale) }} · {{ unresolved.model }}</p>
      <p>{{ unresolved.bank_name }} · {{ unresolved.bank_version }} · {{ unresolved.question.title }}</p>
    </div>
    <dl v-else-if="confirmation !== 'reset' && selectedBanks.length" class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm [overflow-wrap:anywhere]">
      <dt class="text-muted">{{ tr('account') }}</dt><dd>{{ accountName }}</dd>
      <dt class="text-muted">{{ tr('bank') }}</dt>
      <dd class="max-h-40 space-y-1 overflow-y-auto overscroll-contain" :tabindex="selectedBanks.length > 1 ? 0 : undefined">
        <p v-for="bank in selectedBanks" :key="bank.id">{{ bankLabel(bank) }} · {{ tr('revision', { n: bank.revision }) }}</p>
      </dd>
      <dt class="text-muted">{{ tr('model') }}</dt><dd>{{ target.model }}</dd>
      <template v-if="confirmation === 'enable'">
        <dt class="text-muted">{{ tr('guard') }}</dt><dd>{{ tr(draft.guard_enabled ? 'on' : 'off') }}</dd>
      </template>
    </dl>
    <p v-if="bankDirty && (confirmation === 'run' || confirmation === 'enable' || confirmation === 'release')" class="text-sm text-warning">{{ tr('savedOnly') }}</p>
    <p v-if="confirmation === 'run' && guardApplies" class="text-sm text-warning">{{ tr('guardApplies') }}</p>
    <p v-if="confirmation === 'enable' && releaseGuard" class="text-sm text-warning">{{ guardWarning }}</p>
  </ConfirmDialog>
</template>
