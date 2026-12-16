<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { VueDraggable } from 'vue-draggable-plus'
import { usePreferredReducedMotion } from '@vueuse/core'
import { apiClient } from '@/api/client'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import ProviderIcon from '@/components/user/monitor/ProviderIcon.vue'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import { useSourcesAdminList } from '@/views/admin/useSourcesAdminList'
import AdminStatusDialog from './AdminStatusDialog.vue'
import { MAX_ITEMS, useAdminStatusText, validConfig, type AdminStatusConfig, type AdminStatusItem } from './AdminStatus'

const endpoint = '/admin/official-status'
const { t } = useI18n()
const text = useAdminStatusText()
const { providerLabel } = useChannelMonitorFormat()
const motion = usePreferredReducedMotion()
const draft = ref<AdminStatusConfig>()
const baseline = ref('')
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== baseline.value)
const saving = ref(false)
const result = ref<'saved' | 'saveError' | 'conflict'>()
// undefined closes the dialog, null starts a new page.
const editor = ref<AdminStatusItem | null>()
const removing = ref<AdminStatusItem>()
const confirmReload = ref(false)

function accept(config: AdminStatusConfig) {
  if (!validConfig(config)) throw new Error('Invalid official status configuration')
  draft.value = { ...config, items: config.items.map(item => ({ ...item })) }
  baseline.value = JSON.stringify(draft.value)
  result.value = undefined
}

const { loading, failed, load } = useSourcesAdminList({
  request: async signal => (await apiClient.get<AdminStatusConfig>(endpoint, { signal })).data,
  apply: accept,
})
const busy = computed(() => loading.value || saving.value)
const canSave = computed(() => dirty.value && !busy.value && result.value !== 'conflict')
onMounted(load)

async function save() {
  if (!canSave.value || !draft.value) return
  if (!validConfig(draft.value)) {
    result.value = 'saveError'
    return
  }
  saving.value = true
  result.value = undefined
  try {
    const { data } = await apiClient.put<AdminStatusConfig>(endpoint, draft.value)
    accept(data)
    result.value = 'saved'
  } catch (error) {
    const failure = error as { status?: number; response?: { status?: number } }
    result.value = (failure?.status ?? failure?.response?.status) === 409 ? 'conflict' : 'saveError'
  } finally {
    saving.value = false
  }
}

function apply(item: AdminStatusItem) {
  if (!draft.value || busy.value) return
  const items = draft.value.items
  if (editor.value) {
    const index = items.findIndex(row => row.id === item.id)
    if (index >= 0) items[index] = item
  } else if (items.length < MAX_ITEMS) {
    items.push(item)
  }
  editor.value = undefined
}

function move(index: number, delta: number) {
  const items = draft.value?.items
  const target = index + delta
  if (busy.value || !items || target < 0 || target >= items.length) return
  items.splice(target, 0, items.splice(index, 1)[0])
}

function remove() {
  if (!draft.value || busy.value) return
  draft.value.items = draft.value.items.filter(item => item.id !== removing.value?.id)
  removing.value = undefined
}

function reload() {
  confirmReload.value = false
  void load()
}
</script>

