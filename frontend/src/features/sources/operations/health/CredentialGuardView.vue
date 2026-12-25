<template>
  <AppLayout>
    <div class="w-full min-w-0 space-y-4">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div class="space-y-1">
          <h1 class="text-xl font-semibold text-gray-900 dark:text-white">{{ msg('title') }}</h1>
          <p class="text-sm text-gray-600 dark:text-dark-300">{{ msg('scopeNote') }}</p>
        </div>
        <button type="button" class="btn btn-secondary" :disabled="loading || pending" @click="refresh">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
          {{ msg('refresh') }}
        </button>
      </header>

      <nav class="flex flex-wrap gap-1" :aria-label="msg('title')">
        <button
          v-for="item in tabs" :key="item" type="button" :aria-pressed="tab === item"
          class="rounded-lg px-3 py-2 text-sm font-medium"
          :class="tab === item ? 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300' : 'text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-800'"
          @click="switchTab(item)"
        >{{ msg(item) }}</button>
      </nav>

      <div class="card space-y-3 p-3">
        <form class="flex flex-wrap items-end gap-2" @submit.prevent="applyFilters">
          <label v-if="tab !== 'groups'" class="flex min-w-24 flex-col gap-1 text-sm">
            {{ msg('accountID') }}
            <input v-model.trim="draft.account" class="input w-32" inputmode="numeric" :aria-label="msg('accountID')" />
          </label>
          <label class="flex min-w-24 flex-col gap-1 text-sm">
            {{ msg('groupID') }}
            <input v-model.trim="draft.group" class="input w-32" inputmode="numeric" :aria-label="msg('groupID')" />
          </label>
          <template v-if="tab === 'accounts'">
            <label class="flex flex-col gap-1 text-sm">
              {{ msg('platform') }}
              <select v-model="draft.platform" class="input w-36" :aria-label="msg('platform')">
                <option value="">{{ msg('allPlatforms') }}</option>
                <option v-for="item in platformOptions" :key="item.value" :value="item.value">{{ item.label }}</option>
                <option value="other">{{ msg('otherPlatform') }}</option>
              </select>
            </label>
            <label class="flex flex-col gap-1 text-sm">
              {{ msg('state') }}
              <select v-model="draft.state" class="input" :aria-label="msg('state')">
                <option value="">{{ msg('allStates') }}</option>
                <option v-for="state in states" :key="state" :value="state">{{ msg(state) }}</option>
              </select>
            </label>
          </template>
          <button type="submit" class="btn btn-secondary">{{ msg('filter') }}</button>
          <button type="button" class="btn btn-secondary" @click="clearFilters">{{ msg('clear') }}</button>
          <button
            v-if="tab !== 'audit'" type="button" class="btn btn-primary sm:ml-auto"
            :disabled="loading || pending || !selectedTargets.length"
            @click="openPolicy(selectedTargets)"
          >{{ msg('batch') }}<span v-if="selectedTargets.length"> ({{ selectedTargets.length }})</span></button>
        </form>
        <p v-if="filterError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ msg(filterError) }}</p>
      </div>

      <p v-if="actionError" role="alert" class="card p-3 text-sm text-red-600 dark:text-red-400">{{ msg(actionError) }}</p>
      <p v-if="notice" role="status" class="card p-3 text-sm text-gray-700 dark:text-dark-200">
        {{ msg(notice.label) }}<template v-if="notice.detail"> · {{ notice.detail }}</template>
      </p>

      <section class="card overflow-hidden" :aria-busy="loading">
        <p v-if="loading" role="status" class="p-6 text-sm text-gray-600 dark:text-dark-300">{{ msg('loading') }}</p>
        <div v-else-if="loadError" class="flex items-center gap-3 p-6">
          <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ msg(loadError) }}</p>
          <button type="button" class="btn btn-secondary" @click="refresh">{{ msg('retry') }}</button>
        </div>
        <p v-else-if="!hasRows" class="p-6 text-sm text-gray-600 dark:text-dark-300">
          {{ msg(tab === 'accounts' ? 'emptyAccounts' : tab === 'groups' ? 'emptyGroups' : 'emptyEvents') }}
        </p>
        <div v-else class="overflow-x-auto">
          <table v-if="tab === 'accounts'" class="w-full whitespace-nowrap text-left text-sm">
            <thead :class="headClass">
              <tr>
                <th class="px-3 py-2">
                  <input type="checkbox" :checked="allSelected" :aria-label="msg('pagePick')" @change="toggleAll" />
                </th>
                <th v-for="name in accountColumns" :key="name" scope="col" class="px-3 py-2">{{ msg(name) }}</th>
              </tr>
            </thead>
            <tbody :class="bodyClass">
              <tr v-for="row in accounts" :key="row.account_id">
                <td class="px-3 py-3"><input
                  type="checkbox" :checked="selected.has(row.account_id)"
                  :aria-label="`${msg('accountPick')} #${row.account_id}`" @change="toggleOne(row.account_id)"
                /></td>
                <th scope="row" class="px-3 py-3 font-medium">
                  <span>#{{ row.account_id }}</span>
                  <span class="block text-xs text-gray-500 dark:text-dark-300">{{ row.platform === 'other' ? msg('otherPlatform') : platformDisplayName(row.platform) }}</span>
                </th>
                <td class="px-3 py-3">{{ row.group_ids.map(id => `#${id}`).join(', ') || '—' }}</td>
                <td class="px-3 py-3">
                  <span class="rounded-full px-2 py-1 text-xs font-medium" :class="stateTone[row.state]">{{ msg(row.state) }}</span>
                  <span class="mt-1 block text-xs text-gray-500 dark:text-dark-300">{{ msg(row.reason) }}</span>
                </td>
                <td class="px-3 py-3">
                  {{ msg(row.effective_policy.mode) }}
                  <span v-if="row.effective_policy.mode === 'on'" class="block text-xs text-gray-500 dark:text-dark-300">
                    {{ interval(row.effective_policy.interval_minutes) }}
                    <template v-if="row.effective_policy.source_group_id"> · {{ msg('group') }} #{{ row.effective_policy.source_group_id }}</template>
                  </span>
                </td>
                <td class="px-3 py-3 tabular-nums">
                  {{ date(row.observed_at) }}
                  <span v-if="row.next_check_at" class="block text-xs text-gray-500 dark:text-dark-300">{{ msg('next') }} · {{ date(row.next_check_at) }}</span>
                </td>
                <td class="px-3 py-3 tabular-nums">{{ date(row.configured_expires_at) }}</td>
                <td class="px-3 py-3">
                  {{ msg(row.schedulable ? 'on' : 'off') }}
                  <span v-if="row.pause_possible" class="block text-xs text-gray-500 dark:text-dark-300">{{ msg('possiblePause') }}</span>
                  <span v-if="row.last_action_result === 'unconfirmed'" class="block text-xs text-amber-700 dark:text-amber-300">{{ msg('unconfirmedResult') }}</span>
                </td>
                <td class="px-3 py-3">
                  <div class="flex flex-wrap gap-1">
                    <button type="button" class="btn btn-secondary px-2 py-1 text-xs" :disabled="pending" @click="openPolicy([target(row)])">{{ msg('edit') }}</button>
                    <button type="button" class="btn btn-secondary px-2 py-1 text-xs" :disabled="pending" @click="check(row.account_id)">{{ msg('check') }}</button>
                    <button type="button" class="btn btn-secondary px-2 py-1 text-xs" @click="history('account', row.account_id)">{{ msg('history') }}</button>
                    <button
                      v-if="row.pause_possible && (row.last_action_kind !== 'restore' || row.last_action_result !== 'unconfirmed')"
                      type="button" class="btn btn-secondary px-2 py-1 text-xs" :disabled="pending"
                      @click="restoreID = row.account_id"
                    >{{ msg('restore') }}</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
          <table v-else-if="tab === 'groups'" class="w-full whitespace-nowrap text-left text-sm">
            <thead :class="headClass">
              <tr>
                <th class="w-10 px-3 py-2"><input type="checkbox" :checked="allSelected" :aria-label="msg('pagePick')" @change="toggleAll" /></th>
                <th v-for="name in groupColumns" :key="name" scope="col" class="px-3 py-2">{{ msg(name) }}</th>
              </tr>
            </thead>
            <tbody :class="bodyClass">
              <tr v-for="row in groups" :key="row.group_id">
                <td class="px-3 py-3"><input
                  type="checkbox" :checked="selected.has(row.group_id)" :aria-label="`${msg('groupPick')} #${row.group_id}`" @change="toggleOne(row.group_id)"
                /></td>
                <th scope="row" class="px-3 py-3 font-medium">#{{ row.group_id }}</th>
                <td class="px-3 py-3">{{ msg(row.policy.mode) }}</td>
                <td class="px-3 py-3">{{ row.policy.mode === 'on' ? interval(row.policy.interval_minutes) : '—' }}</td>
                <td class="px-3 py-3">{{ msg(row.policy.pause_on_invalid ? 'on' : 'off') }}</td>
                <td class="px-3 py-3">
                  <button type="button" class="btn btn-secondary mr-1 px-2 py-1 text-xs" :disabled="pending" @click="openPolicy([target(row)])">{{ msg('edit') }}</button>
                  <button type="button" class="btn btn-secondary px-2 py-1 text-xs" @click="history('group', row.group_id)">{{ msg('history') }}</button>
                </td>
              </tr>
            </tbody>
          </table>
          <table v-else class="w-full whitespace-nowrap text-left text-sm">
            <thead :class="headClass">
              <tr><th v-for="name in auditColumns" :key="name" scope="col" class="px-3 py-2">{{ msg(name) }}</th></tr>
            </thead>
            <tbody :class="bodyClass">
              <tr v-for="row in events" :key="row.id">
                <td class="px-3 py-3 tabular-nums">{{ date(row.created_at) }}</td>
                <td class="px-3 py-3">{{ msg(row.account_id ? 'account' : 'group') }} #{{ row.account_id ?? row.group_id }}</td>
                <td class="px-3 py-3">{{ row.actor_id ? `#${row.actor_id}` : msg('system') }}</td>
                <td class="px-3 py-3">{{ eventTitle(row.kind) }}</td>
                <td class="px-3 py-3">
                  <span v-if="row.state">
                    <template v-if="row.previous_state && row.previous_state !== row.state">{{ msg(row.previous_state) }} → </template>{{ msg(row.state) }}
                  </span>
                  <span v-if="row.reason" class="block text-xs text-gray-500 dark:text-dark-300">{{ msg(row.reason) }}</span>
                  <span v-if="row.result">{{ msg(row.result === 'unconfirmed' ? 'unconfirmedResult' : row.result) }}</span>
                  <span v-if="row.policy_mode">
                    {{ msg(row.policy_mode) }}
                    <template v-if="row.policy_mode === 'on' && row.interval_minutes">
                      · {{ interval(row.interval_minutes) }}
                      <template v-if="row.pause_on_invalid"> · {{ msg('pause') }}</template>
                    </template>
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination
          v-if="!loadError && total > 0" class="px-3 py-2" :total="total" :page="page"
          :page-size="pageSize" :page-size-options="[10, 20, 50, 100]" :show-page-size-selector="false"
          @update:page="changePage"
        />
      </section>
    </div>
  </AppLayout>

  <BaseDialog
    :show="policy !== null" :title="msg('policy')" width="narrow"
    :close-button-disabled="pending" @close="dismissPolicy"
  >
    <form v-if="policy" id="health-policy-form" class="space-y-3" @submit.prevent="savePolicy">
      <p class="break-words text-sm text-gray-600 dark:text-dark-300">
        {{ msg(policy.scope) }} {{ policy.targets.map(item => `#${item.id}`).join(', ') }}
      </p>
      <label class="block space-y-1 text-sm">
        <span>{{ msg('policy') }}</span>
        <select v-model="policy.mode" class="input w-full" :disabled="pending" :aria-label="msg('policy')">
          <option v-if="policy.scope === 'account'" value="inherit">{{ msg('inherit') }}</option>
          <option value="on">{{ msg('on') }}</option>
          <option value="off">{{ msg('off') }}</option>
        </select>
      </label>
      <p class="text-xs text-gray-500 dark:text-dark-300">{{ msg('inheritanceHint') }}</p>
      <template v-if="policy.mode === 'on'">
        <label class="block space-y-1 text-sm">
          <span>{{ msg('every') }}</span>
          <input v-model.number="policy.interval_minutes" type="number" required min="1" max="10080" step="1" class="input w-full" :disabled="pending" :aria-label="msg('every')" />
        </label>
        <label class="flex items-start gap-2 text-sm">
          <input v-model="policy.pause_on_invalid" type="checkbox" class="mt-1" :disabled="pending" />
          <span>{{ msg('pause') }}<span class="block text-xs text-gray-500 dark:text-dark-300">{{ msg('pauseHint') }}</span></span>
        </label>
      </template>
      <p v-if="policyError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ msg(policyError) }}</p>
    </form>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="pending" @click="dismissPolicy">{{ msg('cancel') }}</button>
        <button type="submit" form="health-policy-form" class="btn btn-primary" :disabled="pending || !policy">{{ msg('save') }}</button>
      </div>
    </template>
  </BaseDialog>

  <ConfirmDialog
    :show="restoreID !== null" :title="msg('restore')" :message="msg('restoreHint')"
    :confirm-text="msg('restore')" :cancel-text="msg('cancel')"
    @confirm="restore" @cancel="restoreID = null"
  />
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { CONCRETE_PLATFORM_OPTIONS as platformOptions } from '@/constants/platforms'
import { platformDisplayName } from '@/constants/platformCatalog'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { isStepUpBlocked, isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import {
  healthAPI, type HealthAccount, type HealthEvent, type HealthGroup, type HealthPolicyInput,
  type HealthQuery, type HealthScope, type HealthState, type HealthTarget,
} from './api'
import { healthLabel, type HealthLabel } from './messages'

const tabs = ['accounts', 'groups', 'audit'] as const
type Tab = typeof tabs[number]
const states: HealthState[] = ['healthy', 'expired', 'missing', 'manual', 'transient', 'unknown']
const accountColumns = ['account', 'groups', 'state', 'policy', 'observed', 'expiry', 'scheduling', 'actions']
const groupColumns = ['group', 'policy', 'every', 'pause', 'actions']
const auditColumns = ['time', 'target', 'actor', 'event', 'detail']
const headClass = 'bg-gray-50 text-gray-700 dark:bg-dark-800 dark:text-dark-200'
const bodyClass = 'divide-y divide-gray-100 text-gray-900 dark:divide-dark-700 dark:text-dark-100'
const stateTone: Record<HealthState, string> = {
  healthy: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300',
  expired: 'bg-red-50 text-red-700 dark:bg-red-500/15 dark:text-red-300',
  missing: 'bg-red-50 text-red-700 dark:bg-red-500/15 dark:text-red-300',
  manual: 'bg-amber-50 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300',
  transient: 'bg-amber-50 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300',
  unknown: 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-dark-200',
}

const { locale } = useI18n()
const stepUp = useStepUp()
const msg = (key: string) => healthLabel(locale.value, key)
const date = (value: string | null) => value ? new Date(value).toLocaleString(locale.value) : '—'
const interval = (minutes: number) => locale.value.startsWith('zh') ? `${minutes} 分钟` : `${minutes} min`
const eventTitle = (kind: string) => msg(kind === 'pause' ? 'pauseEvent' : kind === 'restore' ? 'restoreEvent' : kind)

const tab = ref<Tab>('accounts')
const page = ref(1)
const pageSize = Math.min(getPersistedPageSize(), 100)
const total = ref(0)
const accounts = ref<HealthAccount[]>([])
const groups = ref<HealthGroup[]>([])
const events = ref<HealthEvent[]>([])
const draft = reactive({ account: '', group: '', platform: '', state: '' as HealthState | '' })
const applied = ref<Omit<HealthQuery, 'page' | 'page_size'>>({})
const selected = ref(new Set<number>())
const loading = ref(true)
const pending = ref(false)
const loadError = ref<HealthLabel>()
const filterError = ref<HealthLabel>()
const actionError = ref<HealthLabel>()
const notice = ref<{ label: HealthLabel; detail?: string }>()
const policy = ref<HealthPolicyInput | null>(null)
const policyError = ref<HealthLabel>()
const restoreID = ref<number | null>(null)
let request: AbortController | undefined

const shown = computed(() => tab.value === 'accounts' ? accounts.value : groups.value)
const hasRows = computed(() => tab.value === 'audit' ? !!events.value.length : !!shown.value.length)
const target = (row: HealthAccount | HealthGroup) => ({
  id: 'account_id' in row ? row.account_id : row.group_id,
  revision: row.policy.revision,
})
const pageTargets = computed(() => shown.value.map(row => target(row)))
const selectedTargets = computed(() => pageTargets.value.filter(item => selected.value.has(item.id)))
const allSelected = computed(() => pageTargets.value.length > 0 && selectedTargets.value.length === pageTargets.value.length)

onMounted(refresh)
onBeforeUnmount(() => {
  request?.abort()
  stepUp.onCancel()
})

function errorLabel(error: unknown, fallback: HealthLabel): HealthLabel {
  const data = (error ?? {}) as { reason?: string; status?: number }
  if (isStepUpBlocked(error) || data.status === 401 || data.status === 403) return 'accessDenied'
  switch (data.reason) {
    case 'HEALTH_INVALID_INPUT': return 'badInput'
    case 'HEALTH_REVISION_CONFLICT': return 'conflict'
    case 'HEALTH_TARGET_NOT_FOUND': return 'targetMissing'
    case 'HEALTH_RESTORE_BLOCKED': return 'restoreBlocked'
    case 'HEALTH_ACTION_UNCONFIRMED': return 'unconfirmed'
    default: return fallback
  }
}

async function refresh() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  loading.value = true
  loadError.value = undefined
  selected.value.clear()
  const query = { ...applied.value, page: page.value, page_size: pageSize }
  const currentTab = tab.value
  try {
    if (currentTab === 'accounts') {
      const result = await healthAPI.accounts(query, controller.signal)
      if (controller.signal.aborted) return
      accounts.value = result.items
      total.value = result.total
    } else if (currentTab === 'groups') {
      const result = await healthAPI.groups(query, controller.signal)
      if (controller.signal.aborted) return
      groups.value = result.items
      total.value = result.total
    } else {
      const result = await healthAPI.events(query, controller.signal)
      if (controller.signal.aborted) return
      events.value = result.items
      total.value = result.total
    }
    const lastPage = Math.max(1, Math.ceil(total.value / pageSize))
    if (page.value > lastPage) {
      page.value = lastPage
      await refresh()
    }
  } catch (error) {
    if (!controller.signal.aborted) loadError.value = errorLabel(error, 'loadError')
  } finally {
    if (!controller.signal.aborted) {
      loading.value = false
      request = undefined
    }
  }
}

