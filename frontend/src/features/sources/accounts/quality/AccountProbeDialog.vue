<script setup lang="ts">
import { computed, nextTick, onScopeDispose, ref, shallowRef, useId, useTemplateRef, watch } from 'vue'
import './probePending.css'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Account, AdminGroup } from '@/types'
import { qualityAPI, type ProbeBank } from './api'
import ProbeAccountPanel from './ProbeAccountPanel.vue'
import ProbeBankManager from './ProbeBankManager.vue'
import { useProbeText } from './probeMessages'
import { maxProbeBanks } from './useProbeAccount'

const props = defineProps<{
  open: boolean
  account: (Pick<Account, 'id' | 'name' | 'platform' | 'group_ids'> & Partial<Pick<Account, 'type' | 'schedulable'>>) | null
  groups?: AdminGroup[]
  showSchedule?: boolean
}>()
const assigned = computed(() => {
  const ids = new Set(props.account?.group_ids ?? [])
  return props.groups?.filter(group => ids.has(group.id)) ?? []
})
const emit = defineEmits<{ close: []; changed: [] }>()
const { tr } = useProbeText()
const uid = useId()
const tabs = ['run', 'schedule', 'banks'] as const
type Tab = typeof tabs[number]
const active = ref<Tab>('run')
const lastView = ref<'run' | 'schedule'>('run')
const visitedBanks = ref(false)
const confirmClose = ref(false)
const accountPanel = useTemplateRef<InstanceType<typeof ProbeAccountPanel>>('accountPanel')
const manager = useTemplateRef<InstanceType<typeof ProbeBankManager>>('manager')
const selectedIds = computed(() => accountPanel.value?.selectedBankIds ?? [])
const bankDirty = computed(() => selectedIds.value.some(id => manager.value?.hasDraft(id)))
const shell = useTemplateRef<HTMLElement>('shell')
const supported = computed(() => !props.account || props.account.platform === 'openai')
const title = computed(() => props.account ? tr('accountTitle', { name: props.account.name }) : tr('bankTitle'))
const busy = computed(() => !!(accountPanel.value?.busy || manager.value?.busy))
const banks = shallowRef<ProbeBank[]>()
const banksFailed = ref(false)
let loadId = 0

async function loadBanks() {
  const request = ++loadId
  banksFailed.value = false
  try {
    const result = await qualityAPI.banks()
    if (loadId === request) banks.value = result
  } catch {
    if (loadId === request) banksFailed.value = true
  }
}

// Replacing a row object during a list refresh must not reset its open editor.
watch([() => props.open, () => props.account?.id, () => props.account?.platform], () => {
  loadId++
  banks.value = undefined
  confirmClose.value = false
  lastView.value = props.showSchedule ? 'schedule' : 'run'
  active.value = props.account ? lastView.value : 'banks'
  visitedBanks.value = !props.account
  if (props.open && supported.value) void loadBanks()
}, { immediate: true })
onScopeDispose(() => { loadId++ })

function changeTab(tab: Tab) {
  if (busy.value) return
  active.value = tab
  if (tab === 'banks') visitedBanks.value = true
  else lastView.value = tab
  nextTick(() => document.getElementById(uid + '-' + tab)?.focus({ preventScroll: true }))
}

function navigate(event: KeyboardEvent) {
  const index = tabs.indexOf(active.value)
  switch (event.key) {
    case 'ArrowLeft': changeTab(tabs[(index + tabs.length - 1) % tabs.length]); break
    case 'ArrowRight': changeTab(tabs[(index + 1) % tabs.length]); break
    case 'Home': changeTab('run'); break
    case 'End': changeTab('banks'); break
    default: return
  }
  event.preventDefault()
}

function useBank(id: number) {
  accountPanel.value?.chooseBank(id)
  changeTab(lastView.value)
}

function updateBanks(result: ProbeBank[]) {
  banks.value = result
  emit('changed')
}

// BaseDialog stops clicks before the shared Select's document-level listener.
// Dismiss the previous menu through its trigger, including keyboard clicks.
function dismissMenu(event?: MouseEvent) {
  const trigger = shell.value?.querySelector<HTMLButtonElement>('button[aria-haspopup="listbox"][aria-expanded="true"]')
  if (trigger && (!event || !trigger.contains(event.target as Node))) trigger.click()
}

function close() {
  if (busy.value) return
  dismissMenu()
  if (manager.value?.dirty || accountPanel.value?.dirty) confirmClose.value = true
  else emit('close')
}
</script>