<template>
  <section class="card min-w-0 @container" :aria-label="text.title" :aria-busy="busy">
    <header class="card-header flex flex-col gap-3 @2xl:flex-row @2xl:items-center @2xl:justify-between">
      <div class="flex min-w-0 items-center justify-between gap-4 @2xl:justify-start">
        <div>
          <h2 class="text-sm font-semibold text-highlighted">{{ text.visibility }}</h2>
          <p class="mt-1 text-xs text-muted">{{ text.hint }}</p>
        </div>
        <Toggle v-if="draft" v-model="draft.enabled" :aria-label="text.visibility" :disabled="busy" />
        <span v-else class="h-6 w-11 shrink-0 rounded-full bg-muted" aria-hidden="true"></span>
      </div>
      <div class="flex shrink-0 gap-2">
        <button
          type="button" class="btn btn-secondary status-add flex-1 whitespace-nowrap" :disabled="busy || !draft || draft.items.length >= MAX_ITEMS"
          @click="editor = null"
        >
          <Icon name="plus" size="sm" aria-hidden="true" />{{ text.add }}
        </button>
        <button type="button" class="btn btn-primary min-w-28 flex-1 whitespace-nowrap" :disabled="!canSave" @click="save">
          <Icon name="check" size="sm" aria-hidden="true" />{{ saving ? t('common.saving') : t('common.save') }}
        </button>
      </div>
    </header>

    <SourcesAdminLoadError v-if="failed && !draft" :message="text.loadError" @retry="load" />
    <p v-else-if="!draft" class="grid min-h-48 place-items-center text-sm text-muted" role="status">{{ t('common.loading') }}</p>
    <template v-else>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-3 text-xs text-muted sm:px-6">
        <h3 class="font-medium text-default">{{ text.order }}</h3>
        <span class="tabular-nums">{{ draft.items.length }} / {{ MAX_ITEMS }}</span>
        <span v-if="draft.items.length > 1" class="hidden @2xl:inline">{{ text.drag }}</span>
        <span role="status" class="ml-auto">{{ dirty ? text.unsaved : result === 'saved' ? text.saved : '' }}</span>
      </div>
      <div
        v-if="result === 'saveError' || result === 'conflict'"
        class="flex flex-wrap items-center justify-between gap-2 px-4 pb-3 text-sm text-error sm:px-6" role="alert"
      >
        <p>{{ failed ? text.loadError : text[result] }}</p>
        <button v-if="result === 'conflict'" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="confirmReload = true">
          {{ text.reload }}
        </button>
      </div>
      <p v-if="!draft.items.length" class="grid min-h-36 place-items-center border-t border-default text-sm text-muted">{{ text.empty }}</p>
      <template v-else>
        <div aria-hidden="true" class="status-row status-head bg-muted text-xs text-muted">
          <span>#</span><span>{{ text.url }}</span><span>{{ text.group }}</span>
          <span>{{ text.platform }}</span><span>{{ text.access }}</span><span>{{ text.enable }}</span>
          <span class="text-right">{{ t('common.actions') }}</span>
        </div>
        <VueDraggable
          v-model="draft.items" tag="ol" :aria-label="text.order" handle=".status-handle"
          :animation="motion === 'reduce' ? 0 : 150" :disabled="busy || draft.items.length < 2"
        >
          <li v-for="(item, index) in draft.items" :key="item.id" class="status-row text-[13px]" :data-status-id="item.id">
            <span
              class="status-handle flex min-h-9 touch-none select-none items-center gap-1 text-xs tabular-nums text-muted"
              :class="{ 'cursor-grab': !busy && draft.items.length > 1 }" :title="text.drag"
            >
              <Icon name="menu" size="sm" aria-hidden="true" />{{ index + 1 }}
            </span>
            <div class="min-w-0">
              <p class="truncate text-sm font-medium text-highlighted" :title="item.name">{{ item.name }}</p>
              <a
                class="mt-0.5 flex w-fit max-w-full items-center gap-1 text-xs text-muted hover:text-highlighted hover:underline"
                :href="item.url" :title="item.url" :aria-label="text.open + ' · ' + item.name" target="_blank" rel="noopener noreferrer"
              >
                <span class="truncate">{{ item.url }}</span><Icon name="externalLink" class="shrink-0" size="xs" aria-hidden="true" />
              </a>
            </div>
            <div class="status-meta">
              <span><span class="sr-only">{{ text.group }} </span>{{ text[item.group] }}</span>
              <span class="flex min-w-0 items-center gap-1.5" :title="item.platform || text.none">
                <span class="sr-only">{{ text.platform }} </span>
                <ProviderIcon v-if="item.platform" class="shrink-0" :provider="item.platform" :size="16" />
                <span class="truncate">{{ item.platform ? providerLabel(item.platform) : text.none }}</span>
              </span>
              <span :title="item.feed || text.redirect"><span class="sr-only">{{ text.access }} </span>{{ item.feed ? text.sync : text.redirect }}</span>
            </div>
            <div class="status-switch">
              <Toggle v-model="item.enabled" :disabled="busy" :aria-label="text.enable + ' · ' + item.name" />
            </div>
            <div class="status-actions flex items-center justify-end gap-1">
              <button
                v-for="delta in [-1, 1]" :key="delta" type="button" class="btn btn-ghost btn-icon"
                :disabled="busy || !draft.items[index + delta]"
                :aria-label="t(delta === -1 ? 'admin.channelMonitor.moveUp' : 'admin.channelMonitor.moveDown', { name: item.name })"
                @click="move(index, delta)"
              >
                <Icon :name="delta === -1 ? 'arrowUp' : 'arrowDown'" size="sm" aria-hidden="true" />
              </button>
              <button
                type="button" class="btn btn-ghost btn-icon" :disabled="busy" :title="t('common.edit')"
                :aria-label="t('common.edit') + ' · ' + item.name" @click="editor = item"
              >
                <Icon name="edit" size="sm" aria-hidden="true" />
              </button>
              <button
                type="button" class="btn btn-ghost btn-icon hover:text-error" :disabled="busy" :title="t('common.delete')"
                :aria-label="t('common.delete') + ' · ' + item.name" @click="removing = item"
              >
                <Icon name="trash" size="sm" aria-hidden="true" />
              </button>
            </div>
          </li>
        </VueDraggable>
      </template>
    </template>

    <AdminStatusDialog :item="editor" @close="editor = undefined" @apply="apply" />
    <ConfirmDialog
      :show="!!removing" :title="t('common.delete')" :message="removing ? text.remove(removing.name) : ''" danger
      :confirm-text="t('common.delete')" @confirm="remove" @cancel="removing = undefined"
    />
    <ConfirmDialog
      :show="confirmReload" :title="text.reload" :message="text.discard" :confirm-text="text.reload"
      danger @confirm="reload" @cancel="confirmReload = false"
    />
  </section>