function changePage(value: number) {
  if (page.value === value) return
  page.value = value
  void refresh()
}

function positiveID(value: string) {
  if (!value) return undefined
  return /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : NaN
}

function applyFilters() {
  const account_id = tab.value === 'groups' ? undefined : positiveID(draft.account)
  const group_id = positiveID(draft.group)
  if (Number.isNaN(account_id) || Number.isNaN(group_id) || (tab.value === 'audit' && account_id && group_id)) {
    filterError.value = 'invalidIDs'
    return
  }
  filterError.value = undefined
  const state = tab.value === 'accounts' ? draft.state || undefined : undefined
  const platform = tab.value === 'accounts' ? draft.platform || undefined : undefined
  applied.value = { account_id, group_id, state, platform }
  page.value = 1
  void refresh()
}

function clearFilters() {
  Object.assign(draft, { account: '', group: '', platform: '', state: '' })
  applyFilters()
}

function switchTab(value: Tab) {
  if (tab.value === value) return
  tab.value = value
  actionError.value = undefined
  notice.value = undefined
  clearFilters()
}

function history(scope: HealthScope, id: number) {
  tab.value = 'audit'
  Object.assign(draft, { account: scope === 'account' ? String(id) : '', group: scope === 'group' ? String(id) : '', platform: '', state: '' })
  applyFilters()
}

