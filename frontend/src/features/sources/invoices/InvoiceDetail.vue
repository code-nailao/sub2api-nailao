<script setup lang="ts">
import { computed, onDeactivated, ref, shallowRef, watch } from 'vue'
import { invoiceFileFormat, invoicesAPI, type Invoice } from '@/api/invoices'
import Input from '@/components/common/Input.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import InvoiceAllocationList from './InvoiceAllocationList.vue'
import InvoiceFiles from './InvoiceFiles.vue'
import InvoiceTermsSummary from './InvoiceTermsSummary.vue'
import { feeCents, useInvoiceTermsText } from './invoiceTermsText'
import { useInvoiceI18n } from './messages'
import { money } from './useInvoicePage'
import './invoices.css'

const props = defineProps<{ record: Invoice, admin: boolean }>()
const emit = defineEmits<{ close: [refresh: boolean] }>()
const { t: copyText, locale } = useInvoiceI18n()
const { termsText } = useInvoiceTermsText()
const app = useAppStore()
const pending = computed(() => props.admin && props.record.status === 'pending')
const editable = computed(() => pending.value || (props.admin && props.record.status === 'issued'))
const files = shallowRef<File[]>([])
const fileError = ref('')
const saveError = ref('')
const replacementConfirmed = ref(false)
const replacements = computed(() => (props.record.attachments ?? [])
  .filter(current => files.value.some(file => invoiceFileFormat(file) === current.format))
  .map(current => current.format.toUpperCase()))
watch(files, () => { replacementConfirmed.value = false }, { flush: 'sync' })
const reject = ref(false)
const refundNotice = computed(() => {
  const fee = feeCents(props.record.terms)
  if (!pending.value || !reject.value || !fee) return ''
  return termsText.value.rejectFee(money(props.record.amount_cents), money(fee))
})
const needsTermsConfirmation = computed(() => pending.value && !!props.record.terms && !reject.value)
const termsConfirmed = ref(false)
watch([() => props.record, needsTermsConfirmation], () => { termsConfirmed.value = false })
const number = ref(props.record.number || '')
const reason = ref('')
const busy = ref(false)
const canSubmit = computed(() => {
  if (!editable.value || busy.value || saveError.value === 'conflict') return false
  if (reject.value) return pending.value && !!reason.value.trim()
  if (needsTermsConfirmation.value && !termsConfirmed.value) return false
  return !!number.value.trim() && !fileError.value && (pending.value || files.value.length > 0)
    && (!replacements.value.length || replacementConfirmed.value)
})
const submitLabel = computed(() => {
  if (reject.value) return 'confirmReject'
  if (busy.value && files.value.length) return 'uploading'
  if (pending.value) return files.value.length ? 'issueWithFiles' : 'numberOnly'
  return replacements.value.length ? 'replaceFiles' : 'addFiles'
})
const fields = computed(() => {
  const r = props.record
  const h = r.header
  return [
    ['created', formatDateTimeToMinute(r.created_at, locale.value)], ['name', h.name], ['kind', copyText(h.kind)],
    ['tax', h.tax], ['address', h.address], ['phone', h.phone], ['bank', h.bank], ['account', h.account],
    ['email', r.email?.trim() || termsText.value.noEmail], ['note', r.note],
    ['orderIds', r.lines?.length ? '' : r.order_ids.join(', ')],
    ['number', r.number], ['reason', r.reason]
  ].filter(([, value]) => value)
})

function close() {
  if (!busy.value) emit('close', saveError.value === 'conflict')
}

