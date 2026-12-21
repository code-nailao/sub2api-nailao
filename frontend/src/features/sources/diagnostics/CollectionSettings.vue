<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, shallowRef, useId, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import { formatDateTime, formatDateTimeToMinute } from '@/utils/format'
import {
  focusDurations, getCollectionSettings, saveCollectionSettings,
  type CollectionSettingsData, type CollectionSettingsUpdate, type CollectionStats
} from './settingsApi'
import { useCollectionSettingsText } from './settingsMessages'

const props = defineProps<{ show: boolean; accountId?: number }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t: diagText, locale } = useCollectionSettingsText()
const formId = useId()
const fieldId = (name: string) => `${formId}-${name}`

const fields = [
  { name: 'normal_percent', min: 0, max: 100 },
  { name: 'slow_seconds', min: 1, max: 120 },
  { name: 'critical_seconds', min: 2, max: 600 },
  { name: 'retention_hours', min: 1, max: 168 },
  { name: 'capacity', min: 50_000, max: 2_000_000 }
] as const
const statsKeys = [
  'written', 'filtered', 'limited', 'queue_dropped', 'write_failed', 'evicted', 'expired'
] as const satisfies readonly (Exclude<keyof CollectionStats, 'updated_at'>)[]

type Phase = 'loading' | 'loadFailed' | 'ready' | 'saving' | 'conflict' | 'saved'
type SaveError = 'invalidSettings' | 'accountMissing' | 'saveFailed'
type FocusAction = 'keep' | 'start' | 'stop'
type NumericField = (typeof fields)[number]['name']

const phase = ref<Phase>('loading')
const saveError = ref<SaveError>()
const snapshot = shallowRef<CollectionSettingsData>()
const draft = reactive({ normal_percent: '', slow_seconds: '', critical_seconds: '', retention_hours: '', capacity: '' })
const focusAction = ref<FocusAction>('keep')
const focusAccount = ref('')
const focusMinutes = ref<(typeof focusDurations)[number]>(15)
const attempted = ref(false)
let request: AbortController | undefined

const numberFormat = computed(() => new Intl.NumberFormat(locale.value))
const rangeParams = (min: number, max: number) => ({
  min: numberFormat.value.format(min), max: numberFormat.value.format(max)
})
const focusId = computed(() => snapshot.value?.focus_account_id)
const focusUntil = computed(() => formatDateTime(snapshot.value?.focus_until, undefined, locale.value))
const statsUpdated = computed(() => formatDateTimeToMinute(snapshot.value?.stats.updated_at, locale.value))
const focusActions = computed(() => [
  { value: 'keep', label: diagText('focusKeep') },
  { value: 'start', label: diagText(focusId.value == null ? 'focusStart' : 'focusReplace') },
  ...(focusId.value == null ? [] : [{ value: 'stop', label: diagText('focusStop') }])
])
const durationOptions = computed(() => focusDurations.map(value => ({
  value, label: diagText('minutes', { minutes: value })
})))
const canReload = computed(() => phase.value === 'conflict' || phase.value === 'loadFailed')
const feedback = computed(() => {
  if (phase.value === 'conflict') return 'versionConflict'
  if (phase.value === 'loadFailed') return 'loadFailed'
  return saveError.value
})
const focusFieldsDisabled = computed(() => phase.value !== 'ready' || focusAction.value !== 'start')

function parseInteger(value: string) {
  const trimmed = value.trim()
  return /^\d+$/.test(trimmed) ? Number(trimmed) : Number.NaN
}

const values = computed(() => ({
  normal_percent: parseInteger(draft.normal_percent),
  slow_seconds: parseInteger(draft.slow_seconds),
  critical_seconds: parseInteger(draft.critical_seconds),
  retention_hours: parseInteger(draft.retention_hours),
  capacity: parseInteger(draft.capacity)
}))
const draftAccountId = computed(() => parseInteger(focusAccount.value))
const errors = computed<Partial<Record<NumericField | 'focus_account_id', string>>>(() => {
  if (!attempted.value) return {}
  const result: Partial<Record<NumericField | 'focus_account_id', string>> = {}
  for (const { name, min, max } of fields) {
    const value = values.value[name]
    if (!Number.isSafeInteger(value) || value < min || value > max) {
      result[name] = diagText('integerRange', rangeParams(min, max))
    } else if (name === 'critical_seconds' && !result.slow_seconds && value <= values.value.slow_seconds) {
      result[name] = diagText('criticalOrder')
    }
  }
  if (focusAction.value === 'start' && (!Number.isSafeInteger(draftAccountId.value) || draftAccountId.value < 1)) {
    result.focus_account_id = diagText('invalidAccount')
  }
  return result
})

