<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { categories, scopes, statuses, ticketsAPI, type TicketPage, type TicketQuery, type TicketScope } from '@/api/tickets'
import EmptyState from '@/components/common/EmptyState.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { formatDateTimeToMinute } from '@/utils/format'
import { useTicketText } from './ticketText'

const props = defineProps<{ admin: boolean; base: string }>()
const api = ticketsAPI(props.admin)
const app = useAppStore()
const auth = useAuthStore()
const { text, locale, statusLabel } = useTicketText()
const initial: TicketQuery = { page: 1, page_size: 20, category: '', status: '', q: '', scope: 'all' }
const query = reactive({ ...initial })
const search = ref('')
const result = ref<TicketPage>()
const loading = ref(false)
const failed = ref(false)
const reading = ref(false)
const filtered = computed(() => query.category || query.status || query.q || query.scope !== 'all')
const unread = computed(() => result.value?.items.filter(item => item.unread) ?? [])
let request: AbortController | undefined
let active = false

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

async function load() {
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
    else result.value = page
  } catch {
    if (!signal.aborted) failed.value = true
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function markPage() {
  if (reading.value || loading.value || failed.value || !unread.value.length) return
  reading.value = true
  const results = await Promise.allSettled(unread.value.map(item => api.markRead(item.id)))
  reading.value = false
  if (!active) return
  if (results.some(result => result.status === 'rejected')) app.showWarning(text.value.readFailed)
  await load()
}

watch(() => [query.status, query.category, query.scope, query.q], () => { query.page = 1 }, { flush: 'sync' })
watch(query, load)
onActivated(() => {
  active = true
  void load()
})
function leave() {
  active = false
  request?.abort()
}
onDeactivated(leave)
onBeforeUnmount(leave)
</script>

<template>
  <section :class="{ 'ticket-inbox': admin }">
    <div class="ticket-heading">
      <h1>{{ admin ? text.inbox : text.mine }}</h1>
      <div class="flex shrink-0 items-center gap-2">
        <button
          type="button" class="btn btn-ghost" :disabled="reading || loading || failed || !unread.length"
          :aria-label="text.readPage" :title="text.readPage" @click="markPage"
        >
          <Icon name="checkCircle" size="md" /><span class="ticket-read-label">{{ text.readPage }}</span>
        </button>
        <RouterLink v-if="!admin" class="btn btn-primary" to="/tickets/new">
          <Icon name="plus" size="sm" />{{ text.create }}
        </RouterLink>
      </div>
    </div>
    <div class="ticket-tabs" role="group" :aria-label="text.views">
      <template v-if="admin">
        <button v-for="scope in scopes" :key="scope"
          :aria-pressed="query.scope === scope && query.status !== 'closed'" @click="selectScope(scope)"
        >
          {{ text.scopes[scope] }}
        </button>
        <button :aria-pressed="query.status === 'closed'" @click="selectScope('closed')">
          {{ text.statuses.closed }}
        </button>
      </template>
      <template v-else>
        <button :aria-pressed="!query.status" @click="query.status = ''">{{ text.all }}</button>
        <button v-for="status in statuses" :key="status" :aria-pressed="query.status === status" @click="query.status = status">
          {{ text.statuses[status] }}
        </button>
      </template>
    </div>
    <div class="ticket-filters">
      <SearchInput v-model="search" :placeholder="text.search" @search="searchTickets" />
      <select v-model="query.category" class="input" name="category" :aria-label="text.category">
        <option value="">{{ text.allCategories }}</option>
        <option v-for="item in categories" :key="item" :value="item">{{ text.categories[item] }}</option>
      </select>
      <select v-if="admin" v-model="query.status" class="input" name="status" :aria-label="text.status">
        <option value="">{{ text.allStatuses }}</option>
        <option v-for="item in statuses" :key="item" :value="item" :disabled="item === 'closed' && query.scope !== 'all'">
          {{ statusLabel(item, admin) }}
        </option>
      </select>
      <button class="btn btn-secondary btn-icon" :aria-label="text.refresh" :title="text.refresh" :disabled="loading" @click="load">
        <Icon name="refresh" size="md" />
      </button>
    </div>

    <div class="card overflow-hidden" :aria-busy="loading">
      <div class="ticket-row ticket-cols" aria-hidden="true">
        <span>{{ text.id }}</span><span>{{ text.subject }}</span><span class="ticket-kind">{{ text.category }}</span>
        <span>{{ text.status }}</span><span v-if="admin" class="ticket-owner">{{ text.owner }}</span>
        <span class="text-right">{{ text.updated }}</span><span />
      </div>
      <EmptyState v-if="failed" :title="text.loadFailed" :action-icon="false" :action-text="text.retry" @action="load" />
      <template v-else-if="!result">
        <div v-for="n in 6" :key="n" class="ticket-row ticket-entry" aria-hidden="true">
          <Skeleton height="12px" width="75%" class="ticket-number" />
          <Skeleton height="14px" width="70%" class="ticket-subject" />
          <Skeleton height="12px" class="ticket-kind" />
          <Skeleton height="12px" width="65%" class="ticket-state" />
          <Skeleton v-if="admin" height="12px" class="ticket-owner" />
          <Skeleton height="12px" class="ticket-time" />
        </div>
      </template>
      <EmptyState
        v-else-if="!result.items.length" :title="filtered ? text.noMatch : text.empty"
        :action-text="filtered ? text.reset : undefined" :action-icon="false" @action="reset"
      />
      <template v-else>
        <RouterLink
          v-for="item in result.items" :key="item.id" :to="base + '/' + item.id"
          class="ticket-row ticket-entry" :class="{ 'ticket-unread': item.unread }"
        >
          <span class="ticket-number">
            <span v-if="item.unread" class="sr-only">{{ text.unread }}</span>
            <span class="ticket-id truncate">#{{ item.id }}</span>
            <span class="ticket-mobile-kind truncate">{{ text.categories[item.category] }}</span>
          </span>
          <span class="ticket-subject truncate" :title="item.title">{{ item.title }}</span>
          <span class="ticket-kind truncate">{{ text.categories[item.category] }}</span>
          <span class="ticket-state" :data-status="item.status">{{ statusLabel(item.status, admin) }}</span>
          <span v-if="admin" class="ticket-owner truncate">
            {{ !item.assignee_id ? text.scopes.unassigned : item.assignee_id === auth.user?.id ? text.me : '#' + item.assignee_id }}
          </span>
          <time class="ticket-time" :datetime="item.updated_at">{{ formatDateTimeToMinute(item.updated_at, locale) }}</time>
          <Icon name="chevronRight" class="ticket-chevron" size="sm" />
        </RouterLink>
        <Pagination
          :page="query.page" :total="result.total" :page-size="query.page_size" :show-page-size-selector="false"
          @update:page="query.page = $event"
        />
      </template>
    </div>
  </section>
</template>
