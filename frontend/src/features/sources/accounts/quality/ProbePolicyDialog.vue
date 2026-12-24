<script setup lang="ts">
import { computed, nextTick, useId, useTemplateRef, watch } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import './probePending.css'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import ProbeBankPicker from './ProbeBankPicker.vue'
import ProbePolicyGroupPicker from './ProbePolicyGroupPicker.vue'
import ProbePolicyPreview from './ProbePolicyPreview.vue'
import { bankLabel } from './probeBank'
import { probePolicyModes, probePolicyTabs, useProbePolicy } from './probePolicy'
import { changesInterval, probeBatchSize, probeRunsPerDay } from './probeBatches'
import { useProbePolicyText } from './probePolicyMessages'
import { maxProbeBanks } from './useProbeAccount'

const props = defineProps<{ open: boolean; accountIds?: number[] }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const { tr } = useProbePolicyText()
const {
  selected, ids, tab, batch, grouped, groupIds, groups, loadingGroups, loadGroups, saved, banks, draft, policy, existingAction,
  createMissing, needsTarget, needsInterval, pending, writing, notice, saveConflict,
  review, remaining, batchNumber, completed, scopeError, validMinutes, modelOptions, modelError, bankById, bankError,
  canSave, canPreview, canApply, invalidate, load, save, preview, apply
} = useProbePolicy(props, () => emit('changed'))
const uid = useId()
const shell = useTemplateRef<HTMLElement>('shell')
const panel = useTemplateRef<HTMLElement>('panel')
const results = useTemplateRef<HTMLElement>('results')
const title = computed(() => tr(selected.value ? 'batchTitle' : 'title'))
const mode = computed(() => policy.value.mode)
const missingSettings = computed(() => !saved.value && needsInterval.value)
const retryPreview = computed(() => ['previewExpired', 'groupConflict', 'groupUnknown'].includes(notice.value ?? ''))
const createHint = computed(() => {
  if (!createMissing.value) return tr('intervalOnly')
  return tr(mode.value === 'replace' ? 'newAndExisting' : 'createHint')
})
const costHint = computed(() => {
  if (!batch.value) return ''
  if (!needsInterval.value) return tr(existingAction.value === 'disable' ? 'disableCost' : 'originalCost')
  return validMinutes.value ? tr('estimate', { daily: probeRunsPerDay(Number(draft.value.minutes)) }) : ''
})
const reconciled = computed(() => !!remaining.value && !!review.value &&
  review.value.result.items.every(row => row.action === 'skip' && row.reason === 'unchanged'))
const scope = computed(() => {
  const groupScope = review.value?.result.group_scope
  if (grouped.value) return groupScope ? tr('groupScope', { groups: groupScope.groups.length, count: groupScope.account_count }) : tr('groups')
  if (remaining.value) {
    const { processed: done, ids } = remaining.value
    if (reconciled.value) return tr('reconciled', { count: done + ids.length })
    return tr('remaining', { done, count: ids.length })
  }
  return selected.value ? tr('selection', { count: ids.value.length }) : tr('allScope')
})
const parts = computed(() => review.value?.batches.length ?? Math.ceil((remaining.value?.ids.length ?? ids.value.length) / probeBatchSize))
const reviewAction = computed(() => review.value?.input.existing_action ?? 'interval')
const reviewCost = computed(() => {
  if (reviewAction.value === 'disable') return tr('disabledSummary')
  return tr('cost', { daily: review.value?.result.daily_runs })
})
const frequency = computed(() => changesInterval(reviewAction.value)
  ? tr('every', { minutes: review.value?.input.interval_minutes }) : tr('originalInterval'))
const reviewScope = computed(() => [
  !selected.value && scope.value, !selected.value && parts.value > 1 && tr('split', { count: parts.value }), frequency.value
].filter(Boolean).join(' · '))
const reviewBanks = computed(() => {
  const snapshot = review.value
  if (!snapshot || !(snapshot.result.creates || (reviewAction.value === 'replace' && snapshot.result.updates))) return []
  return snapshot.input.bank_ids.flatMap(id => bankById.value.get(id) ?? [])
})
const progress = computed(() => {
  if (pending.value === 'apply' && parts.value > 1) return tr('writing', { n: batchNumber.value, total: parts.value })
  if (pending.value === 'preview' && batchNumber.value > 1) return tr('reading', { n: batchNumber.value })
  return ''
})
const feedback = computed(() => scopeError.value || (!batch.value && saveConflict.value ? 'saveConflict' : notice.value))
const success = computed(() => feedback.value === 'saved' || feedback.value === 'applied' || feedback.value === 'completed')

