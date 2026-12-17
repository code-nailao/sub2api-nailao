<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { invoicesAPI, type Header, type Order } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatHeaderMoney } from '../console/navigation'
import { useSupportModes } from '../console/supportModes'
import { useSupportAccess } from '../console/useSupportAccess'
import HeaderForm from './HeaderForm.vue'
import InvoiceAmount from './InvoiceAmount.vue'
import { estimateFeeCents } from './estimate/estimate'
import { useInvoiceI18n } from './messages'
import { useInvoiceTermsText } from './invoiceTermsText'
import { useInvoiceQuote } from './useInvoiceQuote'
import { money, validEmail } from './useInvoicePage'

const props = defineProps<{ orders: Order[], sum: string }>()
const show = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ submitted: [], reselect: [], minimum: [cents: number] }>()
const { t: copyText } = useInvoiceI18n()
const { termsText } = useInvoiceTermsText()
const app = useAppStore()
const { ticketMode } = useSupportModes()
const { mode, handleAccessError } = useSupportAccess()
const {
  quote, loading, error, changed, email, buyer, selected, categories, items, rates, chooseBuyer, select,
  customItem, amount, cents, maximum, validation, current, belowMinimum, edit, useAll, formatAmount, start, load, cancel
} = useInvoiceQuote(() => props.orders, copyText)
const note = ref('')
const editor = ref<'new' | 'edit'>()
const editingProfile = computed(() => {
  if (editor.value !== 'edit' || !buyer.value) return undefined
  const { preview_revision: _revision, ...profile } = buyer.value
  return profile
})
const busy = ref(false)
const confirmed = ref(false)
// While editing, show the same rounded estimate without replacing the form.
// Submission always requires the server quote for the exact input.
const fee = computed(() => {
  if (selected.value && !validation.value && cents.value !== undefined && quote.value?.amount_cents !== cents.value) {
    return estimateFeeCents(cents.value, selected.value.fee_bps ?? 0)
  }
  return selected.value?.fee_cents ?? 0
})
const available = computed(() => quote.value?.available_cents ?? 0)
const remaining = computed(() => available.value - fee.value)
const feeDue = computed(() => fee.value > 0)
const showFees = computed(() => feeDue.value || (selected.value?.fee_bps ?? 0) > 0)
const enough = computed(() => !feeDue.value || remaining.value >= 0)

// Invoice fees are debited from the site wallet at par. Keep the same
// denomination as the wallet, and show the invoice itself in CNY.
function credit(cents: number) {
  return formatHeaderMoney(cents / 100)
}

watch([buyer, selected, quote, loading, amount, customItem], () => { confirmed.value = false }, { flush: 'sync' })
watch(quote, result => {
  if (result) emit('minimum', result.minimum_amount_cents ?? 0)
})
const profiles = computed(() => (quote.value?.headers ?? []).map(h => ({
  value: h.id, label: h.name, tax: h.tax, kind: h.kind, preferred: h.is_default,
})))
const canSubmit = computed(() => mode.value === 'enabled' && !busy.value && !customItem.value && current.value && !belowMinimum.value &&
  !editor.value && !!quote.value?.request_id && !!buyer.value?.preview_revision && !!props.orders.length &&
  (!quote.value.options.length || !!selected.value) && enough.value && (!feeDue.value || confirmed.value))

watch(show, open => {
  if (!open) {
    cancel()
    confirmed.value = false
    return
  }
  editor.value = undefined
  note.value = ''
  void start()
})

function saved(header?: Header) {
  editor.value = undefined
  void load(header?.id)
}

