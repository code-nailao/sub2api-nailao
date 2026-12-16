<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import DOMPurify from 'dompurify'
import { marked } from 'marked'
import type { NotificationItem, NotificationScope } from '@/api/notifications'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAnnouncementStore } from '@/stores/announcements'
import { useAppStore } from '@/stores/app'
import type { UserAnnouncement } from '@/types'
import { formatRelativeWithDateTime } from '@/utils/format'
import InvoiceDownload from '../invoices/InvoiceDownload.vue'
import MessageRow from './MessageRow.vue'
import { messages } from './messages'
import { notificationPath, useNotifications } from './useNotifications'
import '@/styles/announcement-markdown.css'

const props = defineProps<{ scope: NotificationScope }>()
const { t: copyText } = useI18n({ useScope: 'local', messages })
const { t } = useI18n({ useScope: 'global' })
const router = useRouter()
const app = useAppStore()
const announcements = useAnnouncementStore()
const { unread, items, loading, writing, more, failed, load, loadMore, markRead, signal } = useNotifications(props.scope)

const id = useId()
const opened = ref(false)
const tabs = ['announcements', 'notifications'] as const
type Tab = typeof tabs[number]
const active = ref<Tab>('announcements')
const counts = computed(() => ({ notifications: unread.value, announcements: announcements.unreadCount }))
const totalUnread = computed(() => unread.value + announcements.unreadCount)
const selectedId = ref<number | null>(null)
const selected = computed(() => announcements.announcements.find(item => item.id === selectedId.value))
const reading = ref(false)
const content = computed(() => DOMPurify.sanitize(marked.parse(selected.value?.content ?? '', {
  async: false, breaks: true, gfm: true
})))

function open() {
  opened.value = true
  active.value = unread.value ? 'notifications' : 'announcements'
  void load()
  if (!announcements.loading && !reading.value) void announcements.fetchAnnouncements(true)
}

function switchTab(event: KeyboardEvent) {
  const key = event.key
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(key)) return
  event.preventDefault()
  if (key === 'Home' || key === 'End') active.value = key === 'Home' ? tabs[0] : tabs[1]
  else active.value = active.value === tabs[0] ? tabs[1] : tabs[0]
  document.getElementById(`${id}-${active.value}`)?.focus({ preventScroll: true })
}

async function readNotification(item?: NotificationItem, silent = false) {
  const result = await markRead(item)
  if (result === false) app.showError(copyText('readError'))
  if (result && !silent) app.showSuccess(copyText(item ? 'marked' : 'allMarked'))
}

function visit(item: NotificationItem) {
  if (item.unread) void readNotification(item, true)
  opened.value = false
  void router.push(notificationPath(item))
}

function openAnnouncement(item: UserAnnouncement) {
  selectedId.value = item.id
  if (!item.read_at) void readAnnouncement(item, true)
}

async function readAnnouncement(item?: UserAnnouncement, silent = false) {
  if (reading.value) return
  reading.value = true
  try {
    if (item) {
      const confirmed = await announcements.markAsRead(item.id)
      if (!confirmed) {
        if (!signal.aborted) app.showError(copyText('readError'))
        return
      }
    } else {
      await announcements.markAllAsRead()
    }
    if (signal.aborted || silent) return
    app.showSuccess(t(item ? 'announcements.markedAsRead' : 'announcements.allMarkedAsRead'))
    if (item && selected.value?.id === item.id) selectedId.value = null
  } catch {
    if (!signal.aborted) app.showError(copyText('readError'))
  } finally {
    reading.value = false
  }
}
</script>

