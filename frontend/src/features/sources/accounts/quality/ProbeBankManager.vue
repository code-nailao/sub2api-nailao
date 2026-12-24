<script setup lang="ts">
import { computed, nextTick, onScopeDispose, reactive, ref, useId, useTemplateRef, watch } from 'vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import TextArea from '@/components/common/TextArea.vue'
import Icon from '@/components/icons/Icon.vue'
import { qualityAPI, type BankInput, type ProbeBank, type ProbeQuestion } from './api'
import { bankInput, bankLabel, emptyQuestion, fieldIssue, maxQuestions, newBank, questionFields, questionIssues } from './probeBank'
import { useProbeText } from './probeMessages'
import ProbeQuestionImport from './ProbeQuestionImport.vue'

const props = defineProps<{ banks: ProbeBank[]; initialId?: number; canUse: boolean }>()
const emit = defineEmits<{ update: [banks: ProbeBank[]]; use: [id: number] }>()
const { tr, issueText } = useProbeText()
const uid = useId()
const nameField = useTemplateRef<InstanceType<typeof Input>>('nameField')
const versionField = useTemplateRef<InstanceType<typeof Input>>('versionField')
const codeField = useTemplateRef<InstanceType<typeof Input>>('codeField')
const list = useTemplateRef<HTMLElement>('list')
const pending = ref<'save' | 'delete'>()
const busy = computed(() => !!pending.value)
let retired = false
onScopeDispose(() => { retired = true })
const importing = ref(false)
const confirm = ref<'remove' | 'delete' | 'discard'>()
const feedback = ref<'saved' | 'deleted' | 'deleteFailed' | 'bankConflict' | 'bankFailed' | 'bankInUse' | 'bankFull'>()

// Server IDs are positive; negative keys belong to this dialog only.
type Draft = { data: BankInput; modified: boolean; current: number; editorId: number }
const drafts = reactive(new Map<number, Draft>())
let nextKey = -1
const key = ref(0)
function openDraft(id: number, data: BankInput, copy = false, editorId = id) {
  const original = JSON.stringify(data)
  const model = reactive(data)
  // Cache the comparison per bank, even when several large drafts are open.
  const modified = computed(() => copy || JSON.stringify(model) !== original)
  drafts.set(id, reactive({ data: model, modified, current: 0, editorId }))
  key.value = id
  feedback.value = undefined
}
function select(id: number) {
  if (busy.value) return
  if (drafts.has(id)) {
    key.value = id
    feedback.value = undefined
  } else {
    const bank = props.banks.find(b => b.id === id)
    if (bank) openDraft(id, bankInput(bank))
  }
}
function create(copy = false) {
  if (busy.value) return
  const data = copy ? { ...bankInput(form.value), version: '', revision: 0 } : newBank()
  if (!drafts.size || copy || key.value > 0 || changed.value) openDraft(nextKey--, data, copy)
  nextTick(() => (copy ? versionField : nameField).value?.focus())
}

const active = computed(() => drafts.get(key.value)!)
const form = computed(() => active.value.data)
const saved = computed(() => props.banks.find(b => b.id === key.value))
const question = computed(() => form.value.questions[active.value.current])
const dirty = computed(() => [...drafts.values()].some(d => d.modified))
const changed = computed(() => active.value.modified)
function hasDraft(id: number) {
  return !!drafts.get(id)?.modified
}
defineExpose({ busy, dirty, hasDraft })

if (props.banks.length) select(props.banks.find(b => b.id === props.initialId)?.id ?? props.banks[0].id)
else openDraft(nextKey--, newBank())

watch(() => props.initialId, id => {
  if (!id || id === key.value || changed.value || importing.value || confirm.value) return
  if (props.banks.some(b => b.id === id)) select(id)
})
watch(form, () => {
  if (!busy.value && changed.value) feedback.value = undefined
}, { deep: true })

const options = computed(() => {
  const items = props.banks.map(b => ({ value: b.id, label: bankLabel(b) }))
  for (const [id, d] of drafts) {
    if (id < 0) items.push({ value: id, label: d.data.name.trim() || tr('newDraft') + ' ' + -id })
  }
  return items.map(item => ({
    ...item, label: item.label + (drafts.get(item.value)?.modified ? ' · ' + tr('unsaved') : '')
  }))
})

