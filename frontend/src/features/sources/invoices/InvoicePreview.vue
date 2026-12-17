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
import { useSupportAccess } from '../console/useSupportAccess'
import HeaderForm from './HeaderForm.vue'
import { useInvoiceI18n } from './messages'
import { useInvoiceTermsText } from './invoiceTermsText'
import { useInvoiceQuote } from './useInvoiceQuote'
import { money, validEmail } from './useInvoicePage'

const props = defineProps<{ orders: Order[], sum: string }>()
const show = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ submitted: [], reselect: [] }>()
const { t: copyText } = useInvoiceI18n()
const { termsText, taxRate } = useInvoiceTermsText()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const { quote, loading, error, changed, email, buyer, selected, sellers, categories, items, chooseBuyer, select, start, load, cancel } =
  useInvoiceQuote(() => props.orders)
const note = ref('')
const editor = ref<'new' | 'edit'>()
const editingProfile = computed(() => {
  if (editor.value !== 'edit' || !buyer.value) return undefined
  const { preview_revision: _revision, ...profile } = buyer.value
  return profile
})
const busy = ref(false)
const expanded = ref(false)
const confirmed = ref(false)
const fee = computed(() => selected.value?.fee_cents ?? 0)
const available = computed(() => quote.value?.available_cents ?? 0)
const remaining = computed(() => available.value - fee.value)
const feeDue = computed(() => fee.value > 0)
const enough = computed(() => !feeDue.value || remaining.value >= 0)

// Invoice fees are debited from the site wallet at par. Keep the same
// denomination as the wallet, and show the invoice itself in CNY.
function credit(cents: number) {
  return formatHeaderMoney(cents / 100)
}

