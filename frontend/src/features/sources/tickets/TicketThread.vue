<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { statuses, ticketsAPI, type Ticket, type TicketChange, type TicketDetail } from '@/api/tickets'
import EmptyState from '@/components/common/EmptyState.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { formatDateTimeToMinute } from '@/utils/format'
import { useTicketText } from './ticketText'

const props = defineProps<{ admin: boolean; id: number; preview?: Ticket }>()
const api = ticketsAPI(props.admin)
const app = useAppStore()
const auth = useAuthStore()
const { text, locale, statusLabel, categoryLabel } = useTicketText()
const detail = ref<TicketDetail>()
const ticket = computed(() => detail.value ?? props.preview)
const failed = ref(false)
const saving = ref(false)
const busy = computed(() => !detail.value || saving.value)
const internal = ref(false)
const drafts = reactive({ reply: '', note: '' })
const mode = computed(() => internal.value ? 'note' : 'reply')
const after = ref<'waiting' | 'active' | 'resolved'>('waiting')
const afterOptions = computed(() => Object.entries(text.value.afterStatuses).map(([value, label]) => ({ value, label })))
const statusOptions = computed(() => statuses.map(value => ({ value, label: statusLabel(value, props.admin) })))
const closed = computed(() => ticket.value?.status === 'closed')
const replies = computed(() => detail.value?.messages.filter(message => !message.internal) ?? [])
const notes = computed(() => props.admin ? detail.value?.messages.filter(message => message.internal) ?? [] : [])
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
    const response = await api.detail(props.id, signal)
    if (signal.aborted) return
    detail.value = response
    if (response.unread) {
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
  saving.value = true
  try {
    await save()
    await load()
  } catch {
    if (!signal.aborted) app.showError(text.value.savingFailed)
  } finally {
    saving.value = false
  }
}

function change(patch: TicketChange) {
  return mutate(() => api.update(props.id, patch))
}

function changeStatus(value: unknown) {
  const status = statuses.find(item => item === value)
  if (ticket.value && status && status !== ticket.value.status) void change({ status })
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
  <template v-else>
    <div class="ticket-heading">
      <h1>{{ ticket?.title }}</h1>
      <button
        v-if="ticket" class="btn btn-secondary" :disabled="busy"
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
                <Icon name="chat" size="sm" />{{ text.public }}<span>{{ detail && replies.length }}</span>
              </button>
              <button :aria-pressed="internal" :disabled="busy" @click="internal = true">
                <Icon name="lock" size="sm" />{{ text.notes }}<span>{{ detail && notes.length }}</span>
              </button>
            </template>
            <h2 v-else>{{ text.conversation }}<span>{{ detail && replies.length }}</span></h2>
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
            <p v-if="!detail" class="console-placeholder ticket-loading" role="status">{{ text.loading }}</p>
            <p v-else-if="!messages.length" class="ticket-loading">{{ internal ? text.noNotes : text.noMessages }}</p>
          </div>
          <form v-if="ticket && (!closed || internal)" class="ticket-compose" @submit.prevent="send">
            <textarea
              :key="mode" v-model="drafts[mode]" class="input" rows="3" maxlength="2000" required
              :disabled="busy" :aria-label="internal ? text.notes : text.reply"
              :placeholder="internal ? text.noteHint : admin ? text.publicHint : text.replyHint"
            />
            <div class="mt-3 flex flex-wrap items-center justify-between gap-2">
              <span v-if="internal" class="ticket-notice"><Icon name="lock" size="sm" />{{ text.private }}</span>
              <div v-else-if="admin" class="flex min-w-0 items-center gap-2 text-xs text-muted">
                <label for="ticket-after" class="shrink-0">{{ text.after }}</label>
                <Select
                  id="ticket-after" v-model="after" class="w-36 min-w-0" :aria-label="text.after"
                  :options="afterOptions" :searchable="false" :disabled="busy"
                />
              </div>
              <small v-else>{{ drafts.reply.length }} / 2000</small>
              <button type="submit" class="btn btn-primary ml-auto" :disabled="busy || !drafts[mode].trim()">
                <Icon :name="internal ? 'lock' : 'arrowUp'" size="sm" />
                {{ internal ? text.saveNote : admin ? text.replyPublic : text.reply }}
              </button>
            </div>
          </form>
          <p v-else-if="closed" class="ticket-compose text-center text-muted">{{ text.closed }}</p>
        </section>
        <p class="ticket-notice mt-3"><Icon name="shield" size="sm" />{{ text.privacy }}</p>
      </div>

      <aside class="card ticket-properties">
        <h2>{{ text.properties }}</h2>
        <dl v-if="ticket">
          <dt>{{ text.status }}</dt>
          <dd>
            <Select
              v-if="admin && !closed" :model-value="ticket.status" :options="statusOptions"
              :aria-label="text.status" :searchable="false" :disabled="busy" @update:model-value="changeStatus"
            />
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
          <dt>{{ text.category }}</dt><dd>{{ categoryLabel(ticket.category) }}</dd>
          <template v-if="admin">
            <dt>{{ text.requester }}</dt><dd>#{{ ticket.user_id }}</dd>
          </template>
          <dt>{{ text.created }}</dt><dd>{{ formatDateTimeToMinute(ticket.created_at, locale) }}</dd>
          <dt>{{ text.updated }}</dt><dd>{{ formatDateTimeToMinute(ticket.updated_at, locale) }}</dd>
        </dl>
      </aside>
    </div>
  </template>
</template>