</template>

<style scoped>
.status-add:enabled:active {
  background: var(--console-selected);
  border-color: var(--console-active-icon);
}
@media (prefers-reduced-motion: no-preference) {
  .status-add {
    transition: color var(--su-transition), background-color var(--su-transition),
      border-color var(--su-transition), transform var(--su-transition);
  }
  .status-add:enabled:active { transform: scale(.98); transition-duration: 80ms; }
}
.status-row {
  display: grid;
  grid-template-columns: 2.75rem minmax(0, 1.6fr) 4.25rem minmax(0, 1fr) 6rem 3rem 9rem;
  gap: 0.75rem;
  align-items: center;
  padding: 0.875rem 1.5rem;
  border-top: 1px solid var(--console-line);
}
.status-head { padding-block: 0.625rem; }
.status-meta { display: contents; }
.status-row.sortable-ghost { background: var(--console-selected); }
@container (width < 52rem) {
  .status-row { grid-template-columns: 2.5rem minmax(0, 1fr) auto; gap: 0.5rem; }
  .status-head { display: none; }
  .status-switch { grid-area: 1 / 3; }
  .status-meta {
    grid-column: 2;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    color: var(--console-muted);
    font-size: 0.75rem;
    white-space: nowrap;
  }
}
@container (width < 36rem) {
  .status-row { padding: 0.875rem 1rem 0.5rem; }
  .status-meta, .status-actions { grid-column: 1 / -1; }
  .status-actions .btn { width: 2.5rem; height: 2.5rem; }
  .status-actions .btn:nth-child(2) { margin-right: auto; }
}
</style>