function switchTab(next: typeof probePolicyTabs[number]) {
  if (selected.value || writing.value) return
  tab.value = next
  nextTick(() => shell.value?.querySelector<HTMLButtonElement>('[role=tab][aria-selected=true]')?.focus({ preventScroll: true }))
}

function navigate(event: KeyboardEvent) {
  const index = probePolicyTabs.indexOf(tab.value)
  switch (event.key) {
    case 'Home': switchTab('defaults'); break
    case 'End': switchTab('all'); break
    case 'ArrowLeft': switchTab(probePolicyTabs[(index + probePolicyTabs.length - 1) % probePolicyTabs.length]); break
    case 'ArrowRight': switchTab(probePolicyTabs[(index + 1) % probePolicyTabs.length]); break
    default: return
  }
  event.preventDefault()
}

// BaseDialog stops bubbling clicks before the shared Select's outside-click listener.
function dismissMenu(event?: MouseEvent) {
  const trigger = shell.value?.querySelector<HTMLButtonElement>('button[aria-haspopup=listbox][aria-expanded=true]')
  if (trigger && (!event || !trigger.contains(event.target as Node))) trigger.click()
}

watch(tab, () => { if (panel.value) panel.value.scrollTop = 0 }, { flush: 'post' })
watch(review, () => {
  if (!panel.value || !results.value) return
  panel.value.scrollTop = 0
  results.value.focus({ preventScroll: true })
}, { flush: 'post' })

function edit() {
  invalidate()
  if (panel.value) panel.value.scrollTop = 0
  panel.value?.focus({ preventScroll: true })
}

function close() {
  if (writing.value) return
  dismissMenu()
  emit('close')
}
</script>

