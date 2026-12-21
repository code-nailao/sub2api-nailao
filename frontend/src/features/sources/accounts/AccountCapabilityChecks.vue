<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useNow } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { buildApiUrl } from '@/api/client'
import { ADMIN_UI_REQUEST_HEADER } from '@/api/adminUIRequest'
import { formatDateTime } from '@/utils/format'

type Verdict = 'untested' | 'passed' | 'wrong_answer' | 'rejected' | 'error' | 'unknown'
interface Check {
  capability: string
  max_turns?: 1 | 2 | 3
  turns?: number
  stage?: 'client_clock' | 'hosted_clock' | 'metadata' | 'frames' | 'activated' | 'no_activation'
  status: Verdict
  limitation?: string
  checked_at?: string
  expires_at?: string
  retry_at?: string
  duration_ms: number
  http_status?: number
  timed_out?: boolean
}
interface Report {
  model: string
  protocol: 'responses' | 'chat_completions'
  route_id?: string
  busy: boolean
  results: Check[]
}

const props = defineProps<{ accountId: number; modelId: string }>()
const emit = defineEmits<{ running: [value: boolean] }>()
const { t } = useI18n()
const label = (key: string) => t(`admin.accounts.capability.${key}`)
const now = useNow({ interval: 1000 })
const report = ref<Report>()
const loading = ref(false)
const running = ref(false)
const selected = ref('')
const confirmed = ref(false)
const problem = ref('')
let current: AbortController | undefined

const expired = (row: Check) => !!row.expires_at && Date.parse(row.expires_at) <= now.value.getTime()
const cooling = (row: Check) => !!row.retry_at && Date.parse(row.retry_at) > now.value.getTime()
const available = computed(() => report.value?.results.filter((row) => !row.limitation) ?? [])
const limited = computed(() => report.value?.results.filter((row) => row.limitation) ?? [])
const enabled = (row: Check) =>
  !!report.value?.route_id && !report.value.busy && !row.limitation && !cooling(row) && !running.value
const checking = (row: Check) => running.value && selected.value === row.capability
const chosen = computed(() => available.value.find((row) => row.capability === selected.value))
const hint = computed(() => {
  switch (selected.value) {
    case 'clock_call':
    case 'video_read_call': return label('callOnly')
    case 'clock': return label('clockReading')
    case 'video':
    case 'video_audio': return label('clientVideo')
    case 'persistent':
    case 'persistent_disabled': return label('activation')
    default: return ''
  }
})
const ready = computed(() => confirmed.value && !!chosen.value && enabled(chosen.value))
const tone: Record<Verdict, string> = {
  passed: 'text-success',
  wrong_answer: 'text-error',
  rejected: 'text-error',
  error: 'text-error',
  unknown: 'text-warning',
  untested: 'text-muted'
}

// The shared refresh interceptor can replay a POST. Like the account test,
// keep a single fetch, cancel on close and never forward arbitrary input.
async function request(run = false) {
  if (running.value || (run && !ready.value)) return
  current?.abort()
  const controller = new AbortController()
  current = controller
  const url = buildApiUrl(`/admin/accounts/${props.accountId}/test`)
  const body = run ? JSON.stringify({
    mode: 'capability',
    model_id: props.modelId,
    capability: selected.value,
    protocol: report.value?.protocol,
    route_id: report.value?.route_id,
    confirm_cost: true,
    confirm_max_turns: chosen.value?.max_turns
  }) : undefined
  problem.value = ''
  confirmed.value = false
  if (!run) {
    selected.value = ''
    report.value = undefined
  }
  loading.value = !!props.modelId && !run
  running.value = run
  emit('running', run)
  if (!props.modelId) return
  try {
    const response = await fetch(run ? url : `${url}?model_id=${encodeURIComponent(props.modelId)}`, {
      method: run ? 'POST' : 'GET',
      signal: controller.signal,
      redirect: 'error',
      cache: 'no-store',
      headers: {
        Authorization: `Bearer ${localStorage.getItem('auth_token')}`,
        'Content-Type': 'application/json',
        [ADMIN_UI_REQUEST_HEADER]: '1'
      },
      body
    })
    if (controller.signal.aborted) return
    if (!response.ok) {
      if (response.status === 409) problem.value = 'changed'
      if (response.status === 429) problem.value = 'limited'
      throw new Error()
    }
    const payload = await response.json()
    if (controller.signal.aborted) return
    if (payload.code !== 0 || !Array.isArray(payload.data?.results)) throw new Error()
    report.value = payload.data
  } catch {
    if (controller.signal.aborted) return
    report.value = undefined
    if (!problem.value) problem.value = run ? 'interrupted' : 'loadError'
  } finally {
    if (!controller.signal.aborted) {
      running.value = false
      loading.value = false
      selected.value = ''
      emit('running', false)
    }
  }
}

