<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import { isStepUpCancelled, type StepUpController } from '@/composables/useStepUp'
import { automationAPI, type AutomationAccount, type AutomationPreview, type PlanRequest, type ScheduleMode } from './api'
import { useAutomationText } from './messages'

const props = defineProps<{ account?: AutomationAccount; stepUp: StepUpController }>()
const emit = defineEmits<{ saved: []; busy: [value: boolean] }>()
const { label, date, errorText } = useAutomationText()
const modes: ScheduleMode[] = ['relative', 'at', 'weekly']
const days = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun']
const draft = reactive({ mode: 'relative' as ScheduleMode, zone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  at: '', delay: 15, duration: 60, start: '01:00', end: '03:00', weekdays: [1] })
const review = shallowRef<{ input: PlanRequest; preview: AutomationPreview }>()
const confirmed = ref(false)
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const notice = ref('')
let current: AbortController | undefined

function clockMinutes(clock: string) {
  const [hours, minutes] = clock.split(':').map(Number)
  return 60 * hours + minutes
}
const input = computed<PlanRequest | null>(() => {
  if (!props.account || !draft.zone.trim()) return null
  const time_zone = draft.zone.trim()
  const mode = draft.mode
  if (mode === 'weekly') {
    if (!draft.weekdays.length || !draft.start || !draft.end || draft.start === draft.end) return null
    return { account_id: props.account.id, schedule: { mode, time_zone, weekdays: [...draft.weekdays], start_minute: clockMinutes(draft.start), end_minute: clockMinutes(draft.end) } }
  }
  if (!Number.isInteger(draft.duration) || draft.duration < 0 || draft.duration > 43200) return null
  if (mode === 'at') {
    if (!draft.at) return null
    return { account_id: props.account.id, schedule: { mode, time_zone, at_local: draft.at, duration_minutes: draft.duration } }
  }
  if (!Number.isInteger(draft.delay) || draft.delay < 1 || draft.delay > 259200) return null
  return { account_id: props.account.id, schedule: { mode, time_zone, after_minutes: draft.delay, duration_minutes: draft.duration } }
})

watch(input, () => {
  current?.abort()
  current = undefined
  loading.value = false
  review.value = undefined
  confirmed.value = false
  error.value = ''
  notice.value = ''
}, { flush: 'sync' })
onBeforeUnmount(() => current?.abort())

async function preview() {
  if (!input.value || saving.value || loading.value) return
  const request = input.value
  const controller = new AbortController()
  current = controller
  loading.value = true
  error.value = ''
  notice.value = ''
  review.value = undefined
  confirmed.value = false
  try {
    const result = await automationAPI.preview(request, controller.signal)
    if (current === controller) review.value = { input: request, preview: result }
  } catch (err) {
    if (current === controller) error.value = errorText(err, 'previewFailed')
  } finally {
    if (current === controller) loading.value = false
  }
}

async function save() {
  const action = review.value
  if (!action?.preview.can_save || !confirmed.value || saving.value) return
  saving.value = true
  emit('busy', true)
  error.value = ''
  try {
    await props.stepUp.run(() => automationAPI.create(action.input, action.preview))
    review.value = undefined
    confirmed.value = false
    notice.value = label('planSaved')
    emit('saved')
  } catch (err) {
    if (!isStepUpCancelled(err)) {
      error.value = errorText(err, 'writeFailed')
      confirmed.value = false
    }
  } finally {
    saving.value = false
    emit('busy', false)
  }
}
</script>