<template>
  <BaseDialog
    :show="open" :title="title" width="wide" body-class="flex flex-col p-0 sm:p-0"
    :close-button-disabled="writing" :close-on-escape="!writing" :close-on-click-outside="!writing" @close="close"
  >
    <div ref="shell" :aria-busy="writing" class="probe-policy-shell flex min-h-0 min-w-0 flex-col text-sm text-default" @click.capture="dismissMenu">
      <div v-if="selected" class="flex min-h-12 shrink-0 flex-wrap items-center justify-between gap-2 border-b border-default px-4 py-2 sm:px-6">
        <div class="flex flex-wrap items-center gap-2">
          <span class="font-medium text-highlighted">{{ tr('schedule') }}</span>
          <span class="rounded bg-elevated px-1.5 py-0.5 text-xs text-muted">{{ scope }}</span>
        </div>
        <span v-if="parts > 1" class="text-xs text-muted">{{ tr('split', { count: parts }) }}</span>
      </div>
      <div v-else role="tablist" :aria-label="title" class="flex shrink-0 gap-3 border-b border-default px-4 sm:gap-6 sm:px-6" @keydown="navigate">
        <button v-for="item in probePolicyTabs" :id="uid + '-' + item" :key="item" role="tab" type="button"
          class="policy-tab" :aria-label="tr(item)" :aria-selected="tab === item" :tabindex="tab === item ? 0 : -1"
          :aria-controls="uid + '-panel'" :disabled="writing" @click="switchTab(item)">
          <template v-if="item === 'all'">
            <span class="hidden sm:inline">{{ tr('all') }}</span><span class="sm:hidden">{{ tr('allShort') }}</span>
          </template>
          <template v-else>{{ tr(item) }}</template>
        </button>
      </div>

      <div :id="uid + '-panel'" ref="panel" tabindex="-1" :role="selected ? undefined : 'tabpanel'" :aria-busy="!!pending"
        :aria-labelledby="selected ? undefined : uid + '-' + tab"
        class="relative min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 outline-none [scrollbar-gutter:stable] sm:px-6">
        <div v-show="!review" :key="tab" class="policy-view pb-4">
          <p v-if="remaining && !selected" class="pt-3 font-medium text-highlighted">{{ scope }}</p>
          <ProbePolicyGroupPicker v-if="grouped && !review" v-model="groupIds" :groups="groups" :loading="loadingGroups"
            :disabled="writing" @retry="loadGroups" />
          <div v-if="batch" class="space-y-2 border-b border-default py-3 sm:py-4">
            <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
              <span :id="uid + '-existing'" class="font-medium text-highlighted">{{ tr('existing') }}</span>
              <div role="radiogroup" :aria-labelledby="uid + '-existing'" :aria-describedby="uid + '-hint'"
                class="grid flex-1 basis-full grid-cols-2 gap-1 rounded-[var(--su-control-radius)] bg-elevated p-1 sm:basis-auto sm:grid-cols-4">
                <label v-for="option in probePolicyModes" :key="option" class="relative flex cursor-pointer">
                  <input v-model="policy.mode" type="radio" class="peer sr-only" :name="uid + '-mode'" :value="option" :disabled="writing || pending === 'load'" />
                  <span class="flex min-h-8 w-full items-center justify-center rounded px-1 text-center text-[13px] font-medium text-muted hover:text-highlighted peer-checked:bg-default peer-checked:text-highlighted peer-checked:shadow-sm peer-focus-visible:ring-2 peer-focus-visible:ring-primary motion-safe:transition-colors">
                    {{ tr('mode.' + option) }}
                  </span>
                </label>
              </div>
            </div>
            <p :id="uid + '-hint'" aria-live="polite" class="text-xs leading-5 text-toned">{{ tr('hint.' + existingAction) }}</p>
          </div>
          <p v-else-if="saved" class="border-b border-default py-4 text-[13px] leading-5 text-toned">{{ tr('defaultsHint') }}</p>

          <div v-if="missingSettings" class="flex min-h-44 flex-col items-center justify-center gap-3 text-muted">
            <span v-if="pending === 'load'" role="status" class="probe-delayed">{{ tr('loading') }}</span>
            <template v-else>
              <p role="alert" class="text-error">{{ tr('loadFailed') }}</p>
              <UButton type="button" color="neutral" variant="outline" @click="load">{{ tr('retry') }}</UButton>
            </template>
          </div>
          <div v-else-if="batch && needsInterval" class="policy-view flex items-center justify-between gap-4 border-b border-default py-3">
            <div>
              <label :for="uid + '-create'" class="font-medium text-highlighted">{{ tr('create') }}</label>
              <p :id="uid + '-create-note'" class="mt-1 text-xs leading-5 text-muted">{{ createHint }}</p>
            </div>
            <Toggle :id="uid + '-create'" v-model="createMissing" :disabled="writing" :aria-label="tr('create')"
              :aria-describedby="uid + '-create-note'" />
          </div>

          <section v-if="needsInterval && saved" class="policy-view space-y-2 border-b border-default py-4">
            <div class="grid gap-3" :class="needsTarget
              ? 'min-[360px]:grid-cols-[minmax(0,1fr)_7rem] sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_9rem]'
              : 'sm:grid-cols-[9rem_minmax(0,1fr)]'">
              <template v-if="needsTarget">
                <div class="min-w-0 min-[360px]:col-span-2 sm:col-span-1">
                  <label class="input-label" :for="uid + '-bank'">{{ tr('bank') }}</label>
                  <ProbeBankPicker :id="uid + '-bank'" v-model="draft.bank_ids" :banks="banks"
                    :limit="maxProbeBanks" :disabled="writing || !banks?.length" />
                </div>
                <div class="min-w-0">
                  <label class="input-label" :for="uid + '-model'">{{ tr('model') }}</label>
                  <Select :id="uid + '-model'" v-model="draft.model" :options="modelOptions" :aria-label="tr('model')"
                    searchable creatable :creatable-prefix="tr('useModel')" :disabled="writing" :error="modelError"
                    :placeholder="tr('chooseModel')" :search-placeholder="tr('enterModel')" :empty-text="tr('enterModel')" />
                </div>
              </template>
              <Input :id="uid + '-minutes'" v-model="draft.minutes" :label="tr('interval')" inputmode="numeric"
                class="min-w-0" autocomplete="off" :disabled="writing" :error="validMinutes ? '' : tr('range')">
                <template #suffix><span class="text-xs text-muted">{{ tr('minutes') }}</span></template>
              </Input>
              <p v-if="!needsTarget" class="self-center text-xs leading-5 text-muted sm:pt-5">{{ tr('cadence') }}</p>
            </div>
            <div v-if="needsTarget && bankError" role="alert" class="flex items-center gap-2 text-xs text-error">
              {{ tr(bankError) }}
              <UButton v-if="!banks" type="button" color="neutral" variant="outline" size="sm" @click="load">{{ tr('retry') }}</UButton>
            </div>
            <p v-else-if="!batch" class="text-xs leading-5 text-muted">{{ tr('bankHint') }}</p>
            <p v-if="needsTarget && modelError" role="alert" class="text-xs text-error">{{ tr('invalidModel') }}</p>
          </section>

          <div v-if="!needsInterval" :key="mode" class="policy-view flex items-center justify-between gap-4 py-5">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <label :for="uid + '-target'" class="font-medium text-highlighted">{{ tr(mode === 'guard' ? 'guard' : 'scheduleToggle') }}</label>
                <span class="rounded bg-elevated px-1.5 py-0.5 text-xs text-toned">
                  {{ mode === 'guard' ? tr(policy.guardOnlyEnabled ? 'willOn' : 'willOff') : tr(policy.scheduleEnabled ? 'willEnable' : 'willDisable') }}
                </span>
              </div>
              <p :id="uid + '-target-note'" class="mt-1 text-xs leading-5 text-muted">{{ tr('skipHint') }}</p>
            </div>
            <Toggle v-if="mode === 'guard'" :id="uid + '-target'" v-model="policy.guardOnlyEnabled" :disabled="writing"
              :aria-label="tr('guard')" :aria-describedby="uid + '-target-note'" />
            <Toggle v-else :id="uid + '-target'" v-model="policy.scheduleEnabled" :disabled="writing"
              :aria-label="tr('scheduleToggle')" :aria-describedby="uid + '-target-note'" />
          </div>
          <div v-else-if="needsTarget && saved" class="policy-view flex items-center justify-between gap-4 py-4">
            <div>
              <label :for="uid + '-guard'" class="flex flex-wrap items-center gap-2 font-medium text-highlighted">
                {{ tr('guard') }}
                <span v-if="batch && mode === 'interval'" class="rounded bg-elevated px-1.5 py-0.5 text-xs text-toned">{{ tr('newOnly') }}</span>
              </label>
              <p :id="uid + '-guard-note'" class="mt-1 text-xs leading-5 text-muted">{{ tr('guardHint') }}</p>
            </div>
            <Toggle :id="uid + '-guard'" v-model="draft.guard_enabled" :disabled="writing"
              :aria-label="tr('guard')" :aria-describedby="batch && mode === 'interval' ? uid + '-create-note ' + uid + '-guard-note' : uid + '-guard-note'" />
          </div>

          <section v-if="!missingSettings" class="rounded-[var(--su-panel-radius)] border border-default bg-elevated/40 p-3 text-xs leading-5"
            :class="{ 'mt-4': needsInterval && !needsTarget }">
            <div class="flex flex-wrap items-center gap-2">
              <Icon name="shield" size="sm" class="text-muted" aria-hidden="true" />
              <h4 class="text-[13px] font-medium text-highlighted">{{ tr('reserve') }}</h4>
              <span class="ml-auto flex items-center gap-1 text-muted">
                <Icon name="lock" size="xs" aria-hidden="true" />{{ tr('alwaysOn') }}
              </span>
            </div>
            <p v-if="batch && mode === 'guard'" class="mt-1 text-muted">{{ tr('guardHint') }}</p>
            <p class="mt-1 text-muted">{{ tr('reserveHint') }}</p>
          </section>
        </div>

        <section v-if="review" ref="results" tabindex="-1" :aria-label="tr('previewTitle')" class="policy-view min-h-full outline-none">
          <ProbePolicyPreview :result="review.result" :scope="reviewScope" :input="review.input" :parts="parts"
            :bank-labels="reviewBanks.map(bankLabel)" />
        </section>
      </div>

      <div v-if="!missingSettings" class="policy-footer flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-default px-4 py-3 sm:px-6">
        <span v-if="progress" role="status" class="mr-auto text-xs tabular-nums text-muted">{{ progress }}</span>
        <p v-else-if="feedback" :role="success ? 'status' : 'alert'" class="probe-feedback mr-auto min-w-0 flex-1 text-xs leading-4 [overflow-wrap:anywhere]"
          :class="success ? 'text-success' : 'text-error'">{{ tr(feedback, { done: remaining?.processed, count: remaining?.ids.length ?? completed }) }}</p>
        <span v-else-if="reconciled" role="status" class="mr-auto flex-1 text-xs text-success">{{ tr('verified') }}</span>
        <span v-else-if="review && !review.result.creates && !review.result.updates" role="status" class="mr-auto text-xs text-muted">{{ tr('unchanged') }}</span>
        <p v-else-if="review || costHint" :id="uid + '-cost'" class="mr-auto min-w-0 flex-1 text-xs leading-4 tabular-nums"
          :class="review ? 'text-toned' : 'text-muted'">{{ review ? reviewCost : costHint }}</p>

        <template v-if="review">
          <UButton v-if="reconciled" type="button" color="neutral" variant="outline" @click="close">{{ tr('close') }}</UButton>
          <UButton v-else type="button" color="neutral" variant="ghost" :disabled="writing" @click="edit">{{ tr('edit') }}</UButton>
          <UButton v-if="review.result.creates || review.result.updates" type="button" :disabled="!canApply"
            :aria-busy="writing" :aria-label="writing ? tr('applying') : undefined" :aria-describedby="uid + '-cost'"
            @click="$event.detail <= 1 && apply()">{{ tr('apply') }}</UButton>
        </template>
        <template v-else>
          <UButton type="button" color="neutral" variant="outline" :disabled="writing" @click="close">{{ tr('close') }}</UButton>
          <UButton v-if="batch" type="button" :disabled="!canPreview" :aria-busy="pending === 'preview'"
            :aria-label="pending === 'preview' ? tr('previewing') : undefined" @click="preview">
            {{ tr(remaining ? 'resume' : retryPreview ? 'again' : 'preview') }}
          </UButton>
          <UButton v-else-if="saveConflict" type="button" @click="load">{{ tr('reload') }}</UButton>
          <UButton v-else type="button" :disabled="!canSave" :aria-busy="writing"
            :aria-label="writing ? tr('saving') : undefined" @click="save">{{ tr('save') }}</UButton>
        </template>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