// A teleported dialog otherwise outlives the cached list when navigating back to orders.
onDeactivated(close)
defineExpose({ close, busy })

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
      await invoicesAPI.decide(row.id, { status: 'rejected', reason: reason.value.trim(), number: '' })
    } else {
      await invoicesAPI.decide(row.id, {
        status: 'issued', number: number.value.trim(), reason: '',
        ...(needsTermsConfirmation.value ? { confirmed_terms: true } : {})
      })
    }
    files.value = []
    app.showSuccess(copyText(upload ? 'uploaded' : 'updated'))
    emit('close', true)
  } catch (error) {
    const status = (error as { status?: number })?.status
    if (status === 409) saveError.value = 'conflict'
    else if (status === 401) saveError.value = 'sessionExpired'
    else if (upload && (status === 400 || status === 413)) saveError.value = 'invalidFiles'
    else if (upload && status === 503) saveError.value = 'fileUnavailable'
    else saveError.value = upload ? 'uploadError' : 'saveError'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex min-h-0 flex-col">
    <div class="invoice-dialog min-h-0 flex-1 space-y-4 overflow-y-auto px-4 py-3 text-sm sm:px-6 sm:py-4">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-default pb-3">
        <span>#{{ record.id }}</span>
        <span class="iv-state" :class="'iv-' + record.status">{{ copyText(record.status) }}</span>
        <div class="ml-auto flex flex-wrap items-baseline justify-end gap-x-2">
          <span v-if="record.terms" class="text-xs text-muted">{{ copyText('taxIncluded') }}</span>
          <strong class="text-lg tabular-nums text-highlighted">{{ money(record.amount_cents) }}</strong>
        </div>
      </div>
      <InvoiceFiles v-if="!admin && record.status === 'issued'" :invoice="record" :admin="false" />
      <InvoiceTermsSummary v-if="record.terms" :terms="record.terms" :status="record.status" :admin="admin" />
      <dl class="grid grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-3 gap-y-2 sm:gap-x-5">
        <template v-for="[key, value] in fields" :key="key">
          <dt class="text-muted [overflow-wrap:anywhere]">{{ copyText(key) }}</dt>
          <dd class="whitespace-pre-wrap [overflow-wrap:anywhere]">{{ value }}</dd>
        </template>
      </dl>
      <InvoiceAllocationList v-if="record.lines?.length" :lines="record.lines" :status="record.status" />
      <form v-if="editable" id="invoice-decision" class="space-y-3 border-t border-default pt-4" @submit.prevent="decide">
        <label v-if="reject" class="block">
          <span class="input-label">{{ copyText('reason') }}</span>
          <textarea v-model="reason" :disabled="busy" class="input block" rows="3" maxlength="160" required></textarea>
        </label>
        <template v-else>
          <Input v-if="pending" v-model="number" :label="copyText('number')" :disabled="busy" required
            autocomplete="off" @keydown.enter.prevent />
          <label v-if="needsTermsConfirmation" class="flex cursor-pointer items-center gap-2 text-default">
            <input v-model="termsConfirmed" type="checkbox" :disabled="busy || saveError === 'conflict'" required />
            {{ termsText.confirm }}
          </label>
          <InvoiceFiles v-model="files" v-model:error="fileError" :invoice="record" :admin="admin"
            :disabled="busy || saveError === 'conflict'" />
          <div class="iv-file-hint">
            <p v-if="fileError" role="alert" class="flex w-full items-center justify-between gap-2 text-error">
              {{ copyText(fileError) }}
              <button type="button" class="iv-link shrink-0" @click="fileError = ''">{{ copyText('dismiss') }}</button>
            </p>
            <label v-else-if="replacements.length" class="flex cursor-pointer items-center gap-2 text-default">
              <input v-model="replacementConfirmed" type="checkbox" :disabled="busy" />
              {{ copyText('confirmReplace', { formats: replacements.join(' / ') }) }}
            </label>
            <p v-else>{{ copyText(pending ? 'offline' : 'keepFiles') }}</p>
          </div>
        </template>
      </form>
    </div>
    <div v-if="editable" class="modal-footer border-default">
      <div class="min-w-0 w-full">
        <p v-if="refundNotice" id="invoice-refund" role="status"
          class="mb-2 text-sm leading-5 tabular-nums text-default [overflow-wrap:anywhere]">{{ refundNotice }}</p>
        <p v-if="saveError" role="alert" class="mb-2 text-xs leading-5 text-error">{{ copyText(saveError) }}</p>
        <div class="flex items-center justify-between gap-2">
          <button v-if="pending" type="button" class="btn btn-secondary" :disabled="busy || saveError === 'conflict'"
            @click="reject = !reject; saveError = ''">
            {{ copyText(reject ? 'back' : 'reject') }}
          </button>
          <button v-else type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{ copyText('cancel') }}</button>
          <button type="submit" form="invoice-decision" class="btn iv-submit" :class="reject ? 'btn-danger' : 'btn-primary'"
            :disabled="!canSubmit" :aria-busy="busy" :aria-describedby="refundNotice ? 'invoice-refund' : undefined">
            {{ copyText(submitLabel) }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