watch([buyer, selected, quote, loading], () => { confirmed.value = false }, { flush: 'sync' })
const profiles = computed(() => (quote.value?.headers ?? []).map(h => ({
  value: h.id, label: h.name, tax: h.tax, kind: h.kind, preferred: h.is_default,
})))
const canSubmit = computed(() => mode.value === 'enabled' && !busy.value && !loading.value && !error.value &&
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
  expanded.value = false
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
    if (reason === 'INVOICE_INSUFFICIENT_BALANCE') error.value = 'balanceChanged'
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
    <form v-else id="invoice-preview" class="space-y-4 text-sm" @submit.prevent="submit">
      <section class="iv-quote">
        <div class="flex items-center justify-between gap-2">
          <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <span class="text-muted">{{ copyText('amount') }}</span>
            <span v-if="selected && !loading && !error" class="iv-tax text-xs tabular-nums text-muted" aria-live="polite">
              {{ copyText('invoiceTaxRate') }} {{ taxRate(selected.tax_bps) }}
            </span>
          </div>
          <button type="button" class="iv-link inline-flex shrink-0 items-center gap-1 text-xs"
            aria-controls="invoice-lines" :aria-expanded="expanded" @click="expanded = !expanded">
            {{ copyText('summary') }} · {{ orders.length }}
            <Icon name="chevronDown" size="sm" class="motion-safe:transition-transform" :class="{ 'rotate-180': expanded }" aria-hidden="true" />
          </button>
        </div>
        <div class="mt-1 flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <strong class="text-[22px] font-semibold leading-7 tabular-nums text-highlighted">{{ sum }}</strong>
          <span class="text-xs leading-5 text-muted">{{ copyText('hint') }}</span>
        </div>
        <div v-show="expanded" id="invoice-lines" class="mt-2 max-h-32 overflow-auto border-t border-default">
          <div v-for="order in orders" :key="order.id" class="mt-2 flex justify-between gap-2 text-xs">
            <span class="[overflow-wrap:anywhere]">{{ order.order_no }}</span>
            <span class="shrink-0 tabular-nums">{{ money(order.paid_cents, order.currency) }}</span>
          </div>
        </div>
        <p v-if="quote && !selected && !loading && !error" class="mt-2 text-xs text-muted">{{ copyText('previewHint') }}</p>
      </section>
      <div v-if="loading" class="grid grid-cols-2 gap-4" aria-busy="true">
        <Skeleton v-for="n in 6" :key="n" height="68px" :class="n === 1 || n === 6 ? 'animate-none col-span-2' : 'animate-none'" />
      </div>
      <div v-else-if="error" role="alert" class="flex flex-wrap items-center justify-between gap-2 py-3 text-sm">
        <p>{{ copyText(error) }}</p>
        <button v-if="error === 'noQuote'" type="button" class="iv-link"
          @click="show = false; emit('reselect')">{{ copyText('reselect') }}</button>
        <RouterLink v-else-if="error === 'unknownResult'" class="iv-link" to="/invoices/records"
          @click="show = false">{{ copyText('seeRecords') }}</RouterLink>
        <button v-else type="button" class="iv-link" @click="load()">{{ copyText('reloadQuote') }}</button>
      </div>
      <fieldset v-else-if="quote" class="min-w-0 space-y-4" :disabled="busy">
        <div>
          <div class="mb-1.5 flex items-center justify-between gap-2">
            <label for="iv-buyer" class="input-label">{{ copyText('headers') }}</label>
            <button type="button" class="iv-link inline-flex items-center gap-1 text-[13px]" @click="editor = 'new'">
              <Icon name="plus" size="sm" aria-hidden="true" />{{ copyText('create') }}
            </button>
          </div>
          <Select v-if="profiles.length" id="iv-buyer" :model-value="buyer?.id" :options="profiles"
            :aria-label="copyText('headers')" :disabled="busy" :searchable="profiles.length > 5" @update:model-value="chooseBuyer">
            <template #option="{ option, selected: current }">
              <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">
                {{ option.label }}
                <span class="block text-xs text-muted">{{ [copyText(String(option.kind)), option.tax].filter(Boolean).join(' · ') }}</span>
              </span>
              <span v-if="option.preferred" class="iv-tag mx-2">{{ copyText('default') }}</span>
              <Icon v-if="current" name="check" size="sm" aria-hidden="true" />
            </template>
          </Select>
          <p v-else class="flex h-9 items-center text-muted">{{ copyText('noHeaders') }}</p>
          <p v-if="buyer" class="mt-1 text-xs leading-5 text-muted [overflow-wrap:anywhere]">
            {{ buyer.kind === 'person' ? copyText('personalOnly') : [copyText('company'), buyer.tax].join(' · ') }}
            <button type="button" class="iv-link ml-2" @click="editor = 'edit'">{{ copyText('editHeader') }}</button>
          </p>
        </div>
        <p v-if="changed" class="text-sm text-warning" role="alert">{{ copyText('reviewAgain') }}</p>
        <div v-if="selected" class="iv-choices">
          <div>
            <label for="iv-seller" class="input-label mb-1.5 block">{{ termsText.seller }}</label>
            <Select id="iv-seller" :options="sellers" :model-value="selected.seller" :aria-label="termsText.seller"
              :searchable="sellers.length > 5" :disabled="busy" @update:model-value="select('seller', $event)" />
          </div>
          <div>
            <label for="iv-category" class="input-label mb-1.5 block">{{ copyText('invoiceType') }}</label>
            <Select id="iv-category" :options="categories" :model-value="selected.category" :aria-label="copyText('invoiceType')"
              :searchable="false" :disabled="busy" @update:model-value="select('category', $event)" />
          </div>
          <div>
            <label for="iv-project" class="input-label mb-1.5 block">{{ termsText.item }}</label>
            <Select id="iv-project" :options="items" :model-value="selected.rule_id" :aria-label="termsText.item"
              :searchable="items.length > 5" :disabled="busy" @update:model-value="select('rule_id', $event)">
              <template #selected="{ option }"><span class="whitespace-normal [overflow-wrap:anywhere]">{{ option?.label }}</span></template>
              <template #option="{ option, selected: current }">
                <span class="whitespace-normal [overflow-wrap:anywhere]">{{ option.label }}</span>
                <Icon v-if="current" name="check" size="sm" aria-hidden="true" />
              </template>
            </Select>
          </div>
          <Input v-model="email" type="email" :label="copyText('optionalEmail')" :placeholder="copyText('optional')" :disabled="busy" />
        </div>
        <Input v-else v-model="email" type="email" :label="copyText('optionalEmail')" :placeholder="copyText('optional')" :disabled="busy" />
        <label class="block">
          <span class="input-label">{{ copyText('note') }}</span>
          <textarea v-model="note" class="input mt-1.5 block resize-y" rows="2" maxlength="160"
            :placeholder="copyText('optional')" :disabled="busy" />
        </label>
        <p v-if="selected || quote.processing_days" class="text-xs leading-5 text-muted">
          <span v-if="selected">{{ copyText('requested') }} </span>
          <span v-if="quote.processing_days">{{ copyText('processing', { days: quote.processing_days }) }}</span>
        </p>
      </fieldset>
    </form>
    <template v-if="!editor" #footer>
      <div class="iv-payment w-full">
        <div v-if="feeDue && !loading && !error" class="iv-fee mb-3 space-y-2 text-[13px]">
          <div id="iv-deduction" class="iv-payment-summary tabular-nums" aria-live="polite" aria-atomic="true">
            <span class="text-muted">
              {{ copyText('fee') }} · {{ (selected?.fee_bps ?? 0) / 100 }}%
              <span class="ml-1 font-medium text-default">{{ money(fee) }}</span>
            </span>
            <span class="iv-parity text-xs text-muted">{{ copyText('creditParity') }}</span>
            <span class="iv-debit font-medium text-highlighted">
              {{ copyText('debit') }}
              <strong class="ml-1 text-base font-semibold text-primary">−{{ credit(fee) }}</strong>
            </span>
            <span class="iv-balance text-xs text-muted">
              {{ copyText('availableNow') }} {{ credit(available) }}
              <template v-if="enough">
                <span aria-hidden="true"> → </span><span class="sr-only">{{ copyText('afterFee') }}</span>
                <span class="font-medium text-default">{{ credit(remaining) }}</span>
              </template>
            </span>
          </div>
          <label v-if="enough" class="flex cursor-pointer items-start gap-2 text-default">
            <input v-model="confirmed" id="invoice-fee-confirm" type="checkbox" class="mt-0.5 size-4 shrink-0 cursor-pointer"
              :disabled="busy" required form="invoice-preview" aria-describedby="iv-deduction" />
            <span>{{ copyText('feeConsent') }}</span>
          </label>
          <div v-else class="flex flex-wrap items-center justify-between gap-2" role="alert">
            <span class="text-error">{{ copyText('insufficient', { amount: credit(-remaining) }) }}</span>
            <button type="button" class="iv-link" @click="load()">{{ copyText('refreshBalance') }}</button>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-end gap-2">
          <span v-if="!feeDue && !loading && !error" class="mr-auto text-xs text-muted">{{ copyText('noDebit') }}</span>
          <button class="btn btn-secondary" :disabled="busy" @click="show = false">{{ copyText('cancel') }}</button>
          <button class="btn btn-primary" type="submit" form="invoice-preview" :disabled="!canSubmit">
            {{ copyText(feeDue ? 'confirmCharge' : 'submit') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<style>
.modal-content:has(.iv-preview-body) { max-width: 41rem; }
.iv-quote {
  padding: 14px 16px;
  border: 1px solid var(--ui-border);
  border-radius: var(--su-panel-radius);
  background: var(--ui-bg-muted);
}
.iv-choices {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.iv-tax { border-inline-start: 1px solid var(--ui-border-accented); padding-inline-start: 8px; }
.iv-payment { container: invoice-payment / inline-size; min-width: 0; }
.iv-payment-summary {
  display: grid;
  align-items: baseline;
  grid-template-columns: auto 1fr;
  gap: 4px 16px;
  overflow-wrap: anywhere;
}
.iv-parity, .iv-balance { text-align: end; }
@container invoice-payment (max-width: 460px) {
  .iv-payment-summary { grid-template-columns: minmax(0, 1fr) auto; column-gap: 8px; }
  .iv-debit { grid-column: 2; grid-row: 1; text-align: end; }
  .iv-parity, .iv-balance { grid-column: 1 / -1; text-align: start; }
  .iv-fee .iv-debit strong { font-size: 14px; }
}
.iv-choices > * { min-width: 0; }
@media (max-width: 359px) {
  .iv-tax { padding-inline-start: 0; border: 0; }
  .iv-fee .iv-payment-summary { font-size: 12px; }
}
@media (max-width: 539px) {
  .iv-choices { grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .iv-quote { padding: 12px; }
}
</style>
