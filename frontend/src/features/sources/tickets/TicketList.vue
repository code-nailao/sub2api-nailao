<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { scopes, statuses, ticketsAPI, type Ticket, type TicketPage, type TicketQuery, type TicketScope } from '@/api/tickets'
import EmptyState from '@/components/common/EmptyState.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { formatDateTimeToMinute } from '@/utils/format'
import TicketEmail from './TicketEmail.vue'
import TicketNew from './TicketNew.vue'
import { useTicketText } from './ticketText'
import { useSupportAccess } from '../console/useSupportAccess'

const props = defineProps<{ admin: boolean; base: string; newLink: boolean }>()
const emit = defineEmits<{ select: [ticket: Ticket]; created: [ticket: Ticket]; closeNew: [] }>()
const api = ticketsAPI(props.admin)
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const auth = useAuthStore()
const showRequesters = computed(() => props.admin && auth.isAdmin)
const { text, locale, statusLabel, categoryOptions, categoryLabel, quotaLabel } = useTicketText()
const initial: TicketQuery = { page: 1, page_size: 20, category: '', status: '', q: '', scope: 'all' }
const query = reactive({ ...initial })
const filterOptions = computed(() => [{ value: '', label: text.value.allCategories }, ...categoryOptions.value])
const selectedView = computed(() => query.status === 'closed' ? 'closed' : query.scope)
const statusOptions = computed(() => [
  { value: '', label: text.value.allStatuses },
  ...statuses.map(value => ({
    value, label: statusLabel(value, props.admin), disabled: value === 'closed' && query.scope !== 'all'
  }))
])
const search = ref('')
const result = ref<TicketPage>()
const loading = ref(false)
const failed = ref(false)
const reading = ref(false)
const canCreate = computed(() => !props.admin && mode.value === 'enabled')
const creating = ref(canCreate.value && props.newLink)
const denied = ref(false)
const quota = computed(() => canCreate.value && !denied.value ? result.value?.quota : undefined)
const atLimit = computed(() => {
  const current = quota.value
  return denied.value || (!!current && current.limit > 0 && current.used >= current.limit)
})
const filtered = computed(() => query.category || query.status || query.q || query.scope !== 'all')
const unread = computed(() => result.value?.items.filter(item => item.unread) ?? [])
let request: AbortController | undefined
let active = false
let resetTimer: ReturnType<typeof setTimeout> | undefined

function scheduleReset() {
  clearTimeout(resetTimer)
  if (!active || !quota.value) return
  const delay = Date.parse(quota.value.resets_at) - Date.now()
  if (delay > 0) resetTimer = setTimeout(refreshQuota, Math.min(delay, 86_400_000))
}

function refreshQuota() {
  void load(true)
}

function limitReached() {
  denied.value = true
  refreshQuota()
}

function closeNew() {
  creating.value = false
  if (props.newLink) emit('closeNew')
}

function selectScope(scope: TicketScope | 'closed') {
  if (scope === 'closed') {
    query.scope = 'all'
    query.status = 'closed'
    return
  }
  query.scope = scope
  if (query.status === 'closed') query.status = ''
}

function searchTickets(value: string) {
  if (value === search.value) query.q = value.trim()
}

function reset() {
  search.value = ''
  Object.assign(query, initial)
}

