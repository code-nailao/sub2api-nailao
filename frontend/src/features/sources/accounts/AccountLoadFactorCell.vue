<template>
  <div class="inline-flex items-center gap-1 whitespace-nowrap" data-testid="account-load-factor-cell">
    <div
      class="group/load-factor inline-flex h-7 items-center rounded-lg border transition-colors duration-150"
      :class="state.editing || dirty
        ? 'border-primary-300 bg-primary-50/70 dark:border-primary-700 dark:bg-primary-900/20'
        : 'border-transparent hover:border-gray-200 hover:bg-gray-50 dark:hover:border-dark-600 dark:hover:bg-dark-700/60'"
      :aria-busy="isSaving"
    >
      <button
        type="button"
        class="flex h-full w-6 items-center justify-center rounded-l-lg text-gray-500 opacity-0 transition hover:bg-gray-200/70 hover:text-primary-600 focus:opacity-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 disabled:cursor-not-allowed disabled:text-gray-300 disabled:hover:bg-transparent dark:disabled:text-dark-600 group-hover/load-factor:opacity-100 group-focus-within/load-factor:opacity-100 dark:text-gray-400 dark:hover:bg-dark-600 dark:hover:text-primary-400 [@media(hover:none)]:opacity-100"
        :class="{ '!opacity-100': state.editing || dirty }"
        :disabled="busy || (!state.editing && effectiveValue <= MIN_LOAD_FACTOR)"
        :title="t('admin.accounts.loadFactorQuick.decrease')"
        :aria-label="t('admin.accounts.loadFactorQuick.decrease')"
        data-testid="account-load-factor-decrement"
        @mousedown.prevent
        @click="step(-1)"
      >
        <svg class="h-3 w-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" aria-hidden="true">
          <path d="M2.5 6h7" />
        </svg>
      </button>

      <input
        v-if="state.editing"
        ref="inputRef"
        v-model="state.input"
        type="text"
        inputmode="numeric"
        class="h-full w-14 border-0 bg-transparent p-0 text-center font-mono text-sm tabular-nums text-gray-900 focus:outline-none focus:ring-0 dark:text-white"
        :disabled="busy"
        :placeholder="String(inheritedValue)"
        :aria-label="t('admin.accounts.loadFactor')"
        :title="t('admin.accounts.loadFactorQuick.editHint')"
        data-testid="account-load-factor-input"
        @keydown.enter.prevent="commitInput"
        @keydown.esc.prevent="cancelInput"
        @keydown.up.prevent="nudgeInput(1)"
        @keydown.down.prevent="nudgeInput(-1)"
        @blur="commitInput"
      />
      <button
        v-else
        type="button"
        class="relative flex h-full min-w-[2rem] items-center justify-center px-1 font-mono text-sm tabular-nums transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
        :class="dirty ? 'font-semibold text-primary-600 dark:text-primary-400' : 'text-gray-700 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'"
        :disabled="busy"
        :title="t('admin.accounts.loadFactorQuick.editHint')"
        :aria-label="`${t('admin.accounts.loadFactor')}: ${effectiveValue}`"
        data-testid="account-load-factor-value"
        @click="startEditing"
      >
        {{ effectiveValue }}
        <span v-if="isSaving" class="absolute -right-0.5 top-1 h-1.5 w-1.5 animate-pulse rounded-full bg-primary-500" data-testid="account-load-factor-saving" />
      </button>

      <button
        type="button"
        class="flex h-full w-6 items-center justify-center rounded-r-lg text-gray-500 opacity-0 transition hover:bg-gray-200/70 hover:text-primary-600 focus:opacity-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 disabled:cursor-not-allowed disabled:text-gray-300 disabled:hover:bg-transparent dark:disabled:text-dark-600 group-hover/load-factor:opacity-100 group-focus-within/load-factor:opacity-100 dark:text-gray-400 dark:hover:bg-dark-600 dark:hover:text-primary-400 [@media(hover:none)]:opacity-100"
        :class="{ '!opacity-100': state.editing || dirty }"
        :disabled="busy || (!state.editing && effectiveValue >= MAX_LOAD_FACTOR)"
        :title="t('admin.accounts.loadFactorQuick.increase')"
        :aria-label="t('admin.accounts.loadFactorQuick.increase')"
        data-testid="account-load-factor-increment"
        @mousedown.prevent
        @click="step(1)"
      >
        <svg class="h-3 w-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" aria-hidden="true">
          <path d="M2.5 6h7M6 2.5v7" />
        </svg>
      </button>
    </div>
    <span v-if="state.draft === null" class="text-[10px] text-gray-400 dark:text-dark-400" :title="t('admin.accounts.loadFactorQuick.editHint')" data-testid="account-load-factor-inherited">
      {{ t('admin.accounts.loadFactorQuick.inherited') }}
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { update as updateAccount } from '@/api/admin/accounts'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'

const MIN_LOAD_FACTOR = 1
const MAX_LOAD_FACTOR = 10000
const SAVE_DEBOUNCE_MS = 450

type LoadFactorAccount = Pick<Account, 'id' | 'concurrency' | 'load_factor'>
type EditorState = {
  id: number
  baseline: number | null
  draft: number | null
  input: string
  editing: boolean
  saving: boolean
}
type SaveIntent = { editor: EditorState; value: number | null }

const props = defineProps<{
  account: LoadFactorAccount
  // Virtualized tables own persistence and row updates beyond cell lifetime.
  persist?: (id: number, value: number | null) => Promise<Account>
  saving?: boolean
  editLocked?: boolean
}>()
const emit = defineEmits<{
  (e: 'updated', account: Account): void
  (e: 'error', message: string): void
}>()
const { t } = useI18n()

