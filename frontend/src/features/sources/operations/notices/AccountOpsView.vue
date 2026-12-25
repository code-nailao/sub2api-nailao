<template>
  <AppLayout>
    <div class="notice-page min-h-[calc(100dvh-5rem)] w-full min-w-0 space-y-4">
      <header class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
        <h1 class="shrink-0 text-xl font-semibold text-highlighted">{{ label('title') }}</h1>
        <div class="flex h-11 items-center gap-2 overflow-x-auto whitespace-nowrap">
          <RouterLink v-if="section === 'overview'" to="/admin/upstream-balances" class="btn btn-secondary">
            {{ label('walletLink') }}
          </RouterLink>
          <button type="button" class="btn btn-secondary" :disabled="loading" @click="load()">
            {{ label('refresh') }}
          </button>
          <button
            v-if="section === 'channels' || section === 'rules'"
            type="button" class="btn btn-primary" @click="editor = { kind: section }"
          >
            {{ label(section === 'channels' ? 'createdChannel' : 'createdRule') }}
          </button>
        </div>
      </header>
      <nav class="flex gap-1 overflow-x-auto whitespace-nowrap border-b border-default" :aria-label="label('title')">
        <RouterLink
          v-for="link in tabs" :key="link" :to="sectionPath(link)"
          class="border-b-2 transition-none px-3 py-2 text-sm font-medium"
          :class="section === link ? 'border-primary-500 text-primary-700 dark:text-primary-300' : 'border-transparent text-muted hover:text-highlighted'"
          :aria-current="section === link ? 'page' : undefined"
        >
          {{ label('sections.' + link) }}
        </RouterLink>
      </nav>

      <div v-if="message" role="status" class="flex flex-wrap items-center gap-2 rounded-lg bg-primary-50 px-3 py-2 text-sm text-primary-800 dark:bg-primary-950/40 dark:text-primary-200">
        {{ label(message) }}
        <RouterLink v-if="testChannelFilter" :to="recordLink({ event: 'test', channel_id: testChannelFilter })" class="font-medium underline">
          {{ label('viewRecords') }}
        </RouterLink>
      </div>

      <form v-if="section !== 'overview'" class="flex flex-wrap items-center gap-2" @submit.prevent="applyFilters">
        <template v-if="section === 'records'">
          <select v-model="filters.source" class="input w-auto" :aria-label="label('from')">
            <option value="">{{ label('from') }} · {{ label('all') }}</option>
            <option value="account_ops">{{ label('sources.account_ops') }}</option>
            <option value="wallet">{{ label('sources.wallet') }}</option>
          </select>
          <select v-model="filters.event" class="input w-auto" :aria-label="label('event')">
            <option value="">{{ label('event') }} · {{ label('all') }}</option>
            <option v-for="event in recordEvents" :key="event" :value="event">{{ label('events.' + event) }}</option>
          </select>
          <select v-model="filters.status" class="input w-auto" :aria-label="label('status')">
            <option value="">{{ label('status') }} · {{ label('all') }}</option>
            <option v-for="status in recordStatuses" :key="status" :value="status">{{ label('statuses.' + status) }}</option>
          </select>
          <input
            v-for="field in recordIds" :key="field.key" v-model.trim="filters[field.key]" class="input w-32"
            :inputmode="field.key === 'wallet_id' ? 'text' : 'numeric'"
            :pattern="field.key === 'wallet_id' ? '[a-zA-Z0-9_\\-]+' : '[1-9][0-9]*'"
            :maxlength="field.key === 'wallet_id' ? 80 : 19"
            :placeholder="label(field.label)" :aria-label="label(field.label)"
          />
        </template>
        <template v-else>
          <input
            v-model.trim="filters.q" class="input w-full max-w-xs" maxlength="200"
            :placeholder="label(section === 'channels' ? 'channelSearch' : 'ruleSearch')"
            :aria-label="label(section === 'channels' ? 'channelSearch' : 'ruleSearch')"
          />
          <select v-model="filters.enabled" class="input w-auto" :aria-label="label('status')">
            <option value="">{{ label('status') }} · {{ label('all') }}</option>
            <option value="true">{{ label('enabled') }}</option>
            <option value="false">{{ label('disabled') }}</option>
          </select>
        </template>
        <select v-if="section === 'channels'" v-model="filters.kind" class="input w-auto" :aria-label="label('type')">
          <option value="">{{ label('type') }} · {{ label('all') }}</option>
          <option v-for="kind in channelKinds" :key="kind" :value="kind">{{ label('kinds.' + kind) }}</option>
        </select>
        <select v-if="section === 'rules'" v-model="filters.scope" class="input w-auto" :aria-label="label('scope')">
          <option value="">{{ label('scope') }} · {{ label('all') }}</option>
          <option value="account">{{ label('scopes.account') }}</option>
          <option value="group">{{ label('scopes.group') }}</option>
        </select>
        <select v-if="section !== 'channels'" v-model="filters.metric" class="input w-auto" :aria-label="label('metric')">
          <option value="">{{ label('metric') }} · {{ label('all') }}</option>
          <option v-for="metric in metrics" :key="metric" :value="metric">{{ label('metrics.' + metric) }}</option>
        </select>
        <button type="submit" class="btn btn-secondary" :disabled="loading">{{ label('search') }}</button>
      </form>

      <div v-if="loadError" role="alert" class="card flex items-center justify-between gap-3 p-4 text-sm text-red-700 dark:text-red-300">
        {{ label('errors.' + loadError) }}
        <button type="button" class="btn btn-secondary" @click="load()">{{ label('retry') }}</button>
      </div>
      <div v-if="pending && section === 'overview'" class="min-h-64">
        <div v-if="showSkeleton" class="space-y-4" role="status">
          <span class="sr-only">{{ label('loading') }}</span>
          <div class="card h-24" />
          <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-5">
            <div v-for="n in 5" :key="n" class="card h-28 p-4"><div class="h-4 w-20 rounded bg-elevated" /></div>
          </div>
        </div>
      </div>

      <div v-if="overview" v-show="section === 'overview' && !loadError" class="space-y-4">
        <section class="card flex flex-wrap items-start justify-between gap-4 p-5" aria-labelledby="account-notice-automatic">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <h2 id="account-notice-automatic" class="font-semibold">{{ label('automatic') }}</h2>
              <span class="rounded-full px-2 py-0.5 text-xs font-medium" :class="stateClass(overview.config.enabled ? 'sent' : 'recorded')">
                {{ label(overview.config.enabled ? 'enabled' : 'disabled') }}
              </span>
            </div>
            <p class="mt-1 text-sm text-muted">{{ label('configHelp') }}</p>
          </div>
          <button type="button" class="btn btn-secondary" @click="confirmSettings(overview)">
            {{ label(overview.config.enabled ? 'disable' : 'enable') }}
          </button>
        </section>
        <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-5">
          <RouterLink :to="sectionPath('channels')" class="card p-4 hover:bg-elevated">
            <div class="text-sm text-muted">{{ label('sections.channels') }}</div>
            <div class="mt-1 text-xl font-semibold tabular-nums">{{ overview.channels }}</div>
            <div class="mt-1 text-xs text-muted">{{ label('countEnabled', { enabled: overview.enabled_channels, total: overview.channels }) }}</div>
          </RouterLink>
          <RouterLink :to="sectionPath('rules')" class="card p-4 hover:bg-elevated">
            <div class="text-sm text-muted">{{ label('sections.rules') }}</div>
            <div class="mt-1 text-xl font-semibold tabular-nums">{{ overview.rules }}</div>
            <div class="mt-1 text-xs text-muted">{{ label('countEnabled', { enabled: overview.enabled_rules, total: overview.rules }) }}</div>
          </RouterLink>
          <div class="card p-4">
            <div class="text-sm text-muted">{{ label('incident') }}</div>
            <div class="mt-1 text-xl font-semibold tabular-nums">{{ overview.active_incidents }}</div>
          </div>
          <RouterLink :to="recordLink({ status: 'pending' })" class="card p-4 hover:bg-elevated">
            <div class="text-sm text-muted">{{ label('queued') }}</div>
            <div class="mt-1 text-xl font-semibold tabular-nums">{{ overview.queued }}</div>
          </RouterLink>
          <RouterLink :to="recordLink({ status: 'uncertain' })" class="card p-4 hover:bg-elevated">
            <div class="text-sm text-muted">{{ label('uncertain') }}</div>
            <div class="mt-1 text-xl font-semibold tabular-nums">{{ overview.uncertain }}</div>
          </RouterLink>
        </div>
        <p class="text-sm text-muted">{{ label('legacyHelp') }}</p>
      </div>

      <section v-show="section !== 'overview' && !loadError" class="card overflow-hidden" :aria-label="label('sections.' + section)">
        <div v-show="section === 'channels'" class="overflow-x-auto">
          <table class="w-full min-w-[610px] text-left text-sm">
            <thead class="bg-elevated text-xs font-semibold text-toned">
              <tr>
                <th class="px-4 py-3">{{ label('name') }}</th><th class="px-4 py-3">{{ label('type') }}</th>
                <th class="px-4 py-3">{{ label('status') }}</th><th class="px-4 py-3 text-right">{{ label('actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-default">
              <tr v-for="row in channels" :key="row.id">
                <td class="px-4 py-3 font-medium">{{ row.name }} <span class="text-xs text-muted">#{{ row.id }}</span></td>
                <td class="px-4 py-3">
                  {{ label('kinds.' + row.kind) }}
                  <div v-if="row.configured || row.signed" class="text-xs text-muted">{{ label(row.signed ? 'signed' : 'configured') }}</div>
                </td>
                <td class="px-4 py-3">
                  <span class="rounded-full px-2 py-1 text-xs" :class="stateClass(row.enabled ? 'sent' : 'recorded')">
                    {{ label(row.enabled ? 'enabled' : 'disabled') }}
                  </span>
                </td>
                <td class="px-4 py-3">
                  <div class="flex justify-end gap-2 whitespace-nowrap">
                    <button type="button" class="btn btn-secondary px-2 py-1" @click="editor = { kind: 'channels', channel: row }">{{ label('edit') }}</button>
                    <button type="button" class="btn btn-secondary px-2 py-1" @click="confirmTest(row)">{{ label('test') }}</button>
                    <button type="button" class="btn btn-secondary px-2 py-1" @click="confirmDeleteChannel(row)">{{ label('remove') }}</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-show="section === 'rules'" class="overflow-x-auto">
          <table class="w-full min-w-[700px] text-left text-sm">
            <thead class="bg-elevated text-xs font-semibold text-toned">
              <tr>
                <th class="px-4 py-3">{{ label('target') }}</th><th class="px-4 py-3">{{ label('threshold') }}</th>
                <th class="px-4 py-3">{{ label('sections.channels') }}</th><th class="px-4 py-3">{{ label('status') }}</th>
                <th class="px-4 py-3 text-right">{{ label('actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-default">
              <tr v-for="row in rules" :key="row.id">
                <td class="px-4 py-3">
                  <div class="font-medium">{{ row.target_name || label('missingTarget', { id: row.target_id }) }}</div>
                  <div class="text-xs text-muted">{{ label('scopes.' + row.scope) }} #{{ row.target_id }} · {{ label('ruleId', { id: row.id }) }}</div>
                </td>
                <td class="px-4 py-3">
                  <div>{{ label('metrics.' + row.metric) }}</div>
                  <div class="tabular-nums text-muted">{{ row.metric === 'balance' ? '≤' : '≥' }} {{ row.threshold }} {{ row.metric === 'balance' ? row.unit : '%' }}</div>
                </td>
                <td class="px-4 py-3 text-toned">{{ row.channel_ids.map((id) => '#' + id).join(', ') }}</td>
                <td class="px-4 py-3">
                  <span class="rounded-full px-2 py-1 text-xs" :class="stateClass(row.enabled ? 'sent' : 'recorded')">
                    {{ label(row.enabled ? 'enabled' : 'disabled') }}
                  </span>
                  <div v-if="row.notify_recovery" class="mt-1 text-xs text-muted">{{ label('recovery') }}</div>
                  <div v-if="row.notify_failure" class="text-xs text-muted">{{ label('failSignals') }}</div>
                </td>
                <td class="px-4 py-3">
                  <div class="flex justify-end gap-2 whitespace-nowrap">
                    <button type="button" class="btn btn-secondary px-2 py-1" @click="editor = { kind: 'rules', rule: row }">{{ label('edit') }}</button>
                    <button type="button" class="btn btn-secondary px-2 py-1" @click="confirmDeleteRule(row)">{{ label('remove') }}</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-show="section === 'records'" class="overflow-x-auto">
          <table class="w-full min-w-[760px] text-left text-sm">
            <thead class="bg-elevated text-xs font-semibold text-toned">
              <tr>
                <th class="px-4 py-3">{{ label('createdAt') }}</th><th class="px-4 py-3">{{ label('event') }}</th>
                <th class="px-4 py-3">{{ label('target') }}</th><th class="px-4 py-3">{{ label('channel') }}</th>
                <th class="px-4 py-3">{{ label('result') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-default">
              <tr v-for="row in records" :key="row.id">
                <td class="whitespace-nowrap px-4 py-3 tabular-nums">{{ formatTime(row.created_at) }}</td>
                <td class="px-4 py-3">
                  <div class="font-medium">{{ label('events.' + row.event) }}</div>
                  <div class="text-xs text-muted">{{ label('sources.' + row.source) }}</div>
                </td>
                <td class="px-4 py-3">
                  <div v-if="row.subject_key" class="max-w-56 break-all text-toned">{{ subject(row) }}</div>
                  <div v-if="row.scope && row.target_id" class="text-xs text-muted">{{ label('scopes.' + row.scope) }} #{{ row.target_id }}</div>
                  <div v-if="row.metric" class="text-xs text-muted">{{ label('metrics.' + row.metric) }}</div>
                  <div v-if="row.value" class="text-xs text-muted">{{ label('observed') }} {{ row.value }} {{ row.unit || '%' }}</div>
                  <div v-if="row.actor_id" class="text-xs text-muted">{{ label('operator') }} #{{ row.actor_id }}</div>
                </td>
                <td class="px-4 py-3">
                  <div v-if="row.channel_id">#{{ row.channel_id }}</div>
                  <div v-if="row.rule_id" class="text-xs text-muted">{{ label('ruleId', { id: row.rule_id }) }}</div>
                </td>
                <td class="px-4 py-3">
                  <span class="rounded-full px-2 py-1 text-xs font-medium" :class="stateClass(row.status)">
                    {{ label('statuses.' + row.status) }}
                  </span>
                  <div v-if="row.result_code && te('results.' + row.result_code)" class="mt-1 text-xs text-muted">{{ label('results.' + row.result_code) }}</div>
                  <div v-if="row.attempts" class="text-xs text-muted">{{ label('attempts') }} {{ row.attempts }}</div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="section !== 'overview' && !pending && !rowCount" class="p-8 text-center text-sm text-muted">
          {{ label(section === 'channels' ? 'channelEmpty' : section === 'rules' ? 'ruleEmpty' : 'recordEmpty') }}
        </p>
        <div v-if="pending && section !== 'overview'" class="min-h-24">
          <div v-if="showSkeleton" role="status" class="space-y-5 p-5">
            <span class="sr-only">{{ label('loading') }}</span>
            <div v-for="n in 3" :key="n" class="h-3 rounded bg-elevated" :class="n === 2 ? 'w-2/3' : 'w-5/6'" />
          </div>
        </div>
        <Pagination
          v-if="!pending && total > 0" :total="total" :page="page" :page-size="pageSize"
          :show-page-size-selector="false" @update:page="setPage"
        />
      </section>
    </div>

    <NoticeEditor
      v-if="editor" :mode="editor.kind" :existing-channel="editor.channel"
      :existing-rule="editor.rule" :step-up="stepUp" @close="editor = null" @saved="editorSaved"
    />
    <BaseDialog
      v-if="confirmation" :show="true" :title="confirmation.title" width="narrow"
      :close-button-disabled="mutating" :close-on-escape="!mutating" :close-on-click-outside="!mutating"
      @close="confirmation = null"
    >
      <p class="text-sm text-toned">{{ confirmation.body }}</p>
      <p v-if="actionError" role="alert" class="mt-3 text-sm text-red-700 dark:text-red-300">{{ label(actionError) }}</p>
      <RouterLink v-if="confirmation.channel" :to="recordLink({ event: 'test', channel_id: confirmation.channel })" class="mt-2 inline-block text-sm text-primary-700 underline dark:text-primary-300">
        {{ label('viewRecords') }}
      </RouterLink>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="mutating" @click="confirmation = null">{{ label('cancel') }}</button>
          <button type="button" class="btn btn-primary" :disabled="mutating" @click="perform">
            {{ mutating ? label('saving') : confirmation.title }}
          </button>
        </div>
      </template>
    </BaseDialog>
    <TotpStepUpDialog :controller="stepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import {
  channelKinds, metrics, recordEvents, recordStatuses, noticeAPI, noticeErrorMarker,
  type NoticeChannel, type NoticeOverview, type NoticeRecord, type NoticeRule, type NoticeSection
} from './api'
import { useNoticeMessages } from './messages'
import NoticeEditor from './NoticeEditor.vue'

const props = withDefaults(defineProps<{ section?: NoticeSection }>(), { section: 'overview' })
const { t: label, te, locale } = useNoticeMessages()
const route = useRoute()
const stepUp = useStepUp()
const tabs: NoticeSection[] = ['overview', 'channels', 'rules', 'records']
const recordIds = [
  { key: 'account_id', label: 'accountId' }, { key: 'group_id', label: 'groupId' },
  { key: 'wallet_id', label: 'walletId' }, { key: 'channel_id', label: 'channelId' }
] as const
const blankFilters = () => ({
  q: '', kind: '', enabled: '', scope: '', metric: '', source: '', event: '', status: '',
  account_id: '', group_id: '', wallet_id: '', channel_id: ''
})
const filters = reactive(blankFilters())
const applied = ref(blankFilters())
const page = ref(1)
const pageSize = 20
const total = ref(0)
const channels = ref<NoticeChannel[]>([])
const rules = ref<NoticeRule[]>([])
const records = ref<NoticeRecord[]>([])
const overview = ref<NoticeOverview>()
const loading = ref(false)
const pending = ref(true)
const loadError = ref('')
const message = ref('')
const testChannelFilter = ref(0)
const editor = ref<{ kind: 'channels' | 'rules'; channel?: NoticeChannel; rule?: NoticeRule } | null>(null)
const confirmation = ref<{ title: string; body: string; run: () => Promise<string>; channel?: number } | null>(null)
const actionError = ref('')
const mutating = ref(false)
const testRequests = new Map<number, string>()
let controller: AbortController | undefined
const showSkeleton = ref(false)
let skeletonTimer: ReturnType<typeof setTimeout> | undefined
// AppLayout is keyed by identity and role. Keep one result per tab only in this instance.
const results = new Map<NoticeSection, { key: string; total: number; time: number }>()

function stopSkeleton() {
  clearTimeout(skeletonTimer)
  skeletonTimer = undefined
  showSkeleton.value = false
}

const rowCount = computed(() => props.section === 'channels' ? channels.value.length
  : props.section === 'rules' ? rules.value.length : records.value.length)

watch(() => [props.section, route.query], () => {
  Object.assign(filters, blankFilters())
  if (props.section === 'records') {
    if (typeof route.query.status === 'string') filters.status = route.query.status
    if (typeof route.query.event === 'string') filters.event = route.query.event
    if (typeof route.query.channel_id === 'string') filters.channel_id = route.query.channel_id
  }
  editor.value = null
  confirmation.value = null
  message.value = ''
  testChannelFilter.value = 0
  void applyFilters()
}, { immediate: true })

onBeforeUnmount(() => {
  controller?.abort()
  stopSkeleton()
  confirmation.value = null
})

function sectionPath(value: NoticeSection) {
  return value === 'overview' ? '/admin/account-ops' : '/admin/account-ops/' + value
}

function recordLink(query: Record<string, number | string>) {
  return { path: sectionPath('records'), query }
}

function applyFilters() {
  applied.value = { ...filters }
  page.value = 1
  return load(true)
}

function setPage(next: number) {
  page.value = next
  void load(true)
}

async function load(navigating = false) {
  controller?.abort()
  stopSkeleton()
  controller = new AbortController()
  const { signal } = controller
  const section = props.section
  const key = JSON.stringify([page.value, applied.value])
  const previous = results.get(section)
  const reuse = previous?.key === key && (!navigating || Date.now() - previous.time < 15_000)
  pending.value = !reuse
  total.value = reuse ? previous.total : 0
  if (!reuse) {
    results.delete(section)
    if (section === 'overview') overview.value = undefined
    else if (section === 'channels') channels.value = []
    else if (section === 'rules') rules.value = []
    else records.value = []
    skeletonTimer = setTimeout(() => { showSkeleton.value = true }, 140)
  }
  loading.value = true
  loadError.value = ''
  try {
    if (section === 'overview') {
      const result = await noticeAPI.overview(signal)
      if (!signal.aborted) overview.value = result
      return
    }
    const filter = applied.value
    const base = { page: page.value, page_size: pageSize }
    let count: number
    if (section === 'channels') {
      const result = await noticeAPI.channels({ ...base, kind: filter.kind, q: filter.q, enabled: filter.enabled }, signal)
      if (!signal.aborted) channels.value = result.items
      count = result.total
    } else if (section === 'rules') {
      const result = await noticeAPI.rules({
        ...base, scope: filter.scope, metric: filter.metric, q: filter.q, enabled: filter.enabled
      }, signal)
      if (!signal.aborted) rules.value = result.items
      count = result.total
    } else {
      const result = await noticeAPI.records({
        ...base, source: filter.source, event: filter.event, status: filter.status, metric: filter.metric,
        wallet_id: filter.wallet_id, account_id: filter.account_id, group_id: filter.group_id, channel_id: filter.channel_id
      }, signal)
      if (!signal.aborted) records.value = result.items
      count = result.total
    }
    if (signal.aborted) return
    total.value = count
    const lastPage = Math.max(1, Math.ceil(count / pageSize))
    if (page.value > lastPage) setPage(lastPage)
  } catch (cause) {
    if (!signal.aborted) {
      results.delete(section)
      loadError.value = noticeErrorMarker(cause, 'load')
    }
  } finally {
    if (!signal.aborted) {
      stopSkeleton()
      if (!loadError.value) results.set(section, { key, total: total.value, time: Date.now() })
      pending.value = false
      loading.value = false
    }
  }
}

function editorSaved() {
  results.clear()
  editor.value = null
  message.value = 'saved'
  testChannelFilter.value = 0
  void load()
}

function showConfirmation(title: string, body: string, run: () => Promise<string>, channel?: number) {
  actionError.value = ''
  confirmation.value = { title, body, run, channel }
}

function confirmSettings(data: NoticeOverview) {
  const enabled = !data.config.enabled
  showConfirmation(label(enabled ? 'enable' : 'disable'), label(enabled ? 'enableHelp' : 'disableHelp'), async () => {
    await noticeAPI.settings(data.config.revision, enabled)
    return 'configSaved'
  })
}

function confirmDeleteChannel(channel: NoticeChannel) {
  showConfirmation(label('remove'), label('removeChannel', { name: channel.name }), async () => {
    await noticeAPI.deleteChannel(channel.id, channel.revision)
    return 'deleted'
  })
}

function confirmDeleteRule(rule: NoticeRule) {
  showConfirmation(label('remove'), label('removeRule'), async () => {
    await noticeAPI.deleteRule(rule.id, rule.revision)
    return 'deleted'
  })
}

function confirmTest(channel: NoticeChannel) {
  showConfirmation(label('test'), label('testHelp', { name: channel.name }), async () => {
    const id = testRequests.get(channel.id) ?? crypto.randomUUID()
    testRequests.set(channel.id, id)
    const result = await noticeAPI.testChannel(channel.id, channel.revision, id)
    testRequests.delete(channel.id)
    return result.status === 'pending' ? 'testQueued' : 'testExisting'
  }, channel.id)
}

async function perform() {
  const pending = confirmation.value
  if (!pending || mutating.value) return
  mutating.value = true
  actionError.value = ''
  try {
    const outcome = await stepUp.run(pending.run)
    results.clear()
    if (confirmation.value !== pending) return
    confirmation.value = null
    message.value = outcome
    testChannelFilter.value = pending.channel ?? 0
    void load()
  } catch (cause) {
    if (confirmation.value === pending && !isStepUpCancelled(cause)) {
      const marker = noticeErrorMarker(cause, 'write')
      actionError.value = pending.channel && ['write', 'NOTICE_UNAVAILABLE'].includes(marker) ? 'testUncertain' : 'errors.' + marker
    }
  } finally {
    mutating.value = false
  }
}

function formatTime(raw: string) {
  return new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'short' }).format(new Date(raw))
}

function subject(row: NoticeRecord) {
  const [type, id] = row.subject_key?.split(':') || []
  return type === 'wallet' ? label('walletId') + ' ' + id : label('accountId') + ' #' + id
}

function stateClass(status: string) {
  if (status === 'sent') return 'bg-green-50 text-green-700 dark:bg-green-950/60 dark:text-green-300'
  if (status === 'failed') return 'bg-red-50 text-red-700 dark:bg-red-950/60 dark:text-red-300'
  if (status === 'uncertain' || status === 'retry') return 'bg-amber-50 text-amber-800 dark:bg-amber-950/60 dark:text-amber-300'
  return 'bg-elevated text-toned'
}
</script>

<style scoped>
:global(html:has(.notice-page)) { scrollbar-gutter: stable; }
.notice-page { overflow-anchor: none; }
</style>