async function load(keepPage = false) {
  if (!active) return
  request?.abort()
  request = new AbortController()
  const { signal } = request
  loading.value = true
  failed.value = false
  try {
    const page = await api.list({ ...query }, signal)
    if (signal.aborted) return
    const last = Math.max(1, Math.ceil(page.total / query.page_size))
    if (query.page > last) query.page = last
    else {
      result.value = page
      if (page.quota) denied.value = false
    }
  } catch (error) {
    if (signal.aborted || handleAccessError(error)) return
    if (keepPage && result.value) app.showWarning(text.value.quotaUnavailable)
    else failed.value = true
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function markPage() {
  if (mode.value === 'disabled' || reading.value || loading.value || failed.value || !unread.value.length) return
  reading.value = true
  const results = await Promise.allSettled(unread.value.map(item => api.markRead(item.id)))
  reading.value = false
  if (!active) return
  if (results.some(result => result.status === 'rejected' && handleAccessError(result.reason))) return
  if (results.some(result => result.status === 'rejected')) app.showWarning(text.value.readFailed)
  await load()
}

watch(() => [query.status, query.category, query.scope, query.q], () => { query.page = 1 }, { flush: 'sync' })
watch(query, () => load())
watch(quota, scheduleReset)
watch(() => props.newLink, value => { creating.value = canCreate.value && value })
watch(canCreate, allowed => {
  if (!allowed) creating.value = false
})
onActivated(() => {
  active = true
  creating.value = canCreate.value && props.newLink
  void load()
})
function leave() {
  active = false
  creating.value = false
  clearTimeout(resetTimer)
  request?.abort()
}
onDeactivated(leave)
onBeforeUnmount(leave)
</script>

<template>
  <section :class="{ 'ticket-inbox': admin, 'ticket-with-requesters': showRequesters }">
    <div class="ticket-heading">
      <h1>{{ admin ? text.inbox : text.mine }}</h1>
      <div class="flex shrink-0 items-center gap-2">
        <button
          type="button" class="btn btn-ghost" :disabled="reading || loading || failed || !unread.length"
          :aria-label="text.readPage" :title="text.readPage" @click="markPage"
        >
          <Icon name="checkCircle" size="md" /><span class="ticket-read-label">{{ text.readPage }}</span>
        </button>
        <button v-if="canCreate" type="button" class="btn btn-primary" aria-haspopup="dialog" @click="creating = true">
          <Icon name="plus" size="sm" />{{ text.create }}
        </button>
      </div>
    </div>
    <div v-if="canCreate" class="ticket-quota" aria-live="polite">
      <span v-if="quota" class="tabular-nums" :title="quota.limit ? text.quotaReset : undefined">{{ quotaLabel(quota) }}</span>
      <span v-if="atLimit">{{ text.limitHint }}</span>
    </div>
    <p v-else-if="!admin" class="ticket-quota" role="status">{{ text.paused }}</p>
    <div class="ticket-tabs" role="group" :aria-label="text.views">
      <template v-if="admin">
        <button v-for="scope in scopes" :key="scope" :aria-pressed="selectedView === scope" @click="selectScope(scope)">
          {{ text.scopes[scope] }}
        </button>
        <button :aria-pressed="selectedView === 'closed'" @click="selectScope('closed')">
          {{ text.statuses.closed }}
        </button>
      </template>
      <template v-else>
        <button
          v-for="(label, scope) in text.userViews" :key="scope"
          :aria-pressed="selectedView === scope" @click="selectScope(scope)"
        >
          {{ label }}<span class="ticket-count tabular-nums">{{ result?.counts?.[scope] }}</span>
        </button>
      </template>
    </div>
    <div class="ticket-filters">
      <SearchInput v-model="search" class="ticket-search" :placeholder="showRequesters ? text.inboxSearch : text.search" @search="searchTickets" />
      <Select
        v-model="query.category" class="ticket-filter" :aria-label="text.category"
        :options="filterOptions" :searchable="false"
      />
      <Select
        v-if="admin" v-model="query.status" class="ticket-filter" :aria-label="text.status"
        :options="statusOptions" :searchable="false"
      />
      <button class="btn btn-secondary btn-icon" :aria-label="text.refresh" :title="text.refresh" :disabled="loading" @click="load()">
        <Icon name="refresh" size="md" />
      </button>
    </div>

    <div class="card ticket-list-panel overflow-hidden" :aria-busy="loading">
      <div class="ticket-row ticket-cols" aria-hidden="true">
        <span>{{ text.id }}</span><span>{{ text.subject }}</span>
        <span v-if="showRequesters">{{ text.requester }}</span>
        <span class="ticket-kind">{{ text.category }}</span>
        <span>{{ text.status }}</span><span v-if="admin" class="ticket-owner">{{ text.owner }}</span>
        <span class="text-right">{{ text.updated }}</span><span />
      </div>
      <EmptyState v-if="failed" :title="text.loadFailed" :action-icon="false" :action-text="text.retry" @action="load()" />
      <p v-else-if="!result" class="console-placeholder ticket-loading" role="status">{{ text.loading }}</p>
      <EmptyState
        v-else-if="!result.items.length" :title="filtered ? text.noMatch : text.empty"
        :action-text="filtered ? text.reset : undefined" :action-icon="false" @action="reset"
      />
      <template v-else>
        <div
          v-for="item in result.items" :key="item.id"
          class="ticket-row ticket-record" :class="{ 'ticket-unread': item.unread }"
        >
          <span class="ticket-number">
            <span v-if="item.unread" class="sr-only">{{ text.unread }}</span>
            <span class="ticket-id truncate">#{{ item.id }}</span>
            <span class="ticket-mobile-kind truncate">{{ categoryLabel(item.category) }}</span>
          </span>
          <RouterLink
            :to="base + '/' + item.id" class="ticket-entry ticket-subject truncate"
            :title="item.title" :aria-label="`#${item.id} ${item.title}`" @click="emit('select', item)"
          >{{ item.title }}</RouterLink>
          <div v-if="showRequesters" class="ticket-requester-cell">
            <template v-if="item.requester">
              <RouterLink
                :to="{ path: '/admin/users', query: { user_id: String(item.user_id) } }"
                class="requester-name" target="_blank" rel="noopener noreferrer"
                :title="text.openUser"
              >
                <bdi class="truncate">{{ item.requester.username?.trim() || text.noUsername }}</bdi>
                <small class="font-mono">#{{ item.user_id }}</small>
              </RouterLink>
              <TicketEmail v-if="item.requester.email" :key="item.requester.email" :email="item.requester.email" />
            </template>
            <small v-else class="font-mono">#{{ item.user_id }}</small>
          </div>
          <span class="ticket-kind truncate">{{ categoryLabel(item.category) }}</span>
          <span class="ticket-state" :data-status="item.status">{{ statusLabel(item.status, admin) }}</span>
          <span v-if="admin" class="ticket-owner truncate">
            {{ !item.assignee_id ? text.scopes.unassigned : item.assignee_id === auth.user?.id ? text.me : '#' + item.assignee_id }}
          </span>
          <time class="ticket-time" :datetime="item.updated_at">{{ formatDateTimeToMinute(item.updated_at, locale) }}</time>
          <Icon name="chevronRight" class="ticket-chevron" size="sm" />
        </div>
        <Pagination
          :page="query.page" :total="result.total" :page-size="query.page_size" :show-page-size-selector="false"
          @update:page="query.page = $event"
        />
      </template>
    </div>
    <TicketNew
      v-if="canCreate" :show="creating" :quota="quota" :at-limit="atLimit" :refreshing="loading"
      @close="closeNew" @created="emit('created', $event)" @refresh="refreshQuota" @limit="limitReached"
    />
  </section>
</template>
