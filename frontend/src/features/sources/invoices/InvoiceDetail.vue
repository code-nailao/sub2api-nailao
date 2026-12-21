<script setup lang="ts">
import { computed, nextTick, onDeactivated, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { invoiceFileFormat, invoicePictureMaxMiB, invoiceSelection, invoicesAPI, needsInvoiceOriginal, type Invoice } from '@/api/invoices'
import Input from '@/components/common/Input.vue'
import AdminRequesterCard from '@/features/sources/console/AdminRequesterCard.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import InvoiceAllocationList from './InvoiceAllocationList.vue'
import InvoiceFiles from './InvoiceFiles.vue'
import InvoiceProgressPanel from './InvoiceProgressPanel.vue'
import InvoicePictureGallery from './InvoicePictureGallery.vue'
import InvoiceReworkHistory from './InvoiceReworkHistory.vue'
import { getInvoiceStage, useInvoiceProgress } from './invoiceProgress'
import InvoiceTermsSummary from './InvoiceTermsSummary.vue'
import { feeCents, useInvoiceTermsText } from './invoiceTermsText'
import { useInvoiceI18n } from './messages'
import { money } from './useInvoicePage'
import './invoices.css'

const props = defineProps<{ record: Invoice, admin: boolean }>()
const emit = defineEmits<{ close: [refresh: boolean], reopened: [record: Invoice] }>()
const { t: copyText, locale } = useInvoiceI18n()
const { stageLabel } = useInvoiceProgress(locale)
const { termsText } = useInvoiceTermsText()
const app = useAppStore()
const pending = computed(() => props.admin && props.record.status === 'pending')
const stage = computed(() => getInvoiceStage(props.record))
// Reopening starts a new delivery round, never a new charge or a refundable application.
const registering = computed(() => pending.value || (
  props.admin && props.record.status === 'issued' && !!props.record.rework_id && props.record.reworking === true
  && (stage.value === 'unprocessed' || stage.value === 'processing')
))
// Old servers do not advertise finance handoff and retain the direct review form.
const canHandoff = computed(() => registering.value && props.record.stage === 'unprocessed')
const processing = computed(() => pending.value && stage.value === 'processing')
const canReopen = computed(() => props.admin && props.record.status === 'issued' &&
  props.record.stage === 'delivered' && stage.value === 'delivered' && !props.record.reworking)
const reopening = ref(false)
const reworkReason = ref('')
const reworkField = ref<HTMLTextAreaElement>()
const reopenButton = ref<HTMLButtonElement>()
const refreshController = new AbortController()
onScopeDispose(() => refreshController.abort())
const direct = ref(false)
const confirmedNotIssued = ref(false)
const decisionForm = ref<HTMLFormElement>()
const editable = computed(() => pending.value || (props.admin && props.record.status === 'issued'))
const files = shallowRef<File[]>([])
const filePicker = ref<InstanceType<typeof InvoiceFiles>>()
const selection = computed(() => invoiceSelection(files.value))
const missingOriginal = computed(() => needsInvoiceOriginal(props.record, files.value))
const picturesOnly = computed(() => selection.value.pictures.length > 0 && !selection.value.originals.length)
const replacingPictures = computed(() => !!props.record.pictures?.length && selection.value.pictures.length > 0)
const fileError = ref('')
const saveError = ref('')
const replacementConfirmed = ref(false)
const replacements = computed(() => (props.record.attachments ?? [])
  .filter(current => files.value.some(file => invoiceFileFormat(file) === current.format))
  .map(current => current.format.toUpperCase()))
const replacementNotice = computed(() => [
  replacements.value.length ? copyText('confirmReplace', { formats: replacements.value.join(' / ') }) : '',
  replacingPictures.value ? copyText('pictureConfirm') : ''
].filter(Boolean).join(' '))
watch(files, () => { replacementConfirmed.value = false }, { flush: 'sync' })
const reject = ref(false)
const refundNotice = computed(() => {
  const fee = feeCents(props.record.terms)
  if (!pending.value || !reject.value || !fee) return ''
  return termsText.value.rejectFee(money(props.record.amount_cents), money(fee))
})
const needsTermsConfirmation = computed(() => registering.value && !!props.record.terms && !reject.value)
const termsConfirmed = ref(false)
watch([() => props.record, needsTermsConfirmation], () => { termsConfirmed.value = false })
const number = ref(props.record.number || '')
const reason = ref('')
const busy = ref(false)
const locked = computed(() => busy.value || ['conflict', 'financeUnknown', 'reworkUnknown'].includes(saveError.value))
const showForm = computed(() => !reopening.value && editable.value && (!canHandoff.value || direct.value || reject.value))
const firstDelivery = computed(() => props.record.stage === 'awaiting_delivery' || (registering.value && !!props.record.stage))
const canStartRework = computed(() => canReopen.value && reopening.value && !locked.value &&
  !!reworkReason.value.trim() && [...reworkReason.value.trim()].length <= 160 && !files.value.length)
const canSubmit = computed(() => {
  if (!showForm.value || locked.value) return false
  if (reject.value) return pending.value && !!reason.value.trim() && (!processing.value || confirmedNotIssued.value)
  if (needsTermsConfirmation.value && !termsConfirmed.value) return false
  return !!number.value.trim() && !fileError.value && !missingOriginal.value && (registering.value || files.value.length > 0)
    && (!replacementNotice.value || replacementConfirmed.value)
})
const submitLabel = computed(() => {
  if (reject.value) return 'confirmReject'
  if (busy.value && files.value.length) return 'uploading'
  if (picturesOnly.value) return missingOriginal.value ? 'deliveryLabel' : 'savePictures'
  if (firstDelivery.value && files.value.length) return 'deliveryLabel'
  if (registering.value) return files.value.length ? 'issueWithFiles' : 'numberOnly'
  return replacements.value.length ? 'replaceFiles' : 'addFiles'
})
const fields = computed(() => {
  const r = props.record
  const h = r.header
  const lastFile = r.attachments?.map(file => file.created_at).sort().at(-1)
  return [
    ['created', formatDateTimeToMinute(r.created_at, locale.value)], ['name', h.name], ['kind', copyText(h.kind)],
    ['tax', h.tax], ['address', h.address], ['phone', h.phone], ['bank', h.bank], ['account', h.account],
    ['email', r.email?.trim() || termsText.value.noEmail], ['note', r.note],
    ['orderIds', r.lines?.length ? '' : r.order_ids.join(', ')],
    ['number', r.number],
    [r.status === 'rejected' ? 'rejectedAt' : 'numberAt', r.reviewed_at && (r.number || r.status === 'rejected')
      ? formatDateTimeToMinute(r.reviewed_at, locale.value) : ''],
    ['deliveredAt', lastFile ? formatDateTimeToMinute(lastFile, locale.value) : ''], ['reason', r.reason]
  ].filter(([, value]) => value)
})

function close() {
  if (!busy.value) emit('close', locked.value)
}

// A teleported dialog otherwise outlives the cached list when navigating back to orders.
onDeactivated(close)
defineExpose({ close, busy })

async function showDecision(rejecting: boolean) {
  if (locked.value) return
  saveError.value = ''
  confirmedNotIssued.value = false
  if (rejecting) reject.value = !reject.value
  else direct.value = !direct.value
  await nextTick()
  const target = decisionForm.value?.querySelector<HTMLElement>('textarea, input:not([type="hidden"])')
  target?.focus({ preventScroll: true })
  target?.scrollIntoView?.({ block: 'nearest' })
}

async function handoff() {
  if (!canHandoff.value || showForm.value || locked.value) return
  busy.value = true
  try {
    await invoicesAPI.markFinanceSent(props.record.id, props.record.rework_id)
    app.showSuccess(copyText('financeSent'))
    emit('close', true)
  } catch (error) {
    saveError.value = (error as { status?: number })?.status === 409 ? 'conflict' : 'financeUnknown'
  } finally {
    busy.value = false
  }
}

async function toggleReopen() {
  if (locked.value || !canReopen.value || files.value.length) return
  saveError.value = ''
  reopening.value = !reopening.value
  await nextTick()
  const target = reopening.value ? reworkField.value : reopenButton.value
  target?.focus({ preventScroll: true })
  target?.scrollIntoView?.({ block: 'nearest' })
}

async function reopen() {
  if (!canStartRework.value) return
  busy.value = true
  try {
    const row = props.record
    const round = await invoicesAPI.reopen(row, reworkReason.value)
    // A delivery may disappear from the active filter. Stay in this dialog and
    // resume from the server's new round, without guessing at an updated record.
    const { signal } = refreshController
    const fresh = await invoicesAPI.record(row.id, true, signal).catch(() => undefined)
    if (signal.aborted) return
    if (fresh?.id === row.id && fresh.rework_id === round && fresh.reworking && fresh.stage === 'unprocessed') {
      app.showSuccess(copyText('reworkSaved'))
      emit('reopened', fresh)
    } else {
      app.showInfo(copyText('reworkRefresh'))
      emit('close', true)
    }
  } catch (error) {
    saveError.value = (error as { status?: number })?.status === 409 ? 'conflict' : 'reworkUnknown'
  } finally {
    busy.value = false
  }
}

async function decide() {
  const row = props.record
  if (!canSubmit.value) return
  if (!reject.value && [...number.value.trim()].length > 64) {
    app.showError(copyText('tooLong', { count: 64 }))
    return
  }
  const upload = !reject.value && files.value.length > 0
  busy.value = true
  saveError.value = ''
  try {
    if (upload) {
      if (needsTermsConfirmation.value) await invoicesAPI.uploadAttachments(row, number.value, files.value, true)
      else await invoicesAPI.uploadAttachments(row, number.value, files.value)
    } else if (reject.value) {
      await invoicesAPI.decide(row.id, {
        status: 'rejected', reason: reason.value.trim(), number: '',
        ...(processing.value ? { confirmed_not_issued: true } : {})
      })
    } else {
      await invoicesAPI.decide(row.id, {
        status: 'issued', number: number.value.trim(), reason: '',
        ...(row.rework_id ? { rework_id: row.rework_id } : {}),
        ...(needsTermsConfirmation.value ? { confirmed_terms: true } : {})
      })
    }
    app.showSuccess(copyText(upload ? (firstDelivery.value ? 'deliverySaved' : picturesOnly.value ? 'pictureSaved' : 'uploaded')
      : reject.value ? 'updated' : 'numberSaved'))
    files.value = []
    emit('close', true)
  } catch (error) {
    const { status, reason: cause } = (error ?? {}) as { status?: number; reason?: string }
    if (status === 409 || cause === 'INVOICE_NOT_ISSUED_CONFIRMATION_REQUIRED') saveError.value = 'conflict'
    else if (status === 401) saveError.value = 'sessionExpired'
    else if (upload && cause === 'INVOICE_PICTURE_RESOLUTION') saveError.value = 'pictureResolution'
    else if (upload && status === 413 && selection.value.pictures.length) saveError.value = 'deliveryTooLarge'
    else if (upload && (status === 400 || status === 413)) saveError.value = selection.value.pictures.length ? 'pictureFailed' : 'invalidFiles'
    else if (upload && status === 503) saveError.value = 'fileUnavailable'
    else saveError.value = upload ? 'uploadError' : 'saveError'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex min-h-0 flex-col" @paste="filePicker?.paste($event)">
    <div class="invoice-dialog min-h-0 flex-1 space-y-4 overflow-y-auto px-4 py-3 text-sm sm:px-6 sm:py-4">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-default pb-3">
        <span>#{{ record.id }}</span>
        <span class="iv-state" :class="'iv-' + stage">{{ stageLabel(stage, admin) }}</span>
        <div class="ml-auto flex flex-wrap items-baseline justify-end gap-x-2">
          <span v-if="record.terms" class="text-xs text-muted">{{ copyText('taxIncluded') }}</span>
          <strong class="text-lg tabular-nums text-highlighted">{{ money(record.amount_cents) }}</strong>
        </div>
      </div>
      <InvoiceProgressPanel :record="record" :admin="admin" :disabled="locked || reject" />
      <form v-if="reopening" id="invoice-reopen" class="space-y-2 border-y border-default py-4" @submit.prevent="reopen">
        <label class="block">
          <span class="input-label flex flex-wrap items-baseline justify-between gap-1">
            {{ copyText('reworkReason') }}
            <span class="text-xs font-normal text-muted">{{ copyText('internal') }}</span>
          </span>
          <textarea ref="reworkField" v-model="reworkReason" class="input block" :disabled="locked"
            :placeholder="copyText('reworkPlaceholder')" rows="3" maxlength="160" required aria-describedby="invoice-rework-hint"></textarea>
        </label>
        <p id="invoice-rework-hint" class="text-xs leading-5 text-muted">{{ copyText('reworkHint') }}</p>
      </form>
      <InvoiceReworkHistory v-if="admin && record.rework_id" :record="record" />
      <AdminRequesterCard v-if="admin && record.user_id" :user-id="record.user_id" :title="copyText('applicant')" compact />
      <form v-if="showForm" id="invoice-decision" ref="decisionForm" class="space-y-3 border-t border-default pt-4" @submit.prevent="decide">
        <label v-if="reject" class="block">
          <span class="input-label">{{ copyText('reason') }}</span>
          <textarea v-model="reason" :disabled="busy" class="input block" rows="3" maxlength="160" required></textarea>
        </label>
        <label v-if="reject && processing" class="flex cursor-pointer items-start gap-2 text-sm">
          <input v-model="confirmedNotIssued" type="checkbox" required :disabled="locked" />
          {{ copyText('unissuedCheck') }}
        </label>
        <template v-if="!reject">
          <Input v-if="registering" v-model="number" :label="copyText('number')" :disabled="busy" required
            autocomplete="off" @keydown.enter.prevent />
          <p v-if="registering && record.reworking" class="text-xs leading-5 text-muted">{{ copyText('reworkNumberHint') }}</p>
          <label v-if="needsTermsConfirmation" class="flex cursor-pointer items-center gap-2 text-default">
            <input v-model="termsConfirmed" type="checkbox" :disabled="locked" required />
            {{ termsText.confirm }}
          </label>
          <InvoiceFiles ref="filePicker" v-model="files" v-model:error="fileError" :invoice="record" :admin="admin"
            :disabled="locked" />
          <div class="iv-file-hint">
            <p v-if="fileError" role="alert" class="flex w-full items-center justify-between gap-2 text-error">
              {{ copyText(fileError, { limit: invoicePictureMaxMiB }) }}
              <button type="button" class="iv-link shrink-0" @click="fileError = ''">{{ copyText('dismiss') }}</button>
            </p>
            <p v-else-if="missingOriginal" role="alert" class="text-error">{{ copyText('pictureRequired') }}</p>
            <label v-else-if="replacementNotice" class="flex cursor-pointer items-center gap-2 text-default">
              <input v-model="replacementConfirmed" type="checkbox" :disabled="busy" />
              {{ replacementNotice }}
            </label>
            <p v-else-if="picturesOnly">{{ copyText('pictureOnly') }}</p>
            <p v-else>{{ copyText(registering ? 'offline' : 'keepFiles') }}</p>
          </div>
        </template>
      </form>
      <InvoiceFiles v-if="!admin && (stage === 'delivered' || (stage === 'awaiting_delivery' && !record.reworking))" :invoice="record" :admin="false" />
      <InvoicePictureGallery v-if="stage === 'delivered' && !record.reworking && record.pictures?.length"
        :invoice-id="record.id" :pictures="record.pictures" :admin="admin" :disabled="locked" />
      <InvoiceTermsSummary v-if="record.terms" :terms="record.terms" :status="record.status" :admin="admin" />
      <dl class="grid grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-3 gap-y-2 sm:gap-x-5">
        <template v-for="[key, value] in fields" :key="key">
          <dt class="text-muted [overflow-wrap:anywhere]">{{ copyText(key) }}</dt>
          <dd class="whitespace-pre-wrap [overflow-wrap:anywhere]">{{ value }}</dd>
        </template>
      </dl>
      <InvoiceAllocationList v-if="record.lines?.length" :lines="record.lines" :status="record.status" />
    </div>
    <div v-if="editable" class="modal-footer border-default">
      <div class="min-w-0 w-full">
        <p v-if="refundNotice" id="invoice-refund" role="status"
          class="mb-2 text-sm leading-5 tabular-nums text-default [overflow-wrap:anywhere]">{{ refundNotice }}</p>
        <p v-if="saveError" role="alert" class="mb-2 text-xs leading-5 text-error">{{ copyText(saveError) }}</p>
        <div v-if="reopening" class="iv-review-actions flex flex-wrap items-center justify-between gap-2">
          <button type="button" class="btn btn-secondary" :disabled="locked" @click="toggleReopen">{{ copyText('back') }}</button>
          <button type="submit" form="invoice-reopen" class="btn btn-primary iv-submit" :disabled="!canStartRework"
            :aria-busy="busy">{{ copyText('startRework') }}</button>
        </div>
        <div v-else class="iv-review-actions flex flex-wrap items-center justify-between gap-2">
          <button v-if="canHandoff && direct && !reject" type="button" class="btn btn-secondary"
            :disabled="locked" @click="showDecision(false)">{{ copyText('confirmReset') }}</button>
          <button v-else-if="pending" type="button" class="btn btn-secondary" :disabled="locked"
            @click="showDecision(true)">
            {{ copyText(reject ? 'back' : 'reject') }}
          </button>
          <button v-else-if="canReopen && !files.length" ref="reopenButton" type="button" class="btn btn-secondary"
            :disabled="locked" @click="toggleReopen">{{ copyText('reopen') }}</button>
          <button v-else type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{ copyText('cancel') }}</button>
          <template v-if="!showForm">
            <button type="button" class="iv-link ml-auto px-1 py-2" :disabled="locked"
              @click="showDecision(false)">{{ copyText('directIssue') }}</button>
            <button type="button" class="btn btn-primary iv-submit" :disabled="locked"
              @click="handoff" :aria-busy="busy">{{ copyText('financeHandoff') }}</button>
          </template>
          <button v-else type="submit" form="invoice-decision" class="btn iv-submit" :class="reject ? 'btn-danger' : 'btn-primary'"
            :disabled="!canSubmit" :aria-busy="busy" :aria-describedby="refundNotice ? 'invoice-refund' : undefined">
            {{ copyText(submitLabel) }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