:global(.modal-content:has(.probe-policy-shell)) { max-width: 45rem; }
:global(.modal-content:has(.probe-policy-shell) .modal-header) { min-height: 4.3125rem; }
.probe-policy-shell { height: min(35rem, calc(90dvh - 4.5rem)); }
.probe-policy-shell:has([role="tablist"]) { height: min(39rem, calc(90dvh - 4.5rem)); }
.policy-tab {
  min-height: 46px;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  font-size: 13px;
  font-weight: 500;
  color: var(--ui-text-muted);
}
.policy-tab[aria-selected=true], .policy-tab:hover { color: var(--ui-text-highlighted); }
.policy-tab[aria-selected=true] { border-color: currentColor; }
.policy-tab:focus-visible { outline: 2px solid var(--ui-primary); outline-offset: -2px; }
:global(body:has(.probe-policy-shell .select-trigger[aria-expanded="true"]) .select-dropdown-portal .select-options) {
  max-height: clamp(4rem, 50dvh - 5rem, 20rem);
}
@media (max-width: 639px) {
  :global(.modal-content:has(.probe-policy-shell) .modal-header) { min-height: 3.8125rem; }
  .probe-policy-shell, .probe-policy-shell:has([role="tablist"]) { height: min(46rem, calc(95dvh - 4rem)); }
}
@media (max-width: 419px) {
  .policy-footer > :is(p, span) { flex-basis: 100%; }
}
@media (prefers-reduced-motion: no-preference) {
  .policy-tab { transition: color var(--su-transition), border-color var(--su-transition); }
  .policy-view { animation: policy-in 150ms ease-out; }
}
@keyframes policy-in {
  from { opacity: .65; transform: translateY(3px); }
  to { opacity: 1; transform: translateY(0); }
}
</style>