function changeFocusAction(value: unknown) {
  if (value === 'keep' || value === 'start' || (value === 'stop' && focusId.value != null)) {
    focusAction.value = value
  }
}

function changeFocusDuration(value: unknown) {
  const duration = focusDurations.find(minutes => minutes === value)
  if (duration !== undefined) focusMinutes.value = duration
}

function fillDraft(data?: CollectionSettingsData) {
  snapshot.value = data
  for (const { name } of fields) draft[name] = data ? String(data[name]) : ''
  const initialAccount = props.accountId ?? 0
  focusAccount.value = data && data.focus_account_id == null && Number.isSafeInteger(initialAccount) && initialAccount > 0
    ? String(initialAccount)
    : ''
  focusAction.value = 'keep'
  focusMinutes.value = 15
  attempted.value = false
}

function beginRequest(nextPhase: 'loading' | 'saving') {
  request?.abort()
  request = new AbortController()
  phase.value = nextPhase
  saveError.value = undefined
  return request.signal
}

async function load() {
  const signal = beginRequest('loading')
  try {
    const data = await getCollectionSettings(signal)
    if (signal.aborted) return
    fillDraft(data)
    phase.value = 'ready'
  } catch {
    if (!signal.aborted) phase.value = 'loadFailed'
  }
}

async function save() {
  const current = snapshot.value
  if (!props.show || phase.value !== 'ready' || !current) return
  saveError.value = undefined
  attempted.value = true
  const invalidField = Object.keys(errors.value)[0]
  if (invalidField) {
    await nextTick()
    if (props.show && snapshot.value === current) document.getElementById(fieldId(invalidField))?.focus()
    return
  }

  let body: CollectionSettingsUpdate = { ...values.value, version: current.version }
  if (focusAction.value === 'start') {
    body = { ...body, focus_account_id: draftAccountId.value, focus_minutes: focusMinutes.value }
  } else if (focusAction.value === 'stop') {
    body = { ...body, focus_account_id: 0, focus_minutes: 0 }
  }

  const signal = beginRequest('saving')
  try {
    await saveCollectionSettings(body, signal)
    if (signal.aborted) return
    phase.value = 'saved'
    emit('saved')
    emit('close')
  } catch (error) {
    if (signal.aborted) return
    const status = (error as { status?: number } | null)?.status
    if (status === 409) {
      phase.value = 'conflict'
      return
    }
    phase.value = 'ready'
    saveError.value = status === 400 ? 'invalidSettings' : status === 404 ? 'accountMissing' : 'saveFailed'
  }
}

function requestClose() {
  if (phase.value === 'saving') return
  request?.abort()
  emit('close')
}

watch(() => props.show, show => {
  if (!show) {
    request?.abort()
    return
  }
  fillDraft()
  void load()
}, { immediate: true })

onBeforeUnmount(() => request?.abort())
</script>