function toggleOne(id: number) {
  if (selected.value.has(id)) selected.value.delete(id)
  else selected.value.add(id)
}

function toggleAll() {
  if (allSelected.value) selected.value.clear()
  else selected.value = new Set(pageTargets.value.map(item => item.id))
}

function openPolicy(targets: HealthTarget[]) {
  if (!targets.length) return
  const scope = tab.value === 'accounts' ? 'account' : 'group'
  const previous = targets.length === 1 ? shown.value.find(row => target(row).id === targets[0].id)?.policy : undefined
  policy.value = {
    scope, targets,
    mode: previous?.mode ?? (scope === 'account' ? 'inherit' : 'off'),
    interval_minutes: previous?.interval_minutes ?? 60,
    pause_on_invalid: previous?.pause_on_invalid ?? false,
  }
  policyError.value = undefined
}

function dismissPolicy() {
  if (!pending.value) policy.value = null
}

async function savePolicy() {
  const current = policy.value
  if (!current || pending.value) return
  const minutes = current.interval_minutes
  if (current.mode === 'on' && (!Number.isInteger(minutes) || minutes < 1 || minutes > 10080)) {
    policyError.value = 'badInput'
    return
  }
  const input = {
    ...current,
    interval_minutes: current.mode === 'on' ? minutes : 60,
    pause_on_invalid: current.mode === 'on' && current.pause_on_invalid,
  }
  policyError.value = undefined
  notice.value = undefined
  pending.value = true
  try {
    const result = await stepUp.run(() => healthAPI.save(input))
    policy.value = null
    notice.value = { label: 'saved', detail: String(result.changed) }
    await refresh()
  } catch (error) {
    if (!isStepUpCancelled(error)) policyError.value = errorLabel(error, 'actionError')
  } finally {
    pending.value = false
  }
}

async function inspect(id: number, kind: 'check' | 'restore') {
  if (pending.value) return
  pending.value = true
  notice.value = undefined
  actionError.value = undefined
  try {
    const result = await stepUp.run(() => healthAPI[kind](id))
    if (kind === 'check') notice.value = { label: 'checked', detail: msg(result.state) }
    else if (result.scheduling_result === 'applied') notice.value = { label: 'restored' }
    else notice.value = { label: 'notRestored' }
    await refresh()
  } catch (error) {
    if (!isStepUpCancelled(error)) {
      actionError.value = errorLabel(error, 'actionError')
      if (actionError.value === 'unconfirmed') await refresh()
    }
  } finally {
    pending.value = false
  }
}

const check = (id: number) => inspect(id, 'check')

async function restore() {
  const id = restoreID.value
  restoreID.value = null
  if (id) await inspect(id, 'restore')
}
</script>
