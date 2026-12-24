<script setup lang="ts">
import { computed, nextTick, useId, useTemplateRef, watch } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import './probePending.css'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import ProbeBankPicker from './ProbeBankPicker.vue'
import ProbePolicyPreview from './ProbePolicyPreview.vue'
import { bankLabel } from './probeBank'
import { useProbePolicy } from './probePolicy'
import { probeBatchSize } from './probeBatches'
import { useProbePolicyText } from './probePolicyMessages'
import { maxProbeBanks } from './useProbeAccount'

const props = defineProps<{ open: boolean; accountIds?: number[] }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const { tr } = useProbePolicyText()
const {
  selected, ids, all, batch, saved, banks, draft, createMissing, needsTarget, pending, writing, notice, saveConflict,
  review, remaining, batchNumber, completed, confirming, scopeError, validMinutes, modelOptions, modelError, bankById, bankError,
  canSave, canPreview, canConfirm, invalidate, load, save, preview, apply
} = useProbePolicy(props, () => emit('changed'))
const uid = useId()
const shell = useTemplateRef<HTMLElement>('shell')
const panel = useTemplateRef<HTMLElement>('panel')
const results = useTemplateRef<HTMLElement>('results')
const title = computed(() => tr(selected.value ? 'batchTitle' : 'title'))
const reconciled = computed(() => !!remaining.value && !!review.value &&
  review.value.result.items.every(row => row.action === 'skip' && row.reason === 'unchanged'))
const scope = computed(() => {
  if (remaining.value) {
    const { processed: done, ids } = remaining.value
    if (reconciled.value) return tr('reconciled', { count: done + ids.length })
    return tr('remaining', { done, count: ids.length })
  }
  return selected.value ? tr('selection', { count: ids.value.length }) : tr('allScope')
})
const parts = computed(() => review.value?.batches.length ?? Math.ceil((remaining.value?.ids.length ?? ids.value.length) / probeBatchSize))
const reviewScope = computed(() => {
  if (selected.value) return ''
  return parts.value > 1 ? scope.value + ' · ' + tr('split', { count: parts.value }) : scope.value
})
const progress = computed(() => {
  if (pending.value === 'apply' && parts.value > 1) return tr('writing', { n: batchNumber.value, total: parts.value })
  if (pending.value === 'preview' && batchNumber.value > 1) return tr('reading', { n: batchNumber.value })
  return ''
})
const feedback = computed(() => scopeError.value || (!batch.value && saveConflict.value ? 'saveConflict' : notice.value))
const success = computed(() => feedback.value === 'saved' || feedback.value === 'applied' || feedback.value === 'completed')
const confirmedBanks = computed(() => review.value?.input.bank_ids.flatMap(id => bankById.value.get(id) ?? []) ?? [])

function switchTab(toAll: boolean) {
  if (selected.value || writing.value) return
  all.value = toAll
  nextTick(() => shell.value?.querySelector<HTMLButtonElement>('[role=tab][aria-selected=true]')?.focus({ preventScroll: true }))
}

function navigate(event: KeyboardEvent) {
  switch (event.key) {
    case 'Home': switchTab(false); break
    case 'End': switchTab(true); break
    case 'ArrowLeft':
    case 'ArrowRight': switchTab(!all.value); break
    default: return
  }
  event.preventDefault()
}

// BaseDialog stops bubbling clicks before the shared Select's outside-click listener.
function dismissMenu(event?: MouseEvent) {
  const trigger = shell.value?.querySelector<HTMLButtonElement>('button[aria-haspopup=listbox][aria-expanded=true]')
  if (trigger && (!event || !trigger.contains(event.target as Node))) trigger.click()
}