<template>
  <button type="button" class="relative grid size-9 place-items-center rounded-lg text-muted hover:bg-muted"
    aria-haspopup="dialog" :aria-expanded="opened" :title="copyText('title')"
    :aria-label="totalUnread ? `${copyText('title')} · ${copyText('unread', { count: totalUnread })}` : copyText('title')"
    @click="open">
    <Icon name="bell" size="md" aria-hidden="true" />
    <span v-if="totalUnread" class="absolute right-1.5 top-1.5 size-2 rounded-full bg-primary ring-2 ring-default"></span>
  </button>

  <BaseDialog :show="opened" :title="copyText('title')" :z-index="100" close-on-click-outside
    body-class="p-0 sm:p-0" @close="opened = false">
    <div class="message-center flex flex-col">
      <div class="flex shrink-0 items-center justify-between gap-2 border-b border-default px-4 max-[380px]:px-2 sm:px-6">
        <div role="tablist" :aria-label="copyText('title')" class="flex gap-4 max-[380px]:gap-2" @keydown="switchTab">
          <button v-for="tab in tabs" :id="`${id}-${tab}`" :key="tab" type="button" role="tab"
            class="message-tab" :aria-controls="`${id}-${tab}-panel`" :aria-selected="active === tab"
            :tabindex="active === tab ? 0 : -1" @click="active = tab">
            {{ copyText(tab) }}
            <span class="message-count" :aria-label="copyText('unread', { count: counts[tab] })">{{ counts[tab] > 99 ? '99+' : counts[tab] }}</span>
          </button>
        </div>
        <button type="button" class="mark-all flex h-9 min-w-8 justify-center items-center gap-1 text-xs text-toned hover:text-highlighted disabled:opacity-50"
          :disabled="!counts[active] || (active === 'notifications' ? writing || loading : reading || announcements.loading)"
          :aria-label="`${copyText(active)} · ${copyText('markAll')}`" :title="copyText('markAll')"
          @click="active === 'notifications' ? readNotification() : readAnnouncement()">
          <Icon name="checkCircle" size="sm" aria-hidden="true" />
          <span class="max-[460px]:sr-only">{{ copyText('markAll') }}</span>
        </button>
      </div>

      <div v-show="active === 'notifications'" :id="`${id}-notifications-panel`" role="tabpanel"
        :aria-labelledby="`${id}-notifications`" :aria-busy="loading" class="message-panel">
        <ul v-if="items.length">
          <MessageRow v-for="item in items" :key="item.id" :unread="item.unread" :busy="writing || loading"
            :icon="item.kind.startsWith('ticket_') ? 'chat' : 'document'" :date="item.created_at"
            :target="item.target_id" :title="copyText(item.kind)" @open="visit(item)" @read="readNotification(item)">
            <InvoiceDownload v-if="item.kind === 'invoice_ready' && item.attachment"
              :invoice="{ id: item.target_id, status: 'issued', attachments: [item.attachment] }" :admin="false"
              class="message-download" @click="item.unread && readNotification(item, true)" />
          </MessageRow>
        </ul>
        <div v-if="failed" class="message-state" role="alert">
          {{ copyText('failed') }}
          <button type="button" class="btn btn-secondary btn-sm" @click="loadMore">{{ copyText('retry') }}</button>
        </div>
        <div v-else-if="loading && !items.length" class="message-state"><LoadingSpinner size="sm" /></div>
        <div v-else-if="!items.length" class="message-state" role="status">
          <Icon name="inbox" size="lg" aria-hidden="true" />{{ copyText('empty') }}
        </div>
        <div v-else-if="more" class="flex justify-center border-t border-default py-3">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || writing" @click="loadMore">
            {{ loading ? t('common.loading') : copyText('more') }}
          </button>
        </div>
      </div>

      <div v-show="active === 'announcements'" :id="`${id}-announcements-panel`" role="tabpanel"
        :aria-labelledby="`${id}-announcements`" :aria-busy="announcements.loading" class="message-panel">
        <ul v-if="announcements.announcements.length">
          <MessageRow v-for="item in announcements.announcements" :key="item.id" :unread="!item.read_at"
            :busy="reading || announcements.loading" icon="bell" :date="item.created_at" :title="item.title"
            @open="openAnnouncement(item)" @read="readAnnouncement(item)" />
        </ul>
        <div v-else-if="announcements.loading" class="message-state"><LoadingSpinner size="sm" /></div>
        <div v-else class="message-state" role="status">
          <Icon name="inbox" size="lg" aria-hidden="true" />{{ t('announcements.empty') }}
        </div>
      </div>
    </div>
  </BaseDialog>

  <BaseDialog :show="!!selected" :title="selected?.title ?? ''" width="wide" :z-index="110"
    close-on-click-outside @close="selectedId = null">
    <template v-if="selected">
      <div class="mb-5 flex flex-wrap gap-2 text-xs text-muted">
        <time :datetime="selected.created_at">{{ formatRelativeWithDateTime(selected.created_at) }}</time>
        <span>{{ selected.read_at ? t('announcements.read') : t('announcements.unread') }}</span>
      </div>
      <div class="markdown-body prose prose-sm max-w-none dark:prose-invert" v-html="content"></div>
    </template>
    <template #footer>
      <button type="button" class="btn btn-secondary" @click="selectedId = null">{{ t('common.close') }}</button>
      <button v-if="selected && !selected.read_at" type="button" class="btn btn-primary" :disabled="reading"
        @click="readAnnouncement(selected)">{{ t('announcements.markRead') }}</button>
    </template>
  </BaseDialog>
</template>

<style scoped>
.message-center { height: min(28rem, 66dvh); }
.message-tab {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  height: 48px;
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
  color: var(--ui-text-muted);
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
}
.message-tab[aria-selected="true"] { color: var(--ui-text-highlighted); border-color: var(--ui-primary); }
.message-tab:hover { color: var(--ui-text-highlighted); }
.message-count {
  padding: 1px 5px;
  min-width: 22px;
  border-radius: var(--su-control-radius);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  background: var(--ui-bg-elevated);
}
.message-panel { flex: 1; overflow-y: auto; scrollbar-gutter: stable; overscroll-behavior: contain; }
.message-state {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--ui-text-muted);
  font-size: 13px;
}
ul + .message-state { min-height: 108px; }
.message-download {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  flex: none;
  height: 32px;
  min-width: 64px;
  padding-inline: 6px;
  background: var(--ui-bg);
  border: 1px solid var(--ui-border);
  border-radius: var(--su-control-radius);
  font-size: 12px;
  font-weight: 500;
  color: var(--ui-text-highlighted);
}
.message-download:hover { color: var(--ui-primary); }
.message-center button:focus-visible { outline: 2px solid var(--ui-primary); outline-offset: -2px; }
@media (prefers-reduced-motion: no-preference) {
  .message-tab { transition: border-color .16s, color .16s; }
  .message-panel { animation: messages-in .16s ease-out; }
}
@keyframes messages-in { from { opacity: .65; } }
</style>
