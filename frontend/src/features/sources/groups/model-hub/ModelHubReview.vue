<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTime } from '@/utils/format'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpBlocked, isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import { modelHubAdmin, type ReviewRequest, type ReviewTask } from './api'

type Action = ReviewRequest['action']

const emit = defineEmits<{ busy: [value: boolean] }>()
const { t, locale } = useI18n()
const stepUp = useStepUp()
const panel = ref<HTMLElement>()
let opener: HTMLButtonElement | null = null
const tasks = ref<ReviewTask[]>([])
// Keep only page boundaries. Going back must read current task states.
const cursors = ref([''])
const nextCursor = ref('')
const loading = ref(false)
const submitting = ref(false)
const busy = computed(() => loading.value || submitting.value)
watch(busy, value => emit('busy', value), { flush: 'sync' })

const error = ref<'unknown' | 'loadFailed' | 'blocked' | null>(null)
const accepted = ref(false)
const draft = ref<{ id: string, action: Action, reason: string, upstreamId: string, confirmed: boolean } | null>(null)
const valid = computed(() => {
  const data = draft.value
  return data && data.reason.trim().length > 0 && data.reason.trim().length <= 500 &&
    (data.action !== 'bind' || /^[A-Za-z0-9][A-Za-z0-9_-]{0,191}$/.test(data.upstreamId.trim()))
})

function clearList() {
  tasks.value = []
  cursors.value = ['']
  nextCursor.value = ''
}

async function load(pages: string[] = ['']) {
  if (loading.value || draft.value || !pages.length) return
  loading.value = true
  error.value = null
  tasks.value = []
  if (!submitting.value) accepted.value = false
  try {
    const { items, next_cursor } = await modelHubAdmin.reviewList(pages[pages.length - 1])
    if (typeof next_cursor !== 'string' || (next_cursor && pages.includes(next_cursor)) ||
        !Array.isArray(items) || items.some(item =>
          !item.id || item.state !== 'review' || typeof item.has_upstream_id !== 'boolean'
        )) throw new Error('Invalid review page')
    tasks.value = items
    cursors.value = pages
    nextCursor.value = next_cursor
  } catch {
    clearList()
    error.value = 'loadFailed'
  } finally {
    loading.value = false
  }
}

function start(item: ReviewTask, action: Action, event: MouseEvent) {
  if (busy.value || draft.value) return
  accepted.value = false
  opener = event.currentTarget as HTMLButtonElement
  draft.value = { id: item.id, action, reason: '', upstreamId: '', confirmed: false }
  void nextTick(() => panel.value?.querySelector<HTMLElement>('form input[type=text], form textarea')?.focus())
}

function cancel() {
  if (busy.value) return
  draft.value = null
  void nextTick(() => opener?.focus())
}

async function submit() {
  if (busy.value || !valid.value || !draft.value?.confirmed) return
  const { id, action, reason, upstreamId } = draft.value
  submitting.value = true
  try {
    const result = await stepUp.run(() => modelHubAdmin.review(id, {
      action, reason: reason.trim(),
      ...(action === 'bind' ? { upstream_id: upstreamId.trim() } : {})
    }))
    if (result?.ok !== true) throw new Error('Missing review receipt')
    accepted.value = true
  } catch (err) {
    if (isStepUpCancelled(err)) {
      draft.value.confirmed = false
      submitting.value = false
      return
    }
    error.value = isStepUpBlocked(err) ? 'blocked' : 'unknown'
  }
  // Never offer actions from the pre-submit snapshot, even if the response was lost.
  draft.value = null
  clearList()
  if (accepted.value) await load()
  submitting.value = false
}

onMounted(() => load())
</script>