watch(batch, () => { if (panel.value) panel.value.scrollTop = 0 }, { flush: 'post' })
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
  if (writing.value || confirming.value) return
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
        <span class="font-medium text-highlighted">{{ scope }}</span>
        <span v-if="parts > 1" class="text-xs text-muted">{{ tr('split', { count: parts }) }}</span>
      </div>
      <div v-else role="tablist" :aria-label="title" class="flex shrink-0 gap-4 border-b border-default px-4 sm:gap-6 sm:px-6" @keydown="navigate">
        <button v-for="tab in ['defaults', 'all']" :id="uid + '-' + tab" :key="tab" role="tab" type="button"
          class="policy-tab" :aria-selected="all === (tab === 'all')" :tabindex="all === (tab === 'all') ? 0 : -1"
          :aria-controls="uid + '-panel'" :disabled="writing" @click="switchTab(tab === 'all')">{{ tr(tab) }}</button>
      </div>

      <div :id="uid + '-panel'" ref="panel" tabindex="-1" :role="selected ? undefined : 'tabpanel'" :aria-busy="!!pending"
        :aria-labelledby="selected ? undefined : uid + (all ? '-all' : '-defaults')"
        class="relative min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 [scrollbar-gutter:stable] sm:px-6">
        <div v-if="!saved" class="flex h-full flex-col items-center justify-center gap-3 text-muted">
          <span v-if="pending === 'load'" role="status" class="probe-delayed">{{ tr('loading') }}</span>
          <template v-else>
            <p role="alert" class="text-error">{{ tr('loadFailed') }}</p>
            <UButton type="button" color="neutral" variant="outline" @click="load">{{ tr('retry') }}</UButton>
          </template>
        </div>

        <div v-else v-show="!review" class="space-y-3 py-3 sm:space-y-4 sm:py-4">
          <p v-if="remaining && !selected" class="font-medium text-highlighted">{{ scope }}</p>
          <p class="text-[13px] leading-5 text-toned">{{ tr(batch ? 'existingHint' : 'defaultsHint') }}</p>
          <div class="grid gap-2 sm:grid-cols-[10rem_minmax(0,1fr)] sm:items-center sm:gap-5">
            <Input :id="uid + '-minutes'" v-model="draft.minutes" :label="tr('interval')" inputmode="numeric"
              autocomplete="off" :disabled="writing" :error="validMinutes ? '' : tr('range')">
              <template #suffix><span class="text-xs text-muted">{{ tr('minutes') }}</span></template>
            </Input>
            <p class="text-xs leading-5 text-muted sm:pt-5">{{ tr('cadence') }}</p>
          </div>

          <div v-if="batch" class="flex items-center justify-between gap-4 border-t border-default pt-3 sm:pt-4">
            <div>
              <label :for="uid + '-create'" class="font-medium text-highlighted">{{ tr('create') }}</label>
              <p :id="uid + '-create-note'" class="mt-1 text-xs leading-5 text-muted">{{ tr(createMissing ? 'createHint' : 'intervalOnly') }}</p>
            </div>
            <Toggle :id="uid + '-create'" v-model="createMissing" :disabled="writing" :aria-label="tr('create')"
              :aria-describedby="uid + '-create-note'" />
          </div>

          <template v-if="needsTarget">
            <div class="grid gap-3 sm:grid-cols-2 sm:gap-4">
              <div class="min-w-0">
                <label class="input-label" :for="uid + '-model'">{{ tr('model') }}</label>
                <Select :id="uid + '-model'" :key="String(batch)" v-model="draft.model" :options="modelOptions" :aria-label="tr('model')"
                  searchable creatable :creatable-prefix="tr('useModel')" :disabled="writing" :error="modelError"
                  :placeholder="tr('chooseModel')" :search-placeholder="tr('enterModel')" :empty-text="tr('enterModel')" />
                <p v-if="modelError" role="alert" class="mt-1 text-xs text-error">{{ tr('invalidModel') }}</p>
              </div>
              <div class="min-w-0">
                <label class="input-label" :for="uid + '-bank'">{{ tr('bank') }}</label>
                <ProbeBankPicker :id="uid + '-bank'" :key="String(batch)" v-model="draft.bank_ids" :banks="banks"
                  :limit="maxProbeBanks" :disabled="writing || !banks?.length" />
                <div v-if="bankError" role="alert" class="mt-1 flex items-center gap-2 text-xs text-error">
                  {{ tr(bankError) }}
                  <UButton v-if="!banks" type="button" color="neutral" variant="outline" size="sm" @click="load">{{ tr('retry') }}</UButton>
                </div>
                <p v-else-if="!batch" class="mt-1 text-xs leading-5 text-muted">{{ tr('bankHint') }}</p>
              </div>
            </div>
            <div class="flex items-center justify-between gap-4 border-t border-default pt-3 sm:pt-4">
              <div>
                <label :for="uid + '-guard'" class="font-medium text-highlighted">{{ tr('guard') }}</label>
                <p :id="uid + '-guard-note'" class="mt-1 text-xs leading-5 text-muted">{{ tr('guardHint') }}</p>
              </div>
              <Toggle :id="uid + '-guard'" v-model="draft.guard_enabled" :disabled="writing"
                :aria-label="tr('guard')" :aria-describedby="uid + '-guard-note'" />
            </div>
          </template>
        </div>

        <section v-if="review" ref="results" tabindex="-1" :aria-label="tr('previewTitle')" class="min-h-full outline-none">
          <ProbePolicyPreview :result="review.result" :scope="reviewScope" :minutes="review.input.interval_minutes" />
        </section>
      </div>

      <div v-if="saved" class="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-default px-4 py-3 sm:px-6">
        <span v-if="progress" role="status" class="mr-auto text-xs tabular-nums text-muted">{{ progress }}</span>
        <p v-else-if="feedback" :role="success ? 'status' : 'alert'" class="probe-feedback mr-auto min-w-0 flex-1 text-xs leading-4 [overflow-wrap:anywhere]"
          :class="success ? 'text-success' : 'text-error'">{{ tr(feedback, { done: remaining?.processed, count: remaining?.ids.length ?? completed }) }}</p>
        <span v-else-if="reconciled" role="status" class="mr-auto flex-1 text-xs text-success">{{ tr('verified') }}</span>
        <span v-else-if="review && !review.result.creates && !review.result.updates" role="status" class="mr-auto text-xs text-muted">{{ tr('unchanged') }}</span>

        <template v-if="review">
          <UButton v-if="reconciled" type="button" color="neutral" variant="outline" @click="close">{{ tr('close') }}</UButton>
          <UButton v-else type="button" color="neutral" variant="outline" :disabled="writing" @click="edit">{{ tr('edit') }}</UButton>
          <UButton v-if="review.result.creates || review.result.updates" type="button" :disabled="!canConfirm"
            :aria-busy="writing" :aria-label="writing ? tr('applying') : undefined"
            @click="canConfirm && (confirming = true)">{{ tr('reviewCost') }}</UButton>
        </template>
        <template v-else>
          <UButton type="button" color="neutral" variant="outline" :disabled="writing" @click="close">{{ tr('close') }}</UButton>
          <UButton v-if="batch" type="button" :disabled="!canPreview" :aria-busy="pending === 'preview'"
            :aria-label="pending === 'preview' ? tr('previewing') : undefined" @click="preview">
            {{ tr(remaining ? 'resume' : notice === 'previewExpired' ? 'again' : 'preview') }}
          </UButton>
          <UButton v-else-if="saveConflict" type="button" @click="load">{{ tr('reload') }}</UButton>
          <UButton v-else type="button" :disabled="!canSave" :aria-busy="writing"
            :aria-label="writing ? tr('saving') : undefined" @click="save">{{ tr('save') }}</UButton>
        </template>
      </div>
    </div>
  </BaseDialog>

  <ConfirmDialog v-if="review" :show="confirming" :title="tr('confirmTitle')" :message="tr('cost', { daily: review.result.daily_runs })"
    :confirm-text="tr('confirm')" :cancel-text="tr('cancel')" @cancel="confirming = false" @confirm="apply">
    <div class="space-y-1 text-sm">
      <p class="font-medium text-highlighted">{{ scope }} · {{ tr('every', { minutes: review.input.interval_minutes }) }}</p>
      <p v-if="parts > 1">{{ tr('multi', { total: review.result.items.length, count: parts }) }}</p>
      <p>{{ tr('summary', { creates: review.result.creates, updates: review.result.updates, skips: review.result.skips }) }}</p>
    </div>
    <div v-if="review.result.creates" class="space-y-2 border-t border-default pt-3 text-sm [overflow-wrap:anywhere]">
      <p class="text-xs text-muted">{{ tr('newOnly') }}</p>
      <p>{{ tr('model') }} · {{ review.input.model }}</p>
      <p>{{ tr('guard') }} · {{ tr(review.input.guard_enabled ? 'on' : 'off') }}</p>
      <div class="flex gap-1">
        <span class="shrink-0">{{ tr('bank') }} ·</span>
        <ul class="max-h-32 overflow-y-auto overscroll-contain" :tabindex="confirmedBanks.length > 1 ? 0 : undefined">
          <li v-for="bank in confirmedBanks" :key="bank.id">{{ bankLabel(bank) }}</li>
        </ul>
      </div>
    </div>
  </ConfirmDialog>
</template>

<style scoped>
:global(.modal-content:has(.probe-policy-shell)) { max-width: 41rem; }
:global(.modal-content:has(.probe-policy-shell) .modal-header) { min-height: 4.3125rem; }
.probe-policy-shell { height: min(30rem, calc(90dvh - 4.5rem)); }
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
  .probe-policy-shell { height: min(38rem, calc(95dvh - 4rem)); }
}
</style>