const errors = computed(() => questionIssues(form.value.questions))
const validation = computed(() => {
  for (const field of ['name', 'category', 'version'] as const) {
    const issue = fieldIssue(field, form.value[field])
    if (issue) return tr('fixField', { field: tr(field), reason: issueText(field, issue) })
  }
  if (!form.value.questions.length || form.value.questions.length > maxQuestions) return tr('questionLimit')
  for (const [index, row] of errors.value.entries()) {
    for (const field of questionFields) {
      const issue = row[field]
      if (issue) return tr('fixQuestion', { row: index + 1, field: tr(field), reason: issueText(field, issue) })
    }
  }
  return ''
})
const canSave = computed(() => !busy.value && changed.value && !validation.value)
const status = computed(() => {
  if (feedback.value && feedback.value !== 'saved') return tr(feedback.value)
  if (changed.value) return validation.value || tr(saved.value ? 'bankImpact' : 'unsaved')
  return feedback.value ? tr(feedback.value) : ''
})
const failed = computed(() => feedback.value && !['saved', 'deleted'].includes(feedback.value))
const blank = computed(() => form.value.questions.length === 1 && questionFields.every(f => !form.value.questions[0][f].trim()))
const importBase = computed(() => blank.value ? [] : form.value.questions)

function selectQuestion(index: number, focusList = false) {
  active.value.current = Math.max(0, index)
  nextTick(() => {
    const current = list.value?.querySelector<HTMLButtonElement>('[aria-current="true"]')
    current?.scrollIntoView?.({ block: 'nearest' })
    if (focusList) current?.focus({ preventScroll: true })
    else codeField.value?.focus()
  })
}
function navigate(event: KeyboardEvent) {
  if (busy.value) return
  const last = form.value.questions.length - 1
  const current = active.value.current
  switch (event.key) {
    case 'ArrowUp': selectQuestion(Math.max(0, current - 1), true); break
    case 'ArrowDown': selectQuestion(Math.min(last, current + 1), true); break
    case 'Home': selectQuestion(0, true); break
    case 'End': selectQuestion(last, true); break
    default: return
  }
  event.preventDefault()
}
function append(questions: ProbeQuestion[]) {
  if (busy.value || questions.length + importBase.value.length > maxQuestions) return
  const index = importBase.value.length
  form.value.questions = [...importBase.value, ...questions]
  importing.value = false
  selectQuestion(index)
}

function resetCurrent(remaining: ProbeBank[]) {
  const previous = key.value
  drafts.delete(previous)
  if (remaining.length) select(remaining.find(b => b.id === previous)?.id ?? remaining[0].id)
  else if (drafts.size) select([...drafts.keys()][0])
  else create()
}

async function save() {
  if (!canSave.value || retired) return
  const id = key.value
  pending.value = 'save'
  feedback.value = undefined
  try {
    const result = await qualityAPI.saveBank(id < 0 ? null : id, bankInput(form.value))
    if (retired) return
    // Moving a new draft to its persisted ID must not replace the editors.
    const { current, editorId } = active.value
    drafts.delete(id)
    openDraft(result.id, bankInput(result), false, editorId)
    active.value.current = current
    emit('update', id < 0 ? [result, ...props.banks] : props.banks.map(b => b.id === id ? result : b))
    feedback.value = 'saved'
  } catch (error) {
    const failure = error as { status?: number; reason?: string }
    feedback.value = failure?.reason === 'PROBE_BANK_LIMIT' ? 'bankFull' : failure?.status === 409 ? 'bankConflict' : 'bankFailed'
  } finally {
    pending.value = undefined
  }
}

