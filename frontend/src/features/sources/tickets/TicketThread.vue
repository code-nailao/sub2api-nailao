<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { statuses, ticketsAPI, type TicketChange, type TicketDetail, type TicketStatus } from '@/api/tickets'
import EmptyState from '@/components/common/EmptyState.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { formatDateTimeToMinute } from '@/utils/format'
import { useTicketText } from './ticketText'

const props = defineProps<{ admin: boolean; id: number }>()
const api = ticketsAPI(props.admin)
const app = useAppStore()
const auth = useAuthStore()
const { text, locale, statusLabel } = useTicketText()
const ticket = ref<TicketDetail>()
const failed = ref(false)
const busy = ref(false)
const internal = ref(false)
const drafts = reactive({ reply: '', note: '' })
const mode = computed(() => internal.value ? 'note' : 'reply')
const after = ref<'waiting' | 'active' | 'resolved'>('waiting')
const closed = computed(() => ticket.value?.status === 'closed')
const replies = computed(() => ticket.value?.messages.filter(message => !message.internal) ?? [])
const notes = computed(() => props.admin ? ticket.value?.messages.filter(message => message.internal) ?? [] : [])
const messages = computed(() => internal.value ? notes.value : replies.value)
const assignee = computed(() => {
  const id = ticket.value?.assignee_id
  if (!id) return text.value.scopes.unassigned
  if (!props.admin) return text.value.staff
  return id === auth.user?.id ? text.value.me : '#' + id
})
const controller = new AbortController()
const { signal } = controller
onBeforeUnmount(() => controller.abort())

async function load() {
  if (signal.aborted) return
  failed.value = false
  try {
    const detail = await api.detail(props.id, signal)
    if (signal.aborted) return
    ticket.value = detail
    if (detail.unread) {
      try {
        await api.markRead(props.id)
      } catch {
        if (!signal.aborted) app.showWarning(text.value.readError)
      }
    }
  } catch {
    if (!signal.aborted) failed.value = true
  }
}

async function mutate(save: () => Promise<void>) {
  if (busy.value || failed.value || !ticket.value) return
  busy.value = true
  try {
    await save()
    await load()
  } catch {
    if (!signal.aborted) app.showError(text.value.savingFailed)
  } finally {
    busy.value = false
  }
}

function change(patch: TicketChange) {
  return mutate(() => api.update(props.id, patch))
}

function changeStatus(event: Event) {
  if (!ticket.value) return
  const select = event.target as HTMLSelectElement
  const status = select.value as TicketStatus
  select.value = ticket.value.status
  if (status !== ticket.value.status) void change({ status })
}

function send() {
  const draft = mode.value
  const note = draft === 'note'
  const body = drafts[draft].trim()
  if (!body || (note ? !props.admin : closed.value)) return
  const status = after.value
  return mutate(async () => {
    await api.message(props.id, body, note)
    drafts[draft] = ''
    // A public staff reply already sets "waiting". Never replay a saved reply if the follow-up fails.
    if (props.admin && !note && status !== 'waiting') {
      try {
        await api.update(props.id, { status })
      } catch {
        if (!signal.aborted) app.showWarning(text.value.partial)
        return
      }
    }
    if (!signal.aborted) app.showSuccess(note ? text.value.noted : text.value.sent)
  })
}

void load()
</script>