async function submit() {
  if (!show.value || !canSubmit.value || !buyer.value || !quote.value) return
  if (email.value.trim() && !validEmail(email.value.trim())) {
    app.showError(copyText('invalidEmail'))
    return
  }
  busy.value = true
  try {
    await invoicesAPI.apply({
      ...(quote.value.max_amount_cents !== undefined ? { amount_cents: quote.value.amount_cents } : {}),
      header_id: buyer.value.id, order_ids: props.orders.map(o => o.id),
      preview_revision: buyer.value.preview_revision, request_id: quote.value.request_id,
      ...(feeDue.value ? { confirmed_fee: confirmed.value } : {}),
      ...(selected.value ? { rule_id: selected.value.rule_id } : {}),
      email: email.value.trim(), note: note.value.trim()
    })
    if (feeDue.value) void useAuthStore().refreshUser().catch(() => undefined)
    app.showSuccess(copyText('submitted'))
    emit('submitted')
  } catch (failure) {
    if (handleAccessError(failure)) return
    confirmed.value = false
    const { status, reason } = failure as { status?: number; reason?: string }
    if (reason === 'INVOICE_BELOW_MINIMUM') {
      app.showError(copyText('minimumChanged'))
      await load()
    } else if (reason === 'INVOICE_INSUFFICIENT_BALANCE') error.value = 'balanceChanged'
    else if (reason === 'INVOICE_ALREADY_SUBMITTED' || (feeDue.value && (!status || status >= 500))) {
      error.value = 'unknownResult'
    } else if (status === 409 || status === 404) error.value = 'quoteChanged'
    else app.showError(copyText('saveError'))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <BaseDialog :show="show" :title="copyText(editor === 'new' ? 'create' : editor === 'edit' ? 'editHeader' : 'preview')" width="wide"
    body-class="invoice-dialog iv-preview-body" @close="!busy && (show = false)">
    <HeaderForm v-if="editor" :initial="editingProfile" :first="!profiles.length" @busy="busy = $event" @cancel="editor = undefined" @saved="saved" />
    <form v-else id="invoice-preview" class="space-y-3.5 text-sm" :aria-busy="loading || busy" @submit.prevent="submit">
      <div v-if="loading && !quote" class="iv-quote-loading" aria-busy="true">
        <Skeleton v-for="(height, i) in [138, 88, 64, 64, 60, 172]" :key="i" :height="height + 'px'" class="animate-none" />
      </div>
      <div v-else-if="error" role="alert" class="flex flex-wrap items-center justify-between gap-2 py-3 text-sm">
        <p>{{ copyText(error) }}</p>
        <button v-if="error === 'noQuote'" type="button" class="iv-link"
          @click="show = false; emit('reselect')">{{ copyText('reselect') }}</button>
        <RouterLink v-else-if="error === 'unknownResult'" class="iv-link" to="/invoices/records"
          @click="show = false">{{ copyText('seeRecords') }}</RouterLink>
        <button v-else type="button" class="iv-link" @click="load()">{{ copyText('reloadQuote') }}</button>
      </div>
      <template v-else-if="quote">
        <InvoiceAmount :value="amount" :max="maximum" :cents="cents" :validation="validation"
          :minimum="quote.minimum_amount_cents" :below-minimum="belowMinimum" :disabled="busy" :lines="quote.lines"
          @edit="edit" @blur="formatAmount" @all="useAll" @add-orders="show = false" />
        <fieldset class="min-w-0 space-y-3" :disabled="busy">
          <div>
            <div class="flex items-baseline justify-between gap-2">
              <label for="iv-buyer" class="input-label">{{ copyText('headers') }}</label>
              <button type="button" class="iv-link inline-flex items-center gap-1 text-[13px]" :disabled="!current" @click="editor = 'new'">
                <Icon name="plus" size="sm" aria-hidden="true" />{{ copyText('create') }}
              </button>
            </div>
            <Select v-if="profiles.length" id="iv-buyer" :model-value="buyer?.id" :options="profiles"
              :aria-label="copyText('headers')" :disabled="busy" :searchable="profiles.length > 5" @update:model-value="chooseBuyer">
              <template #option="{ option, selected: active }">
                <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">
                  {{ option.label }}
                  <span class="block text-xs text-muted">{{ [copyText(String(option.kind)), option.tax].filter(Boolean).join(' · ') }}</span>
                </span>
                <span v-if="option.preferred" class="iv-tag mx-2">{{ copyText('default') }}</span>
                <Icon v-if="active" name="check" size="sm" aria-hidden="true" />
              </template>
            </Select>
            <p v-else class="flex h-9 items-center text-muted">{{ copyText('noHeaders') }}</p>
            <p v-if="buyer" class="mt-1 text-xs leading-5 text-muted [overflow-wrap:anywhere]">
              {{ buyer.kind === 'person' ? copyText('personalOnly') : [copyText('company'), buyer.tax].join(' · ') }}
              <button type="button" class="iv-link ml-2" :disabled="!current" @click="editor = 'edit'">{{ copyText('editHeader') }}</button>
            </p>
          </div>
          <p v-if="changed" class="text-sm text-warning" role="alert">{{ copyText('reviewAgain') }}</p>
          <div class="iv-choices">
            <template v-if="selected">
              <div>
                <label for="iv-category" class="input-label mb-1.5 block">{{ copyText('invoiceType') }}</label>
                <Select id="iv-category" :options="categories" :model-value="selected.category"
                  :aria-label="copyText('invoiceType')" :searchable="false" :disabled="busy"
                  @update:model-value="select('category', $event)" />
              </div>
              <div>
                <label for="iv-project" class="input-label mb-1.5 block">{{ termsText.item }}</label>
                <Select id="iv-project" :options="items" :model-value="customItem ? -1 : selected.item" :aria-label="termsText.item"
                  :searchable="items.length > 8" :disabled="busy" @update:model-value="select('item', $event)">
                  <template #option="{ option, selected: active }">
                    <span class="min-w-0 flex-1 whitespace-normal [overflow-wrap:anywhere]">{{ option.label }}</span>
                    <Icon v-if="active" name="check" size="sm" aria-hidden="true" />
                  </template>
                </Select>
              </div>
              <div>
                <label for="iv-rate" class="input-label mb-1.5 block">{{ copyText('vatFee') }}</label>
                <Select v-if="!customItem && rates.length > 1" id="iv-rate" :options="rates" :model-value="selected.rule_id"
                  :aria-label="copyText('vatFee')" :searchable="false" :disabled="busy"
                  @update:model-value="select('rule_id', $event)" />
                <output v-else id="iv-rate" class="iv-fixed-rate" :aria-label="copyText('vatFee')">
                  {{ customItem ? '—' : selected.category === 'normal' && !selected.show_tax_rate ? (selected.fee_bps ?? 0) / 100 + '%' : rates[0]?.label }}
                </output>
              </div>
            </template>
            <p v-else class="col-span-full text-xs text-muted">{{ copyText('previewHint') }}</p>
            <Input v-model="email" type="email" :label="copyText('optionalEmail')" :placeholder="copyText('optional')" :disabled="busy" />
            <label class="col-span-full block">
              <span class="input-label block">{{ copyText('noteOptional') }}</span>
              <textarea v-model="note" class="input mt-1.5 block h-[var(--su-control-height)] min-h-[var(--su-control-height)] resize-y"
                rows="1" maxlength="160" :placeholder="copyText('noteHint')" :disabled="busy" />
            </label>
          </div>
        </fieldset>
        <div v-if="customItem" class="iv-contact" role="status">
          <span>{{ copyText('requestCustom') }}</span>
          <RouterLink v-if="ticketMode === 'enabled'" class="iv-link" to="/tickets/new" target="_blank" rel="noopener">
            {{ copyText('contactAdmin') }} ↗
          </RouterLink>
          <span v-else-if="app.cachedPublicSettings?.contact_info">{{ app.cachedPublicSettings.contact_info }}</span>
        </div>
        <section v-else-if="showFees" class="iv-fee" :aria-label="copyText('estimateTitle')">
          <div class="iv-fee-heading">
            <h4 class="flex items-center gap-2 font-medium text-highlighted">
              <Icon name="creditCard" size="md" aria-hidden="true" />{{ copyText('estimateTitle') }}
            </h4>
            <span v-if="quote.processing_days" class="text-xs text-muted">{{ copyText('eta', { days: quote.processing_days }) }}</span>
          </div>
          <div id="iv-deduction" class="iv-payment-summary" aria-live="polite" aria-atomic="true">
            <div>
              <span>{{ copyText('fee') }} · {{ (selected?.fee_bps ?? 0) / 100 }}%</span>
              <span class="font-medium text-default">{{ validation ? '—' : money(fee) }}</span>
            </div>
            <div class="iv-exchange">
              <span>{{ copyText('conversion') }}</span>
              <span class="iv-parity">{{ copyText('creditParity') }}</span>
            </div>
            <div class="iv-debit">
              <span>{{ copyText('debit') }}</span>
              <strong class="text-base font-semibold text-primary">{{ validation ? '—' : feeDue ? '−' + credit(fee) : credit(0) }}</strong>
            </div>
            <div class="iv-balance">
              <span>{{ copyText('availableNow') }}</span>
              <span>
                {{ credit(available) }}
                <template v-if="enough && !validation">
                  <span class="mx-1" aria-hidden="true">→</span><span class="sr-only">{{ copyText('afterFee') }}</span>
                  <span class="font-medium text-default">{{ credit(remaining) }}</span>
                </template>
              </span>
            </div>
          </div>
          <p v-if="!enough && !validation" role="alert" class="mt-2 flex flex-wrap justify-between gap-1 text-error">
            <span>{{ copyText('insufficient', { amount: credit(-remaining) }) }}</span>
            <button type="button" class="iv-link" :disabled="loading || busy" @click="load()">{{ copyText('refreshBalance') }}</button>
          </p>
          <p v-else class="mt-2 text-xs leading-5 text-muted">{{ copyText(feeDue ? 'feeRefund' : 'noDebit') }}</p>
        </section>
        <div v-else class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
          <span>{{ copyText('noDebit') }}</span>
          <span v-if="quote.processing_days">{{ copyText('eta', { days: quote.processing_days }) }}</span>
        </div>
      </template>
    </form>
    <template v-if="!editor" #footer>
      <div class="iv-preview-actions">
        <label v-if="!customItem && feeDue && enough && !error" class="iv-consent">
          <input v-model="confirmed" id="invoice-fee-confirm" type="checkbox"
            :disabled="busy || !current || belowMinimum" required form="invoice-preview" aria-describedby="iv-deduction" />
          <span>{{ copyText('feeConsent') }} <b class="font-semibold tabular-nums text-highlighted">{{ validation ? '—' : credit(fee) }}</b></span>
        </label>
        <div class="ml-auto flex items-center gap-2">
          <button class="btn btn-secondary" :disabled="busy" @click="show = false">{{ copyText('cancel') }}</button>
          <button class="btn btn-primary" type="submit" form="invoice-preview" :disabled="!canSubmit">
            {{ copyText(!customItem && feeDue ? 'confirmCharge' : 'submit') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<style>
.modal-content:has(.iv-preview-body) { max-width: 42rem; max-height: calc(100dvh - 32px); }
.modal-content:has(.iv-preview-body #invoice-preview) :is(.modal-footer, .modal-header) { padding-block: 12px; }
.modal-content:has(.iv-preview-body :is(.iv-quote-loading, .iv-fee, .iv-contact)) { height: min(834px, calc(100dvh - 32px)); }
/* Keep both edges aligned when expanded order details first require scrolling. */
.modal-body.iv-preview-body {
  overscroll-behavior: contain;
  scrollbar-gutter: stable both-edges;
  padding-inline: 16px;
}
@media (max-width: 639px) {
  .modal-body.iv-preview-body { padding-inline: 12px; }
}
@supports not (scrollbar-gutter: stable both-edges) {
  .modal-body.iv-preview-body { overflow-y: scroll; }
}
.iv-preview-body #invoice-preview .input-label { margin-bottom: 6px; }
.iv-quote-loading { display: grid; gap: 14px; }
.iv-choices { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 16px; }
.iv-choices > * { min-width: 0; }
.iv-fixed-rate, .iv-contact {
  display: flex; align-items: center; border: 1px solid var(--ui-border);
  background: var(--ui-bg-muted); border-radius: var(--su-control-radius);
  min-height: var(--su-control-height); padding-inline: 12px;
}
.iv-fixed-rate { font-variant-numeric: tabular-nums; font-weight: 500; }
.iv-contact { flex-wrap: wrap; gap: 8px; justify-content: space-between; font-size: 13px; padding-block: 12px; overflow-wrap: anywhere; }
.iv-choices textarea.input { padding-block: 7px; field-sizing: content; max-height: 5.5rem; }
.iv-fee {
  border: 1px solid var(--ui-border);
  border-radius: var(--su-panel-radius);
  background: var(--ui-bg-muted);
  font-size: 13px;
  padding: 13px 16px 12px;
}
.iv-fee-heading, .iv-payment-summary > div, .iv-preview-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px 12px;
  flex-wrap: wrap;
}
.iv-fee-heading { font-size: 14px; margin-bottom: 9px; }
.iv-payment-summary {
  display: grid;
  gap: 4px;
  color: var(--ui-text-muted);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
  line-height: 1.25rem;
}
.iv-payment-summary > div > :last-child { margin-inline-start: auto; text-align: end; }
.iv-debit { color: var(--ui-text-highlighted); font-weight: 500; margin-top: 5px; padding-top: 9px; border-top: 1px solid var(--ui-border); }
.iv-preview-actions { width: 100%; font-size: 13px; row-gap: 10px; }
.iv-consent { display: flex; align-items: flex-start; gap: 8px; line-height: 1.25rem; cursor: pointer; }
.iv-consent input { width: 16px; height: 16px; margin: 2px 0 0; flex-shrink: 0; }
@media (min-width: 640px) and (max-height: 853px) {
  .modal-content:has(.iv-preview-body #invoice-preview) :is(.modal-header, .modal-body, .modal-footer) { padding-block: 10px; }
  .iv-preview-body .iv-fee { padding-block: 10px; }
  .iv-preview-body #invoice-preview > :not(:last-child) { margin-bottom: 10px; }
  .iv-preview-body .iv-choices { row-gap: 9px; }
  .iv-preview-body .iv-payment-summary { gap: 3px; }
  .iv-preview-body .iv-debit { margin-top: 3px; padding-top: 5px; }
  .iv-preview-body .iv-fee-heading { margin-bottom: 6px; }
  .iv-preview-body .iv-fee > p { margin-top: 5px; }
}
@media (max-width: 539px) {
  .iv-choices { grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .iv-fee { padding: 12px; }
  .iv-payment-summary { font-size: 12px; }
  .iv-quote-loading { min-height: 45rem; }
  .modal-content:has(.iv-preview-body :is(.iv-quote-loading, .iv-fee, .iv-contact)) { height: calc(100dvh - 24px); max-height: calc(100dvh - 24px); }
}
</style>