async function removeBank() {
  if (busy.value || !saved.value || retired) return
  pending.value = 'delete'
  const { id, revision } = saved.value
  try {
    await qualityAPI.removeBank(id, revision)
    if (retired) return
    const remaining = props.banks.filter(b => b.id !== id)
    pending.value = undefined
    resetCurrent(remaining)
    emit('update', remaining)
    feedback.value = 'deleted'
  } catch (error) {
    feedback.value = (error as { reason?: string })?.reason === 'PROBE_BANK_IN_USE' ? 'bankInUse' : 'deleteFailed'
  } finally {
    pending.value = undefined
  }
}
function confirmAction() {
  const action = confirm.value
  confirm.value = undefined
  if (busy.value) return
  if (action === 'remove') {
    form.value.questions.splice(active.value.current, 1)
    selectQuestion(Math.min(active.value.current, form.value.questions.length - 1))
  }
  if (action === 'discard') resetCurrent(props.banks)
  if (action === 'delete') void removeBank()
}
</script>

<template>
  <div class="probe-scroll min-h-0 flex-1 px-4 pb-4 sm:px-6">
    <div class="flex flex-wrap items-center gap-2 border-b border-default py-2.5">
      <Select :id="uid + '-picker'" :model-value="key" class="min-w-24 flex-1" :aria-label="tr('bank')"
        :options="options" :disabled="busy" @update:model-value="select(Number($event))" />
      <span class="text-xs text-muted max-sm:hidden">{{ saved ? tr('revision', { n: saved.revision }) : tr('draftOnly') }}</span>
      <button v-if="saved" type="button" class="btn btn-ghost btn-sm" :disabled="busy" :title="tr('copyBank')" :aria-label="tr('copyBank')" @click="create(true)">
        <Icon name="copy" size="sm" aria-hidden="true" /><span class="max-md:sr-only">{{ tr('copyBank') }}</span>
      </button>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="create()">
        <Icon name="plus" size="sm" aria-hidden="true" />{{ tr('newBank') }}
      </button>
    </div>
    <div :key="active.editorId" class="grid grid-cols-2 gap-3 border-b border-default py-3 sm:grid-cols-[2fr_1fr_1fr]">
      <Input :id="uid + '-name'" ref="nameField" v-model="form.name" class="col-span-2 min-w-0 sm:col-span-1"
        :label="tr('name')" :placeholder="tr('bankNameHint')" :disabled="busy" autocomplete="off" />
      <Input :id="uid + '-category'" v-model="form.category" class="min-w-0" :label="tr('category')"
        :placeholder="tr('optional')" :disabled="busy" autocomplete="off" />
      <Input :id="uid + '-version'" ref="versionField" v-model="form.version" class="min-w-0"
        :label="tr('version')" :disabled="busy" autocomplete="off" />
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2 py-2.5">
      <h4 class="flex items-center gap-2 font-medium text-highlighted">
        {{ tr('questions') }}<span class="text-xs font-normal tabular-nums text-muted">{{ form.questions.length }} / {{ maxQuestions }}</span>
      </h4>
      <div class="flex flex-wrap items-center gap-1">
        <button type="button" class="btn btn-ghost btn-sm" :disabled="busy || form.questions.length >= maxQuestions" @click="importing = true">
          <Icon name="clipboard" size="sm" aria-hidden="true" />{{ tr('paste') }}
        </button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || blank || form.questions.length >= maxQuestions" @click="append([emptyQuestion()])">
          <Icon name="plus" size="sm" aria-hidden="true" />{{ tr('addQuestion') }}
        </button>
      </div>
    </div>

    <div v-if="question" class="grid min-w-0 gap-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
      <ol ref="list" class="probe-list divide-y divide-default self-start overflow-y-auto rounded-[var(--su-control-radius)] border border-default"
        :aria-label="tr('questions')" @keydown="navigate">
        <li v-for="(item, index) in form.questions" :key="index">
          <button type="button" :aria-current="index === active.current" :tabindex="index === active.current ? 0 : -1"
            :disabled="busy" @click="selectQuestion(index)" class="flex w-full items-center gap-2 px-3 py-2.5 text-left text-[13px] hover:bg-muted">
            <span class="w-5 shrink-0 font-mono text-xs text-muted">{{ index + 1 }}</span>
            <span class="min-w-0 flex-1 truncate" :title="item.title">
              <span v-if="item.code" class="mr-1 font-mono text-xs text-muted">{{ item.code }}</span>
              {{ item.title || tr('untitled') }}
            </span>
            <Icon v-if="changed && Object.keys(errors[index]).length" name="exclamationCircle" size="sm" class="shrink-0 text-warning" aria-hidden="true" />
          </button>
        </li>
      </ol>
      <div :key="active.editorId + ':' + active.current" class="min-w-0 space-y-2.5">
        <div class="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] items-end gap-2">
          <Input :id="uid + '-code'" ref="codeField" v-model="question.code" class="min-w-0" :label="tr('code')" placeholder="Q1" :disabled="busy" autocomplete="off" />
          <Input :id="uid + '-title'" v-model="question.title" class="min-w-0" :label="tr('title')" :placeholder="tr('titleHint')" :disabled="busy" autocomplete="off" />
          <button type="button" class="btn btn-ghost btn-icon hover:text-error" :title="tr('removeQuestion')" :aria-label="tr('removeQuestion')"
            :disabled="busy" @click="confirm = 'remove'"><Icon name="trash" size="md" aria-hidden="true" /></button>
        </div>
        <TextArea :id="uid + '-prompt'" v-model="question.prompt" :label="tr('prompt')" :rows="3" :disabled="busy" />
        <TextArea :id="uid + '-answer'" v-model="question.answer" class="probe-answer" :label="tr('answer')" :rows="2" :hint="tr('answerHint')" :disabled="busy" />
      </div>
    </div>
    <p v-else class="py-6 text-center text-muted">{{ tr('questionLimit') }}</p>
  </div>

  <div class="flex flex-wrap items-center gap-2 border-t border-default px-4 py-3 sm:px-6">
    <button v-if="saved && !changed" type="button" class="btn btn-ghost btn-sm text-error" :disabled="busy" :aria-label="tr('deleteBank')" @click="confirm = 'delete'">
      <Icon name="trash" size="sm" aria-hidden="true" class="sm:hidden" /><span class="max-sm:sr-only">{{ tr('deleteBank') }}</span>
    </button>
    <button v-else-if="changed || (key < 0 && options.length > 1)" type="button" class="btn btn-ghost btn-sm"
      :disabled="busy" @click="confirm = 'discard'">{{ tr('discard') }}</button>
    <p class="flex-1 text-xs [overflow-wrap:anywhere]" :class="[failed ? 'text-error' : 'text-muted', status ? 'min-w-24 max-sm:order-last max-sm:basis-full' : '']"
      :role="failed ? 'alert' : 'status'">{{ status }}</p>
    <button v-if="canUse && saved && !changed" type="button" class="btn btn-primary" :disabled="busy" @click="emit('use', saved.id)">
      {{ tr('selectBank') }}
    </button>
    <button v-else type="button" class="btn btn-primary ml-auto" :disabled="!canSave"
      :aria-busy="pending === 'save'" :aria-label="pending === 'save' ? tr('saving') : undefined" @click="save">
      {{ tr('saveBank') }}
    </button>
  </div>

  <ProbeQuestionImport v-if="importing" :existing="importBase" @append="importing && append($event)" @cancel="importing = false" />
  <ConfirmDialog
    v-if="confirm" show danger
    :title="tr(confirm === 'delete' ? 'deleteBankTitle' : confirm === 'remove' ? 'removeTitle' : 'discardTitle')"
    :message="confirm === 'delete' && saved ? tr('deleteBankMessage', { name: bankLabel(saved) })
      : confirm === 'remove' ? tr('removeMessage', { name: question.title || tr('untitled') }) : tr('discardBank')"
    :confirm-text="tr(confirm === 'delete' ? 'deleteBank' : confirm === 'remove' ? 'removeQuestion' : 'discard')"
    :cancel-text="tr('cancel')" @cancel="confirm = undefined" @confirm="confirmAction"
  />
</template>

<style scoped>
.probe-answer :deep(textarea) { min-height: 3.625rem; }
.probe-list { max-height: 20rem; overscroll-behavior: contain; }
.probe-list [aria-current="true"] { background: var(--ui-bg-elevated); color: var(--ui-text-highlighted); font-weight: 500; }
@media (max-width: 639px) {
  .probe-list { max-height: 8rem; }
}
</style>