<template>
  <BaseDialog
    :show="show"
    :title="diagText('title')"
    width="wide"
    body-class="collection-settings-body overscroll-contain [scrollbar-gutter:stable]"
    :show-close-button="false"
    :close-on-escape="phase !== 'saving'"
    @close="requestClose"
  >
    <form :id="formId" class="space-y-4" novalidate :aria-busy="phase === 'loading' || phase === 'saving'" @submit.prevent="save">
      <section :aria-labelledby="fieldId('sampling-heading')">
        <h4 :id="fieldId('sampling-heading')" class="text-sm font-semibold text-highlighted">{{ diagText('samplingTitle') }}</h4>
        <p class="mt-1 text-xs leading-5 text-muted">{{ diagText('samplingScope') }}</p>
        <div class="mt-3 grid grid-cols-2 gap-x-3 gap-y-2.5 sm:grid-cols-3">
          <Input
            v-for="field in fields"
            :id="fieldId(field.name)"
            :key="field.name"
            v-model="draft[field.name]"
            class="min-w-0"
            inputmode="numeric"
            autocomplete="off"
            :label="diagText(field.name)"
            :disabled="phase !== 'ready'"
            :hint="diagText('range', rangeParams(field.min, field.max))"
            :error="errors[field.name]"
          />
        </div>
      </section>

      <section class="border-t border-default pt-4" :aria-labelledby="fieldId('focus-heading')">
        <div class="flex flex-wrap items-baseline justify-between gap-x-3">
          <h4 :id="fieldId('focus-heading')" class="text-sm font-semibold text-highlighted">{{ diagText('focusTitle') }}</h4>
          <p v-if="snapshot" class="text-xs leading-5 text-muted">
            <template v-if="focusId != null">
              <strong class="font-medium text-highlighted">{{ diagText('focusCurrent', { account: focusId }) }}</strong>
              <span aria-hidden="true"> · </span>
              <template v-if="focusUntil">
                {{ diagText('focusEnds') }}
                <time class="tabular-nums" :datetime="snapshot.focus_until ?? undefined">{{ focusUntil }}</time>
              </template>
              <template v-else>{{ diagText('focusEndUnknown') }}</template>
            </template>
            <template v-else>{{ diagText('focusInactive') }}</template>
          </p>
        </div>
        <p class="mt-1 text-xs leading-5 text-muted">{{ diagText('focusScope') }}</p>
        <div class="mt-3 grid grid-cols-2 gap-x-3 gap-y-2.5 sm:grid-cols-3">
          <div class="col-span-2 min-w-0 sm:col-span-1">
            <label :for="fieldId('focus_action')" class="input-label mb-1.5 block">{{ diagText('focusAction') }}</label>
            <Select
              :id="fieldId('focus_action')"
              :aria-label="diagText('focusAction')"
              :model-value="focusAction"
              :options="focusActions"
              :searchable="false"
              :disabled="phase !== 'ready'"
              @update:model-value="changeFocusAction"
            />
          </div>
          <Input
            :id="fieldId('focus_account_id')"
            v-model="focusAccount"
            class="min-w-0"
            inputmode="numeric"
            autocomplete="off"
            :label="diagText('focusAccount')"
            :disabled="focusFieldsDisabled"
            :error="errors.focus_account_id"
          />
          <div class="min-w-0">
            <label :for="fieldId('focus_minutes')" class="input-label mb-1.5 block">{{ diagText('focusDuration') }}</label>
            <Select
              :id="fieldId('focus_minutes')"
              :aria-label="diagText('focusDuration')"
              :model-value="focusMinutes"
              :options="durationOptions"
              :searchable="false"
              :disabled="focusFieldsDisabled"
              @update:model-value="changeFocusDuration"
            />
          </div>
        </div>
      </section>

      <section class="border-t border-default pt-4" :aria-labelledby="fieldId('stats-heading')">
        <div class="flex flex-wrap items-baseline justify-between gap-x-3">
          <h4 :id="fieldId('stats-heading')" class="text-sm font-semibold text-highlighted">{{ diagText('statsTitle') }}</h4>
          <p v-if="snapshot" class="text-xs leading-5 text-muted">
            <template v-if="statsUpdated">
              {{ diagText('statsUpdated') }}
              <time class="tabular-nums" :datetime="snapshot.stats.updated_at ?? undefined">{{ statsUpdated }}</time>
            </template>
            <template v-else>{{ diagText('statsNoUpdate') }}</template>
          </p>
        </div>
        <p class="mt-1 text-xs leading-5 text-muted">{{ diagText('statsScope') }}</p>
        <dl class="mt-2.5 grid grid-cols-2 gap-px overflow-hidden rounded-[var(--su-control-radius)] border border-default bg-[var(--ui-border)] sm:grid-cols-4">
          <div
            v-for="key in statsKeys"
            :key="key"
            class="min-w-0 bg-muted px-2.5 py-2"
            :class="{ 'col-span-2': key === 'expired' }"
          >
            <dt class="text-xs leading-4 text-muted">{{ diagText(key) }}</dt>
            <dd class="mt-0.5 break-all text-sm font-semibold tabular-nums text-highlighted">
              {{ snapshot ? numberFormat.format(snapshot.stats[key]) : '—' }}
            </dd>
          </div>
        </dl>
      </section>
    </form>
    <template #footer>
      <div class="flex w-full flex-wrap items-center gap-x-4 gap-y-2">
        <p v-if="feedback" role="alert" class="flex-1 basis-48 text-xs leading-5 text-error">{{ diagText(feedback) }}</p>
        <p v-else-if="phase === 'loading'" role="status" class="sr-only">{{ diagText('loading') }}</p>
        <div class="ml-auto flex flex-wrap justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="phase === 'saving'" @click="requestClose">
            {{ diagText('cancel') }}
          </button>
          <button v-if="canReload" type="button" class="btn btn-primary min-w-24 justify-center" @click="load">{{ diagText('reload') }}</button>
          <button v-else type="submit" :form="formId" class="btn btn-primary min-w-24 justify-center" :disabled="phase !== 'ready'">
            {{ diagText(phase === 'loading' ? 'loadingButton' : phase === 'saving' ? 'saving' : 'save') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<style scoped>
:global(.modal-content:has(.collection-settings-body)) {
  max-width: 46rem;
  max-height: min(90vh, calc(100dvh - 1rem));
}
</style>