<template>
  <BaseDialog
    :show="open" :title="title" width="wide" body-class="flex flex-col p-0 sm:p-0"
    :close-button-disabled="busy" :close-on-escape="!busy" :close-on-click-outside="!busy" @close="close"
  >
    <div v-if="!supported" role="alert" class="p-6 text-sm text-muted">{{ tr('unsupported') }}</div>
    <div v-else ref="shell" :aria-busy="busy" class="probe-shell flex min-h-0 min-w-0 flex-col text-sm text-default" @click.capture="dismissMenu">
      <div
        v-if="account" role="tablist" :aria-label="title" :title="title"
        class="flex shrink-0 gap-3 border-b border-default px-4 sm:gap-6 sm:px-6" @keydown="navigate"
      >
        <button
          v-for="tab in tabs" :id="uid + '-' + tab" :key="tab" type="button" role="tab"
          class="probe-tab" :class="{ 'ml-auto': tab === 'banks' }"
          :disabled="busy" :aria-controls="uid + '-panel'" :aria-selected="active === tab"
          :tabindex="active === tab ? 0 : -1" @click="changeTab(tab)"
        >
          <Icon v-if="tab === 'banks'" name="book" size="sm" aria-hidden="true" class="hidden sm:block" />
          {{ tr(tab) }}
          <span v-if="tab === 'schedule' && accountPanel?.planState" class="hidden rounded bg-elevated px-1.5 py-0.5 text-xs text-muted sm:block">
            {{ tr(accountPanel.planState) }}
          </span>
          <span v-if="(tab === 'banks' && manager?.dirty) || (tab === 'schedule' && accountPanel?.dirty)"
            class="size-1.5 rounded-full bg-current" :title="tr('unsaved')"><span class="sr-only">{{ tr('unsaved') }}</span></span>
        </button>
      </div>
      <div
        :id="uid + '-panel'" class="flex min-h-0 flex-1 flex-col" :role="account ? 'tabpanel' : undefined"
        :aria-labelledby="account ? uid + '-' + active : undefined"
      >
        <div v-if="banksFailed" role="alert" class="flex items-center justify-between gap-2 border-b border-default px-4 py-3 sm:px-6">
          <span class="text-error">{{ tr('banksFailed') }}</span>
          <button type="button" class="btn btn-secondary btn-sm" @click="loadBanks">{{ tr('retry') }}</button>
        </div>
        <div v-if="open && account" v-show="active !== 'banks'" class="flex min-h-0 flex-1 flex-col">
          <ProbeAccountPanel
            :key="account.id" ref="accountPanel" :account-id="account.id" :account-name="account.name"
            :account-type="account.type" :schedulable="account.schedulable"
            :view="lastView" :banks="banks" :assigned="assigned" :bank-dirty="bankDirty"
            @manage="changeTab('banks')" @history="changeTab('run')" @changed="emit('changed')"
          />
        </div>
        <div v-if="open && visitedBanks" v-show="active === 'banks'" class="flex min-h-0 flex-1 flex-col">
          <ProbeBankManager
            v-if="banks" ref="manager" :banks="banks" :initial-id="selectedIds[0]"
            :can-use="!!accountPanel?.ready && selectedIds.length < maxProbeBanks" @update="updateBanks" @use="useBank"
          />
          <p v-else-if="!banksFailed" role="status" class="probe-delayed m-auto text-muted">{{ tr('loading') }}</p>
        </div>
      </div>
    </div>
  </BaseDialog>

  <ConfirmDialog
    :show="confirmClose" :title="tr('discardTitle')" :message="tr('discardMessage')" danger
    :confirm-text="tr('discard')" :cancel-text="tr('keepEditing')"
    @cancel="confirmClose = false" @confirm="confirmClose = false; emit('close')"
  />
</template>

<style scoped>
:global(.modal-content:has(.probe-shell) .modal-title) { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
:global(.modal-content:has(.probe-shell) .modal-header) { min-height: 4.3125rem; }
.probe-shell { height: min(40rem, calc(90dvh - 4.5rem)); }
.probe-shell :deep(.btn-primary) { background-image: none; }
.probe-shell :deep(.btn-primary:enabled:hover) {
  background-color: var(--sources-button-hover-from);
  color: var(--sources-button-hover-foreground);
}
.probe-tab {
  display: inline-flex;
  align-items: center;
  gap: .375rem;
  min-height: 46px;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  font-weight: 500;
  font-size: 13px;
  color: var(--ui-text-muted);
  white-space: nowrap;
}
.probe-tab[aria-selected="true"] { color: var(--ui-text-highlighted); border-color: currentColor; }
.probe-tab:hover { color: var(--ui-text-highlighted); }
.probe-shell :deep(:is(button, summary):focus-visible) { outline: 2px solid var(--ui-primary); outline-offset: -2px; }
.probe-shell :deep(.probe-scroll) { overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; }
/* The shared Select teleports to body and flips above the trigger only if the
   whole menu fits. Leave room for its search field on short screens. */
:global(body:has(.probe-shell .select-trigger[aria-expanded="true"]) .select-dropdown-portal .select-options) {
  max-height: clamp(4rem, 50dvh - 5rem, 20rem);
}
@media (max-width: 639px) {
  :global(.modal-content:has(.probe-shell) .modal-header) { min-height: 3.8125rem; }
  .probe-shell { height: min(43rem, calc(95dvh - 4rem)); }
}
</style>
