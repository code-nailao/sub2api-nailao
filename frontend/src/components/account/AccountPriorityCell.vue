<template>
  <div
    class="group/priority inline-flex h-7 items-center rounded-lg border transition-colors duration-150"
    :class="[
      editing || dirty
        ? 'border-primary-300 bg-primary-50/70 dark:border-primary-700 dark:bg-primary-900/20'
        : 'border-transparent hover:border-gray-200 hover:bg-gray-50 dark:hover:border-dark-600 dark:hover:bg-dark-700/60'
    ]"
    data-testid="account-priority-cell"
  >
    <button
      type="button"
      class="flex h-full w-6 items-center justify-center rounded-l-lg text-gray-500 opacity-0 transition hover:bg-gray-200/70 hover:text-primary-600 focus:opacity-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 disabled:cursor-not-allowed disabled:text-gray-300 disabled:hover:bg-transparent disabled:hover:text-gray-300 dark:disabled:text-dark-600 dark:disabled:hover:text-dark-600 group-hover/priority:opacity-100 group-focus-within/priority:opacity-100 dark:text-gray-400 dark:hover:bg-dark-600 dark:hover:text-primary-400 [@media(hover:none)]:opacity-100"
      :class="{ '!opacity-100': editing || dirty }"
      :disabled="busy || draft <= MIN_PRIORITY"
      :title="t('admin.accounts.priorityQuick.raise')"
      :aria-label="t('admin.accounts.priorityQuick.raise')"
      data-testid="account-priority-decrement"
      @click="step(-1)"
    >
      <svg class="h-3 w-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round">
        <path d="M2.5 6h7" />
      </svg>
    </button>

    <input
      v-if="editing"
      ref="inputRef"
      v-model="inputValue"
      type="text"
      inputmode="numeric"
      class="h-full w-10 border-0 bg-transparent p-0 text-center font-mono text-sm tabular-nums text-gray-900 focus:outline-none focus:ring-0 dark:text-white"
      :disabled="busy"
      :aria-label="t('admin.accounts.columns.priority')"
      data-testid="account-priority-input"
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
      :title="t('admin.accounts.priorityQuick.editHint')"
      data-testid="account-priority-value"
      @click="startEditing"
    >
      {{ draft }}
      <span
        v-if="isSaving"
        class="absolute -right-0.5 top-1 h-1.5 w-1.5 animate-pulse rounded-full bg-primary-500"
        data-testid="account-priority-saving"
      />
    </button>

    <button
      type="button"
      class="flex h-full w-6 items-center justify-center rounded-r-lg text-gray-500 opacity-0 transition hover:bg-gray-200/70 hover:text-primary-600 focus:opacity-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 disabled:cursor-not-allowed disabled:text-gray-300 disabled:hover:bg-transparent disabled:hover:text-gray-300 dark:disabled:text-dark-600 dark:disabled:hover:text-dark-600 group-hover/priority:opacity-100 group-focus-within/priority:opacity-100 dark:text-gray-400 dark:hover:bg-dark-600 dark:hover:text-primary-400 [@media(hover:none)]:opacity-100"
      :class="{ '!opacity-100': editing || dirty }"
      :disabled="busy || draft >= MAX_PRIORITY"
      :title="t('admin.accounts.priorityQuick.lower')"
      :aria-label="t('admin.accounts.priorityQuick.lower')"
      data-testid="account-priority-increment"
      @click="step(1)"
    >
      <svg class="h-3 w-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round">
        <path d="M2.5 6h7M6 2.5v7" />
      </svg>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { update as updateAccount } from '@/api/admin/accounts'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'

const MIN_PRIORITY = 1
const MAX_PRIORITY = 9999
// 连续点击时合并为一次保存，避免每次 +/- 都打一次接口
const SAVE_DEBOUNCE_MS = 450

const props = defineProps<{
  account: Account
  persist?: (id: number, value: number) => Promise<Account>
  saving?: boolean
  editLocked?: boolean
}>()
const emit = defineEmits<{
  (e: 'updated', account: Account): void
  (e: 'error', message: string): void
}>()

const { t } = useI18n()

const draft = ref(props.account.priority)
const savingLocally = ref(false)
const editing = ref(false)
const inputValue = ref('')
const inputRef = ref<HTMLInputElement | null>(null)
let saveTimer: ReturnType<typeof setTimeout> | null = null
let pausedClick: number | null = null

const dirty = computed(() => draft.value !== props.account.priority)
const isSaving = computed(() => savingLocally.value || props.saving === true)
const busy = computed(() => isSaving.value || props.editLocked === true)

watch(
  () => [props.account.id, props.account.priority] as const,
  ([id, next], [previousId]) => {
    if (id !== previousId) pausedClick = null
    if (!savingLocally.value && !saveTimer && !editing.value) draft.value = next
  }
)

const clamp = (value: number) => Math.min(MAX_PRIORITY, Math.max(MIN_PRIORITY, Math.round(value)))

const clearTimer = () => {
  if (saveTimer) {
    clearTimeout(saveTimer)
    saveTimer = null
  }
}

const save = async () => {
  clearTimer()
  const target = draft.value
  if (isSaving.value || target === props.account.priority) return
  const id = props.account.id
  const persist = props.persist
  savingLocally.value = true
  try {
    const updated = await (persist ? persist(id, target) : updateAccount(id, { priority: target }))
    if (props.account.id === id) draft.value = updated.priority
    if (!persist) emit('updated', updated)
  } catch (error) {
    if (props.account.id === id) draft.value = props.account.priority
    if (!persist) emit('error', extractApiErrorMessage(error, t('admin.accounts.priorityQuick.failed')))
  } finally {
    savingLocally.value = false
  }
}

const scheduleSave = () => {
  clearTimer()
  saveTimer = setTimeout(() => void save(), SAVE_DEBOUNCE_MS)
}

const step = (delta: number) => {
  if (busy.value) return
  const next = clamp(draft.value + delta)
  if (next === draft.value) return
  draft.value = next
  scheduleSave()
}

const startEditing = async () => {
  if (busy.value || editing.value) return
  pausedClick = saveTimer === null ? null : draft.value
  clearTimer()
  inputValue.value = String(draft.value)
  editing.value = true
  await nextTick()
  if (!editing.value || busy.value) return
  inputRef.value?.focus()
  inputRef.value?.select()
}

const nudgeInput = (delta: number) => {
  if (busy.value) return
  const current = Number.parseInt(inputValue.value, 10)
  inputValue.value = String(clamp((Number.isFinite(current) ? current : draft.value) + delta))
}

const commitInput = () => {
  if (!editing.value || busy.value) return
  pausedClick = null
  editing.value = false
  const parsed = Number.parseInt(inputValue.value.trim(), 10)
  if (Number.isFinite(parsed)) draft.value = clamp(parsed)
  void save()
}

const cancelInput = () => {
  pausedClick = null
  editing.value = false
  if (!savingLocally.value) draft.value = props.account.priority
}

const flushPending = () => {
  if (saveTimer !== null) void save()
}

const prepareForEdit = () => {
  if (!editing.value) return flushPending()
  // The modal takes over the text editor, but a click already confirmed should still save.
  const confirmed = saveTimer === null ? pausedClick : draft.value
  cancelInput()
  if (confirmed !== null) {
    draft.value = confirmed
    void save()
  }
}

defineExpose({ prepareForEdit })

// Preserve confirmed clicks when the row or column leaves the table.
onBeforeUnmount(flushPending)
</script>