watch([() => props.accountId, () => props.modelId], () => {
  running.value = false
  void request()
}, { immediate: true })
onBeforeUnmount(() => {
  current?.abort()
  emit('running', false)
})
</script>

<template>
  <section class="space-y-3 text-sm" :aria-label="label('mode')">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="min-w-0 flex-1">
        <p class="text-xs text-muted">{{ label('target') }}</p>
        <p v-if="report" class="break-all font-medium text-highlighted">
          {{ report.model }} · {{ report.protocol === 'responses' ? 'Responses' : 'Chat Completions' }}
          <span v-if="report.route_id" class="font-mono text-xs text-muted">{{ report.route_id.slice(0, 8) }}</span>
        </p>
        <p v-else-if="!modelId">{{ t('admin.accounts.selectTestModel') }}</p>
        <p v-else-if="loading" role="status">{{ t('common.loading') }}</p>
      </div>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || running || !modelId" @click="request()">
        {{ label('refresh') }}
      </button>
    </div>
    <p v-if="problem" class="text-error" role="alert">{{ label(problem) }}</p>
    <template v-if="report">
      <p class="text-xs leading-5 text-muted">{{ label('scope') }}</p>
      <fieldset v-if="report.route_id" class="min-w-0 divide-y divide-default rounded-lg border border-default" :disabled="running">
        <legend class="sr-only">{{ label('choose') }}</legend>
        <label
          v-for="row in available"
          :key="row.capability"
          class="flex items-start gap-2 px-3 py-2"
          :class="enabled(row) ? 'cursor-pointer hover:bg-elevated' : 'cursor-default'"
        >
          <input
            v-model="selected"
            :value="row.capability"
            type="radio"
            name="capability"
            class="mt-0.5 size-4 shrink-0"
            :disabled="!enabled(row)"
            @change="confirmed = false"
          />
          <span class="min-w-0 flex-1">
            <span class="flex flex-wrap justify-between gap-x-2">
              <span>{{ label(`kind.${row.capability}`) }}</span>
              <span v-if="checking(row)" role="status">{{ t('admin.accounts.testing') }}</span>
              <span v-else-if="expired(row)" class="text-muted">{{ label('expired') }}</span>
              <span v-else :class="tone[row.status]" class="font-medium">
                {{ row.timed_out ? label('timeout') : label(`status.${row.status}`) }}
              </span>
            </span>
            <span v-if="row.stage && !expired(row) && !checking(row)" class="block text-xs text-muted">
              {{ label(`stage.${row.stage}`) }}
            </span>
            <span v-if="row.checked_at && !checking(row)" class="block text-xs text-muted">
              {{ formatDateTime(row.checked_at) }} · {{ row.duration_ms }} ms
              <span v-if="row.turns"> · {{ t('admin.accounts.capability.attempted', { turns: row.turns }) }}</span>
              <span v-if="row.http_status"> · HTTP {{ row.http_status }}</span>
            </span>
            <span v-if="cooling(row)" class="block text-xs text-muted">
              {{ t('admin.accounts.capability.cooling', { time: formatDateTime(row.retry_at) }) }}
            </span>
          </span>
        </label>
      </fieldset>
      <p v-if="report.busy" class="text-warning" role="status">{{ label('limited') }}</p>
      <div v-if="report.route_id" class="space-y-2">
        <div class="space-y-1 text-xs leading-5" aria-live="polite">
          <p v-if="chosen" class="font-medium text-highlighted">
            {{ label(`kind.${chosen.capability}`) }} ·
            {{ t('admin.accounts.capability.budget', { turns: chosen.max_turns ?? 1 }) }}
          </p>
          <p v-if="hint" class="text-muted">{{ hint }}</p>
          <p class="text-muted">{{ label('cost') }}</p>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label class="flex items-center gap-2 text-sm">
            <input v-model="confirmed" class="size-4 shrink-0" type="checkbox" :disabled="!chosen || !enabled(chosen)" />
            {{ label('consent') }}
          </label>
          <button type="button" class="btn btn-primary" :disabled="!ready" @click="request(true)">
            {{ running ? t('admin.accounts.testing') : label('run') }}
          </button>
        </div>
      </div>
      <details v-if="limited.length" class="text-xs leading-5 text-muted" :open="!report.route_id">
        <summary class="cursor-pointer font-medium">{{ label('limitations') }}</summary>
        <ul class="mt-1 space-y-1">
          <li v-for="row in limited" :key="row.capability">
            <span class="font-medium">{{ label(`kind.${row.capability}`) }}</span>
            · {{ label(`limit.${row.limitation}`) }}
          </li>
        </ul>
      </details>
    </template>
  </section>
</template>