<template>
  <EmptyState v-if="failed" :title="text.loadFailed" :action-text="text.retry" :action-icon="false" @action="load" />
  <template v-else-if="ticket">
    <div class="ticket-heading">
      <h1>{{ ticket.title }}</h1>
      <button
        class="btn btn-secondary" :disabled="busy"
        @click="change({ status: closed ? (ticket.assignee_id ? 'active' : 'open') : 'closed' })"
      >
        <Icon :name="closed ? 'refresh' : 'checkCircle'" size="sm" />{{ closed ? text.reopen : text.close }}
      </button>
    </div>
    <div class="ticket-grid" :aria-busy="busy">
      <div class="min-w-0">
        <section class="ticket-thread card overflow-hidden" :class="{ 'ticket-private': internal }">
          <div class="ticket-tabs" role="group" :aria-label="text.conversation">
            <template v-if="admin">
              <button :aria-pressed="!internal" :disabled="busy" @click="internal = false">
                <Icon name="chat" size="sm" />{{ text.public }}<span>{{ replies.length }}</span>
              </button>
              <button :aria-pressed="internal" :disabled="busy" @click="internal = true">
                <Icon name="lock" size="sm" />{{ text.notes }}<span>{{ notes.length }}</span>
              </button>
            </template>
            <h2 v-else>{{ text.conversation }}<span>{{ replies.length }}</span></h2>
          </div>
          <div class="ticket-history">
            <article v-for="message in messages" :key="message.id">
              <span class="ticket-avatar" :class="{ 'ticket-staff': message.is_staff }">
                <Icon :name="internal ? 'lock' : message.is_staff ? 'chat' : 'user'" size="md" aria-hidden="true" />
              </span>
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px]">
                  <strong class="font-semibold">
                    {{ message.author_id === auth.user?.id ? text.me : message.is_staff ? text.staff : text.user }}
                  </strong>
                  <small v-if="admin && message.author_id !== auth.user?.id">#{{ message.author_id }}</small>
                  <time class="ml-auto" :datetime="message.created_at">{{ formatDateTimeToMinute(message.created_at, locale) }}</time>
                </div>
                <p class="mt-1 whitespace-pre-wrap leading-6 [overflow-wrap:anywhere]">{{ message.body }}</p>
              </div>
            </article>
            <p v-if="!messages.length" class="py-10 text-center text-muted">{{ internal ? text.noNotes : text.noMessages }}</p>
          </div>
          <form v-if="!closed || internal" class="ticket-compose" @submit.prevent="send">
            <textarea
              :key="mode" v-model="drafts[mode]" class="input" rows="3" maxlength="2000" required
              :disabled="busy" :aria-label="internal ? text.notes : text.reply"
              :placeholder="internal ? text.noteHint : admin ? text.publicHint : text.replyHint"
            />
            <div class="mt-3 flex flex-wrap items-center justify-between gap-2">
              <span v-if="internal" class="ticket-notice"><Icon name="lock" size="sm" />{{ text.private }}</span>
              <label v-else-if="admin" class="flex items-center gap-2 text-xs text-muted">
                {{ text.after }}
                <select v-model="after" name="after" class="input w-auto" :disabled="busy">
                  <option v-for="(label, status) in text.afterStatuses" :key="status" :value="status">{{ label }}</option>
                </select>
              </label>
              <small v-else>{{ drafts.reply.length }} / 2000</small>
              <button type="submit" class="btn btn-primary ml-auto" :disabled="busy || !drafts[mode].trim()">
                <Icon :name="internal ? 'lock' : 'arrowUp'" size="sm" />
                {{ internal ? text.saveNote : admin ? text.replyPublic : text.reply }}
              </button>
            </div>
          </form>
          <p v-else class="ticket-compose text-center text-muted">{{ text.closed }}</p>
        </section>
        <p class="ticket-notice mt-3"><Icon name="shield" size="sm" />{{ text.privacy }}</p>
      </div>

      <aside class="card ticket-properties">
        <h2>{{ text.properties }}</h2>
        <dl>
          <dt>{{ text.status }}</dt>
          <dd>
            <select
              v-if="admin && !closed" class="input" name="status" :value="ticket.status"
              :aria-label="text.status" :disabled="busy" @change="changeStatus"
            >
              <option v-for="item in statuses" :key="item" :value="item">{{ statusLabel(item, admin) }}</option>
            </select>
            <span v-else class="ticket-state" :data-status="ticket.status">{{ statusLabel(ticket.status, admin) }}</span>
          </dd>
          <dt>{{ text.owner }}</dt>
          <dd>
            <span>{{ assignee }}</span>
            <div v-if="admin && !closed" class="flex flex-wrap gap-x-3">
              <button v-if="auth.user && ticket.assignee_id !== auth.user.id" :disabled="busy" @click="change({ assignee_id: auth.user.id })">
                {{ text.assign }}
              </button>
              <button v-if="ticket.assignee_id" :disabled="busy" @click="change({ assignee_id: 0 })">{{ text.unassign }}</button>
            </div>
          </dd>
          <dt>{{ text.category }}</dt><dd>{{ text.categories[ticket.category] }}</dd>
          <template v-if="admin">
            <dt>{{ text.requester }}</dt><dd>#{{ ticket.user_id }}</dd>
          </template>
          <dt>{{ text.created }}</dt><dd>{{ formatDateTimeToMinute(ticket.created_at, locale) }}</dd>
          <dt>{{ text.updated }}</dt><dd>{{ formatDateTimeToMinute(ticket.updated_at, locale) }}</dd>
        </dl>
      </aside>
    </div>
  </template>
  <div v-else aria-busy="true">
    <div class="ticket-heading"><Skeleton width="50%" height="26px" /><Skeleton width="96px" height="36px" /></div>
    <div class="ticket-grid">
      <div class="card grid gap-6 p-5">
        <Skeleton width="35%" height="18px" />
        <Skeleton width="72%" height="18px" />
        <Skeleton height="14px" />
        <Skeleton width="64%" height="14px" />
        <Skeleton height="112px" />
        <Skeleton class="justify-self-end" width="96px" height="36px" />
      </div>
      <aside class="card grid gap-5 p-5">
        <Skeleton width="40%" height="18px" />
        <Skeleton v-for="n in 5" :key="n" height="16px" />
      </aside>
    </div>
  </div>
</template>