const configuredValue = (account: LoadFactorAccount) =>
  typeof account.load_factor === 'number' && account.load_factor > 0 ? account.load_factor : null

const newEditor = (account: LoadFactorAccount): EditorState => ({
  id: account.id,
  baseline: configuredValue(account),
  draft: configuredValue(account),
  input: '',
  editing: false,
  saving: false,
})

// Keep in-flight editors by ID: returning A -> B -> A must stay disabled until
// A's first write settles, otherwise an older PUT could overwrite a newer one.
const inFlightEditors = new Map<number, EditorState>()
const state = ref(newEditor(props.account))
const isSaving = computed(() => state.value.saving || props.saving === true)
const busy = computed(() => isSaving.value || props.editLocked === true)
const inputRef = ref<HTMLInputElement | null>(null)
const inheritedValue = computed(() => props.account.concurrency > 0 ? props.account.concurrency : 1)
const effectiveValue = computed(() => state.value.draft ?? inheritedValue.value)
const dirty = computed(() => state.value.draft !== state.value.baseline)
let pending: SaveIntent | null = null
let pausedClick: SaveIntent | null = null
let timer: ReturnType<typeof setTimeout> | null = null
let disposed = false

const clearPending = () => {
  if (timer !== null) clearTimeout(timer)
  timer = null
  pending = null
}

const save = async ({ editor, value }: SaveIntent) => {
  if (editor.saving || inFlightEditors.has(editor.id) || value === editor.baseline) return
  editor.saving = true
  inFlightEditors.set(editor.id, editor)
  const persist = props.persist
  try {
    const updated = await (persist ? persist(editor.id, value) : updateAccount(editor.id, { load_factor: value ?? 0 }))
    if (disposed || state.value !== editor) return
    editor.baseline = configuredValue(updated)
    editor.draft = editor.baseline
    if (!persist) emit('updated', updated)
  } catch (error) {
    if (disposed || state.value !== editor) return
    editor.baseline = configuredValue(props.account)
    editor.draft = editor.baseline
    if (!persist) emit('error', extractApiErrorMessage(error, t('admin.accounts.loadFactorQuick.failed')))
  } finally {
    editor.saving = false
    inFlightEditors.delete(editor.id)
  }
}

const flushPending = () => {
  const intent = pending
  clearPending()
  if (intent) void save(intent)
}

const scheduleSave = () => {
  pausedClick = null
  clearPending()
  if (!dirty.value) return
  pending = { editor: state.value, value: state.value.draft }
  timer = setTimeout(flushPending, SAVE_DEBOUNCE_MS)
}

watch(() => [props.account.id, props.account.load_factor] as const, ([id]) => {
  if (id !== state.value.id) {
    // Retain already-confirmed +/- clicks, always against their original ID.
    // Uncommitted text is discarded when the row changes identity.
    pausedClick = null
    flushPending()
    state.value = inFlightEditors.get(id) ?? newEditor(props.account)
    return
  }
  const editor = state.value
  if (editor.saving) return
  const hasDraft = editor.editing || dirty.value
  editor.baseline = configuredValue(props.account)
  if (!hasDraft) editor.draft = editor.baseline
}, { flush: 'sync' })

const parseInput = (): number | null | undefined => {
  const raw = state.value.input.trim()
  if (raw === '') return null
  const value = Number(raw)
  if (!/^\d+$/.test(raw) || !Number.isSafeInteger(value) || value < MIN_LOAD_FACTOR || value > MAX_LOAD_FACTOR) return undefined
  return value
}

const cancelInput = () => {
  pausedClick = null
  clearPending()
  state.value.editing = false
  state.value.draft = state.value.baseline
}

const rejectInput = () => {
  cancelInput()
  emit('error', t('admin.accounts.loadFactorQuick.invalid'))
}

const step = (delta: number) => {
  if (busy.value) return
  const value = state.value.editing ? parseInput() : state.value.draft
  if (value === undefined) return rejectInput()
  const current = value ?? inheritedValue.value
  const next = Math.min(MAX_LOAD_FACTOR, Math.max(MIN_LOAD_FACTOR, current + delta))
  if (next === current) return
  state.value.editing = false
  state.value.draft = next
  scheduleSave()
}

const startEditing = async () => {
  if (busy.value || state.value.editing) return
  pausedClick = pending
  clearPending()
  const editor = state.value
  editor.input = editor.draft === null ? '' : String(editor.draft)
  editor.editing = true
  await nextTick()
  if (disposed || state.value !== editor || !editor.editing || busy.value) return
  inputRef.value?.focus()
  inputRef.value?.select()
}

const nudgeInput = (delta: number) => {
  if (busy.value) return
  const value = parseInput()
  if (value === undefined) return rejectInput()
  state.value.input = String(Math.min(MAX_LOAD_FACTOR, Math.max(MIN_LOAD_FACTOR, (value ?? inheritedValue.value) + delta)))
}

const commitInput = () => {
  if (!state.value.editing || busy.value) return
  const value = parseInput()
  if (value === undefined) return rejectInput()
  pausedClick = null
  state.value.editing = false
  state.value.draft = value
  clearPending()
  void save({ editor: state.value, value })
}

const prepareForEdit = () => {
  if (!state.value.editing) return flushPending()
  const confirmed = pausedClick
  cancelInput()
  if (confirmed) {
    state.value.draft = confirmed.value
    void save(confirmed)
  }
}

defineExpose({ prepareForEdit })

onBeforeUnmount(() => {
  // Flush only the confirmed click intent; typing is not an implicit commit.
  flushPending()
  disposed = true
})
</script>