<template>
  <section ref="panel" class="space-y-3 text-sm text-default" :aria-busy="busy">
    <div class="sticky top-0 z-10 flex flex-wrap items-center justify-between gap-2 bg-default py-1">
      <p class="text-muted">{{ t('admin.groups.modelHub.review.hint') }}</p>
      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !!draft" @click="load()">
          {{ t('common.refresh') }}
        </button>
        <nav v-if="cursors.length > 1 || nextCursor" class="flex items-center gap-2">
          <button type="button" class="btn btn-secondary btn-sm"
            :disabled="busy || !!draft || cursors.length === 1" @click="load(cursors.slice(0, -1))">
            {{ t('pagination.previous') }}
          </button>
          <span class="tabular-nums" aria-current="page">{{ cursors.length }}</span>
          <button type="button" class="btn btn-secondary btn-sm"
            :disabled="busy || !!draft || !nextCursor" @click="load([...cursors, nextCursor])">
            {{ t('pagination.next') }}
          </button>
        </nav>
      </div>
    </div>
    <p v-if="accepted" role="status" class="text-emerald-700 dark:text-emerald-400">
      {{ t('admin.groups.modelHub.review.accepted') }}
    </p>
    <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">
      {{ t(`admin.groups.modelHub.review.${error}`) }}
    </p>
    <p v-else-if="loading || !tasks.length" role="status" class="py-8 text-center text-muted">
      {{ loading ? t('common.loading') : t('admin.groups.modelHub.review.empty') }}
    </p>
    <article v-for="item in tasks" :key="item.id" class="space-y-3 border-t border-default py-3 [overflow-wrap:anywhere]">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="min-w-0 space-y-1">
          <p class="flex flex-wrap items-center gap-2">
            <strong class="font-medium text-highlighted">{{ item.model }}</strong>
            <span class="badge badge-gray">{{ t(`admin.groups.modelHub.capability.${item.capability}`) }}</span>
            <span class="text-xs text-muted">{{ t('admin.groups.modelHub.review.group', { id: item.group_id }) }}</span>
          </p>
          <p class="text-xs text-muted">
            {{ t('admin.groups.modelHub.review.task') }}
            <code class="select-all">{{ item.id }}</code>
          </p>
          <p class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted">
            <time :datetime="item.created_at">{{ formatDateTime(item.created_at, undefined, locale) }}</time>
            <span class="tabular-nums">
              {{ t('admin.groups.modelHub.review.hold') }}
              {{ Number.isFinite(item.hold) ? item.hold.toLocaleString(locale, { maximumFractionDigits: 20 }) : '—' }}
            </span>
          </p>
          <p v-if="item.reason" class="text-xs text-amber-700 dark:text-amber-400">{{ item.reason }}</p>
        </div>
        <div v-show="draft?.id !== item.id" class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !!draft"
            @click="start(item, item.has_upstream_id ? 'query' : 'bind', $event)">
            {{ item.has_upstream_id ? t('admin.groups.modelHub.review.action.query') : t('admin.groups.modelHub.review.action.bind') }}
          </button>
          <button type="button" class="btn btn-ghost btn-sm text-red-600 dark:text-red-400"
            :disabled="busy || !!draft" @click="start(item, 'release', $event)">
            {{ t('admin.groups.modelHub.review.action.release') }}
          </button>
        </div>
      </div>
      <form v-if="draft && draft.id === item.id" class="space-y-3 rounded-lg bg-muted p-3" @submit.prevent="submit">
        <label v-if="draft.action === 'bind'" class="block">
          {{ t('admin.groups.modelHub.review.upstreamId') }}
          <input v-model="draft.upstreamId" type="text" class="input mt-1 font-mono" required
            autocomplete="off" :disabled="busy" @input="draft.confirmed = false" />
          <span class="input-hint">{{ t('admin.groups.modelHub.review.upstreamIdHint') }}</span>
        </label>
        <label class="block">
          {{ t('admin.groups.modelHub.review.reason') }}
          <textarea v-model="draft.reason" rows="2" class="input mt-1" required maxlength="500"
            :placeholder="t('admin.groups.modelHub.review.reasonHint')" :disabled="busy" @input="draft.confirmed = false" />
        </label>
        <label class="flex items-start gap-2">
          <input v-model="draft.confirmed" class="mt-1 shrink-0" type="checkbox" required :disabled="busy || !valid" />
          <span>{{ t(`admin.groups.modelHub.review.confirm.${draft.action}`) }}</span>
        </label>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="cancel">
            {{ t('common.cancel') }}
          </button>
          <button type="submit" class="btn btn-sm" :class="draft.action === 'release' ? 'btn-danger' : 'btn-primary'"
            :disabled="busy || !valid || !draft.confirmed">
            {{ submitting ? t('common.submitting') : t(`admin.groups.modelHub.review.action.${draft.action}`) }}
          </button>
        </div>
      </form>
    </article>
  </section>
  <TotpStepUpDialog :controller="stepUp" />
</template>