<template>
  <section class="card min-w-0 space-y-3 p-4 sm:p-5">
    <h2 class="font-semibold text-highlighted">{{ label('newSchedule') }}</h2>
    <p v-if="!account" class="text-sm text-muted">{{ label('noAccount') }}</p>
    <template v-else>
      <p class="text-sm font-medium text-toned">{{ account.name }} <span class="text-muted">#{{ account.id }}</span></p>
      <form @submit.prevent="preview">
        <fieldset class="space-y-3" :disabled="saving">
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="space-y-1 text-sm"><span>{{ label('mode') }}</span>
              <select v-model="draft.mode" class="input"><option v-for="mode in modes" :key="mode" :value="mode">{{ label(mode) }}</option></select>
            </label>
            <label class="space-y-1 text-sm"><span>{{ label('zone') }}</span><input v-model="draft.zone" class="input" required maxlength="64" /></label>
            <label v-if="draft.mode === 'relative'" class="space-y-1 text-sm"><span>{{ label('delay') }}</span>
              <input v-model.number="draft.delay" type="number" min="1" max="259200" required class="input" /></label>
            <label v-if="draft.mode === 'at'" class="space-y-1 text-sm"><span>{{ label('localTime') }}</span>
              <input v-model="draft.at" type="datetime-local" required class="input" /></label>
            <label v-if="draft.mode !== 'weekly'" class="space-y-1 text-sm"><span>{{ label('duration') }}</span>
              <input v-model.number="draft.duration" type="number" min="0" max="43200" required class="input" />
              <span class="block text-xs text-muted">{{ label('durationHelp') }}</span></label>
            <template v-else>
              <label class="space-y-1 text-sm"><span>{{ label('start') }}</span><input v-model="draft.start" type="time" required class="input" /></label>
              <label class="space-y-1 text-sm"><span>{{ label('end') }}</span><input v-model="draft.end" type="time" required class="input" /></label>
            </template>
          </div>
          <fieldset v-if="draft.mode === 'weekly'" class="flex flex-wrap gap-3 text-sm">
            <legend class="mb-1 text-sm font-medium">{{ label('weekdays') }}</legend>
            <label v-for="(day, index) in days" :key="day" class="flex items-center gap-1.5"><input v-model="draft.weekdays" type="checkbox" :value="index + 1" />{{ label(day) }}</label>
          </fieldset>
          <button type="submit" class="btn btn-secondary" :disabled="!input || loading">{{ loading ? label('loading') : label('preview') }}</button>
        </fieldset>
      </form>
      <section v-if="review" aria-live="polite" class="space-y-3 rounded-lg border border-default bg-elevated p-3">
        <h3 class="text-sm font-semibold text-highlighted">{{ label('previewTitle') }}</h3>
        <dl class="grid items-baseline gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
          <dt class="text-muted">{{ label('scheduling') }}</dt><dd>{{ label(review.preview.schedulable ? 'on' : 'off') }}</dd>
          <dt class="text-muted">{{ label('groups') }}</dt><dd>{{ review.preview.group_ids.map(id => `#${id}`).join(', ') || '—' }}</dd>
          <dt class="text-muted">{{ label('pauseAt') }}</dt><dd>{{ date(review.preview.execute_at, review.preview.time_zone) }} {{ review.preview.time_zone }}<span class="block text-xs text-muted">{{ date(review.preview.execute_at, 'UTC') }} {{ label('utc') }}</span></dd>
          <dt class="text-muted">{{ label('restoreAt') }}</dt><dd>{{ review.preview.restore_at ? `${date(review.preview.restore_at, review.preview.time_zone)} ${review.preview.time_zone}` : label('noRestore') }}<span v-if="review.preview.restore_at" class="block text-xs text-muted">{{ date(review.preview.restore_at, 'UTC') }} {{ label('utc') }}</span></dd>
          <dt class="text-muted">{{ label('cost') }}</dt><dd>{{ label('zeroCost') }}</dd>
        </dl>
        <p v-if="!review.preview.can_save" role="status" class="text-sm text-amber-800 dark:text-amber-300">
          {{ label(review.preview.reason) }} {{ review.preview.group_risks.map(id => `#${id}`).join(', ') }}
        </p>
        <template v-else>
          <label class="flex items-center gap-2 text-sm"><input v-model="confirmed" type="checkbox" :disabled="saving" />{{ label('confirmPlan') }}</label>
          <button type="button" class="btn btn-primary" :disabled="!confirmed || saving" @click="save">{{ saving ? label('loading') : label('create') }}</button>
        </template>
      </section>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="notice" role="status" class="text-sm text-green-700 dark:text-green-300">{{ notice }}</p>
    </template>
  </section>
</template>
