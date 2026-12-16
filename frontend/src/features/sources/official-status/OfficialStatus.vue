<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useEventListener, useIntervalFn } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import ProviderIcon from '@/components/user/monitor/ProviderIcon.vue'
import { officialPages, statusCopy, type OfficialPage, type StatusGroup } from './officialStatus'

const props = defineProps<{ inline?: boolean; monitor?: boolean }>()
const emit = defineEmits<{ update: [pages: OfficialPage[], snapshot: boolean] }>()
const { locale } = useI18n()
const t = computed(() => statusCopy[locale.value.startsWith('zh') ? 'zh' : 'en'])
const groups = ['all', 'global', 'regional', 'gateway'] as const
const tab = ref<StatusGroup | 'all'>('all')
const pages = shallowRef<OfficialPage[]>([])
const show = ref(false)
const available = ref<boolean>()
const loading = ref(false)
const failed = ref(false)
const snapshot = ref(false)
const visible = computed(() => pages.value.filter(item => tab.value === 'all' || item.group === tab.value))
const issues = computed(() => pages.value.filter(item => ['degraded', 'outage', 'maintenance'].includes(item.state)).length)
const reporting = computed(() => pages.value.filter(item => item.state !== 'link' && item.state !== 'unknown').length)
const unknown = computed(() => pages.value.filter(item => item.state === 'unknown').length)
const links = computed(() => pages.value.filter(item => item.state === 'link').length)
const checked = computed(() => Math.max(0, ...pages.value.map(item => Date.parse(item.checked_at ?? '') || 0)))
const checkedLabel = computed(() => checked.value ? new Date(checked.value).toLocaleString(locale.value, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : '—')
const availableGroups = computed(() => groups.filter(g => g === 'all' || pages.value.some(item => item.group === g)))
let request: AbortController | undefined

async function refresh(catalog = false) {
  if (loading.value) return
  const controller = new AbortController()
  request = controller
  loading.value = true
  failed.value = false
  try {
    const data = await officialPages(catalog, controller.signal)
    if (controller.signal.aborted) return
    pages.value = data.items
    snapshot.value = data.snapshot
    available.value = pages.value.length > 0
    if (!availableGroups.value.includes(tab.value)) tab.value = 'all'
  } catch {
    if (controller.signal.aborted) return
    // Keep direct links usable, but never retain a green badge on failure.
    pages.value = pages.value.map(item => item.state === 'link' ? item : { ...item, state: 'unknown', checked_at: undefined })
    failed.value = true
  } finally {
    if (!controller.signal.aborted) {
      loading.value = false
      if (props.monitor) emit('update', pages.value, snapshot.value)
    }
  }
}

function checkVisible() {
  if (!document.hidden && (props.monitor || show.value) && !snapshot.value) void refresh()
}
const { resume, pause } = useIntervalFn(checkVisible, 60_000, { immediate: false })
useEventListener(document, 'visibilitychange', checkVisible)

onMounted(async () => {
  // Local directory first. Only the card view needs badges before opening the dialog.
  await refresh(true)
  if (props.monitor && !request?.signal.aborted) {
    if (pages.value.some(item => item.state !== 'link')) checkVisible()
    resume()
  }
})

function open() {
  show.value = true
  tab.value = 'all'
  if (!props.monitor) {
    void refresh()
    resume()
  } else if (failed.value) {
    void refresh()
  }
}

function close() {
  show.value = false
  if (props.monitor) return
  pause()
  request?.abort()
  loading.value = false
}
onBeforeUnmount(() => request?.abort())
</script>

<template>
  <button
    v-if="available !== false" :style="{ visibility: available === undefined && !failed ? 'hidden' : undefined }"
    type="button" aria-haspopup="dialog" :aria-label="t.title" :title="t.title"
    :class="inline ? 'ticket-service-link' : 'btn btn-secondary official-trigger'" @click="open"
  >
    <Icon v-if="!inline" name="globe" size="sm" aria-hidden="true" />
    <span>{{ inline ? t.title : t.short }}</span>
    <Icon v-if="inline" name="chevronRight" size="xs" aria-hidden="true" />
  </button>
  <BaseDialog :show="show" :title="t.title" body-class="official-body" width="wide" @close="close">
    <div class="official-board">
      <div class="official-summary">
        <div class="min-w-0">
          <p class="text-[13px] text-default">{{ t.hint }}</p>
          <p class="mt-1 flex min-h-5 flex-wrap gap-x-3 text-xs tabular-nums text-muted" role="status">
            <span v-if="failed" class="text-error">{{ t.failed }}</span>
            <span v-else-if="loading && !pages.length">{{ t.loading }}</span>
            <template v-else-if="pages.length">
              <span v-if="checked">{{ snapshot ? t.sampled : t.updated }} {{ checkedLabel }}</span>
              <span>{{ t.checked }} {{ reporting }}</span>
              <span v-if="issues" class="text-amber-700 dark:text-amber-400">{{ t.alerts }} {{ issues }}</span>
              <span v-if="unknown">{{ t.unknown }} {{ unknown }}</span>
              <span v-if="links">{{ t.link }} {{ links }}</span>
            </template>
          </p>
        </div>
        <button v-if="!snapshot" class="btn btn-secondary btn-icon shrink-0" type="button" :title="t.refresh" :aria-label="t.refresh" :disabled="loading" @click="refresh()">
          <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': loading }" aria-hidden="true" />
        </button>
      </div>
      <div class="official-tabs" role="group" :aria-label="t.title">
        <button v-for="g in availableGroups" :key="g" type="button" :aria-pressed="tab === g" @click="tab = g">
          {{ t[g] }} <span v-if="g === 'all' && pages.length">{{ pages.length }}</span>
        </button>
      </div>
      <div :key="tab" class="official-list" :aria-busy="loading">
        <template v-if="loading && !pages.length">
          <div v-for="n in 8" :key="n" class="official-row" aria-hidden="true">
            <span class="size-7 rounded-md bg-muted"></span><span class="h-3 w-32 rounded-sm bg-muted"></span>
          </div>
        </template>
        <div v-else-if="!pages.length" class="grid h-full place-items-center text-sm text-muted">
          <button v-if="failed" type="button" class="btn btn-secondary" @click="refresh()">{{ t.refresh }}</button>
          <span v-else>{{ t.empty }}</span>
        </div>
        <a
          v-for="item in visible" :key="item.id" class="official-row" :href="item.url"
          target="_blank" rel="noopener noreferrer" :title="item.name + ' · ' + t.open"
        >
          <span class="official-icon">
            <ProviderIcon :provider="item.platform || item.name" :size="20" />
          </span>
          <span class="min-w-0 flex-1 truncate text-sm font-medium text-highlighted">{{ item.name }}</span>
          <span class="official-state" :data-state="item.state">
            <span v-if="item.state !== 'link'" class="size-1.5 rounded-full bg-current"></span>
            {{ t[item.state] }}
          </span>
          <Icon class="shrink-0 text-muted" name="externalLink" size="xs" aria-hidden="true" />
        </a>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
:global(.modal-content:has(.official-body)) { max-width: 42rem; }
.official-trigger { height: 32px; padding: 0 10px; font-size: 13px; gap: 6px; white-space: nowrap; }
.official-board { display: flex; flex-direction: column; min-height: 0; height: min(68dvh, 590px); }
.official-summary, .official-row, .official-tabs { display: flex; align-items: center; gap: 12px; }
.official-summary { justify-content: space-between; padding-bottom: 12px; }
.official-tabs { gap: 16px; border-bottom: 1px solid var(--console-line); overflow: auto; flex: none; }
.official-tabs button {
  display: inline-flex; align-items: center; gap: 5px; height: 38px; white-space: nowrap;
  color: var(--console-muted); font-size: 13px; border-bottom: 2px solid transparent;
}
.official-tabs button[aria-pressed=true] { color: var(--console-strong); border-color: currentColor; font-weight: 500; }
.official-tabs button span { font-size: 11px; padding: 1px 5px; background: var(--console-soft); border-radius: 5px; }
.official-list { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; }
.official-row { min-height: 54px; padding: 8px; border-bottom: 1px solid var(--console-line); }
.official-row:last-child { border-bottom: 0; }
.official-row:hover, .official-row:focus-visible { background: var(--console-soft); }
.official-row:focus-visible, .official-tabs button:focus-visible { outline: 2px solid var(--ui-primary); outline-offset: -2px; }
.official-icon {
  display: grid; place-items: center; flex: none; width: 30px; height: 30px;
  color: var(--console-strong); border: 1px solid var(--console-line); border-radius: var(--su-control-radius);
}
.official-state { display: inline-flex; gap: 7px; align-items: center; color: var(--console-muted); font-size: 12px; white-space: nowrap; }
.official-state[data-state=operational] { color: #057450; }
.official-state[data-state=outage] { color: var(--ui-error); }
.official-state[data-state=degraded] { color: #996015; }
html.dark .official-state[data-state=operational] { color: #60d9a8; }
html.dark .official-state[data-state=degraded] { color: #f4bf66; }
.official-state[data-state=maintenance] { color: var(--ui-primary); }
@media (prefers-reduced-motion: no-preference) {
  .official-row, .official-tabs button { transition: background-color 160ms, color 160ms, border-color 160ms; }
}
@media (max-width: 580px) {
  .official-row { gap: 8px; padding-inline: 1px; }
  .official-tabs { gap: 12px; }
  .official-trigger { padding-inline: 8px; }
  .official-icon { width: 26px; height: 26px; }
}
</style>
