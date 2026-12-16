<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import {
  listInvoiceCredits, registerInvoiceCredit, type CreditSource, type InvoiceCredit,
} from '@/api/invoiceCredits'
import Icon from '@/components/icons/Icon.vue'
import Input from '@/components/common/Input.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useClipboard } from '@/composables/useClipboard'
import CreditPicker from './CreditPicker.vue'
import { creditAmounts, formatCents, parseCents, positiveInteger } from './creditAmounts'
import { messages } from './messages'

const { t: copyText } = useI18n({ useScope: 'local', messages })
const { copyToClipboard } = useClipboard()
const query = ref('')
const userId = computed(() => /^\d+$/.test(query.value.trim()) ? Number(query.value) : NaN)
const items = ref<InvoiceCredit[]>([])
const lookup = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
const selection = ref<number | null>(null)
const selected = computed(() => items.value.find(item => item.adjustment_id === selection.value))
const sources: CreditSource[] = ['transfer', 'u', 'gift']
const source = ref<CreditSource>('transfer')
const paid = ref('')
const principal = ref('')
const reference = ref('')
const saving = ref(false)
const outcome = ref<'success' | 'conflict' | 'unknown' | 'rejected' | null>(null)
const locked = computed(() => saving.value || outcome.value === 'success')
let request: AbortController | undefined

function resetForm() {
  selection.value = null
  reference.value = paid.value = principal.value = ''
  source.value = 'transfer'
  outcome.value = null
}

watch(query, () => {
  request?.abort()
  if (lookup.value !== 'idle') resetForm()
  items.value = []
  lookup.value = 'idle'
})
onBeforeUnmount(() => request?.abort())

async function search() {
  if (locked.value || lookup.value === 'loading' || !positiveInteger(userId.value)) return
  const controller = new AbortController()
  request = controller
  lookup.value = 'loading'
  selection.value = null
  outcome.value = null
  items.value = []
  try {
    const records = await listInvoiceCredits(userId.value, controller.signal)
    if (controller.signal.aborted) return
    items.value = records.filter(item => positiveInteger(item.adjustment_id) && positiveInteger(item.credited_cents))
    lookup.value = 'ready'
  } catch {
    if (!controller.signal.aborted) lookup.value = 'error'
  }
}

const gift = computed(() => source.value === 'gift')
const unit = computed(() => source.value === 'u' ? 'U' : 'CNY')
watch(source, () => {
  paid.value = principal.value = gift.value ? formatCents(0) : ''
})
watch([selection, paid, principal, reference], () => {
  if (outcome.value === 'rejected') outcome.value = null
})

const amounts = computed(() => creditAmounts(source.value, paid.value, principal.value, selected.value?.credited_cents))
const invalidAmount = computed(() => !gift.value && (
  (!!paid.value && amounts.value.paid == null) || (!!principal.value && amounts.value.total == null)
))
const refCode = computed(() => reference.value.trim())
const referenceIssue = computed(() => {
  if (!refCode.value || outcome.value === 'success') return null
  if (!/^[a-z0-9][a-z0-9._-]*$/i.test(refCode.value)) return 'invalidReference'
  if (items.value.some(item => item.registered && item.reference?.toLowerCase() === refCode.value.toLowerCase())) {
    return 'duplicate'
  }
  return null
})
const mismatch = computed(() => !!selected.value && amounts.value.total != null &&
  amounts.value.total !== selected.value.credited_cents)
const validDetails = computed(() => !!refCode.value && !referenceIssue.value &&
  amounts.value.paid != null && amounts.value.total != null)
const canSubmit = computed(() => validDetails.value && !saving.value && !outcome.value &&
  lookup.value === 'ready' && selected.value?.registered === false && !mismatch.value)

const hasError = computed(() => mismatch.value || (outcome.value != null && outcome.value !== 'success'))
const status = computed(() => {
  if (outcome.value) return outcome.value
  if (!selected.value) return 'choose'
  if (mismatch.value) return 'mismatch'
  return validDetails.value ? 'ready' : 'incomplete'
})

const received = computed(() => gift.value ? formatCents(0) : money(amounts.value.paid, unit.value))
const memo = computed(() => {
  if (!validDetails.value) return ''
  const values = amounts.value
  return [
    copyText(source.value), copyText('reference') + ' ' + refCode.value, copyText('paid') + ' ' + received.value,
    copyText('principal') + ' ' + money(values.principal), copyText('bonus') + ' ' + money(values.bonus),
    copyText('total') + ' ' + money(values.total), copyText('single'),
  ].join(' · ')
})

function money(value: number | null | undefined, currency = 'CNY') {
  return value == null ? '—' : currency + ' ' + formatCents(value)
}

function normalize(input: string) {
  const cents = parseCents(input)
  return cents == null ? input : formatCents(cents)
}

async function submit() {
  const record = selected.value
  const values = amounts.value
  if (!canSubmit.value || !record || values.paid == null || values.principal == null) return
  saving.value = true
  try {
    await registerInvoiceCredit({
      user_id: userId.value,
      adjustment_id: record.adjustment_id,
      source: source.value,
      paid_cents: values.paid,
      principal_cents: values.principal,
      reference: refCode.value,
    })
    record.registered = true
    record.reference = refCode.value
    outcome.value = 'success'
  } catch (error) {
    const status = (error as { status?: number } | null)?.status
    if (status === 409) outcome.value = 'conflict'
    else if (status === 400 || status === 422) outcome.value = 'rejected'
    else outcome.value = 'unknown'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppLayout>
    <div class="credit-page mx-auto max-w-6xl text-sm">
      <RouterLink to="/admin/orders/invoices" class="muted inline-flex items-center gap-1.5 text-[13px] hover:underline">
        <Icon name="arrowLeft" size="sm" aria-hidden="true" />{{ copyText('back') }}
      </RouterLink>
      <h1 class="mt-2 text-2xl font-semibold tracking-tight">{{ copyText('title') }}</h1>
      <p class="muted mt-1 text-[13px]">{{ copyText('once') }}</p>

      <div class="panels mt-5 grid items-start gap-4">
        <div class="card min-w-0">
          <CreditPicker
            v-model="selection" v-model:query="query" class="p-4 sm:p-5"
            :locked="locked" :items="items" :state="lookup"
            :invalid="!!query && !positiveInteger(userId)" @search="search"
          />
          <section class="border-t border-gray-200 p-4 sm:p-5">
            <h2 class="font-semibold">{{ copyText('details') }}</h2>
            <div role="radiogroup" :aria-label="copyText('source')" class="choices mt-3 grid grid-cols-3 gap-1 p-1">
              <label v-for="key in sources" :key="key" class="grid place-items-center text-center text-[13px] font-medium">
                <input v-model="source" type="radio" name="source" class="sr-only" :value="key" :disabled="locked" />
                {{ copyText(key) }}
              </label>
            </div>
            <div class="mt-4 grid grid-cols-2 gap-3">
              <label class="min-w-0">
                <span class="input-label">{{ copyText('paid') }}<span v-if="!gift" class="muted"> · {{ unit }}</span></span>
                <input
                  v-model="paid" class="input tabular-nums" name="paid" inputmode="decimal" autocomplete="off"
                  :disabled="locked || gift" :aria-invalid="!!paid && amounts.paid == null" @blur="paid = normalize(paid)"
                />
              </label>
              <label class="min-w-0">
                <span class="input-label">{{ copyText('principal') }}<span class="muted"> · CNY</span></span>
                <input
                  v-model="principal" class="input tabular-nums" name="principal" inputmode="decimal" autocomplete="off"
                  :disabled="locked || gift" :aria-invalid="!!principal && amounts.total == null" @blur="principal = normalize(principal)"
                />
              </label>
            </div>
            <p class="mt-1.5 text-xs leading-5" :class="invalidAmount ? 'problem' : 'muted'" aria-live="polite">
              {{ copyText(invalidAmount ? 'invalidAmount' : gift ? 'fullGift' : 'rounded') }}
            </p>
            <Input
              id="credit-reference" v-model="reference" class="mt-3" autocomplete="off"
              :label="copyText('reference')" :disabled="locked" :hint="copyText('privateHint')"
              :error="referenceIssue ? copyText(referenceIssue) : undefined"
            />
          </section>
        </div>

        <section class="card min-w-0 p-4 sm:p-5">
          <h2 class="muted">{{ copyText('total') }}</h2>
          <p class="mt-1 [overflow-wrap:anywhere] text-2xl font-semibold tracking-tight tabular-nums" aria-live="polite">
            {{ money(amounts.total) }}
          </p>
          <dl class="my-5 space-y-3 border-y border-gray-200 py-4 text-[13px] tabular-nums">
            <div><dt>{{ copyText('paid') }}</dt><dd>{{ received }}</dd></div>
            <div><dt>{{ copyText('principal') }}</dt><dd>{{ money(amounts.principal) }}</dd></div>
            <div><dt>{{ copyText('bonus') }}</dt><dd>{{ money(amounts.bonus) }}</dd></div>
            <div>
              <dt>{{ copyText('original') }}</dt>
              <dd :class="{ problem: mismatch }">{{ money(selected?.credited_cents) }}</dd>
            </div>
            <div>
              <dt>{{ copyText('invoice') }}</dt>
              <dd>{{ gift ? copyText('noGift') : source === 'transfer' ? received : money(amounts.principal) }}</dd>
            </div>
          </dl>
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-medium">{{ copyText('memo') }}</h3>
            <button
              type="button" class="btn btn-sm btn-secondary" :disabled="!memo || hasError"
              @click="copyToClipboard(memo, copyText('copied'))"
            >
              <Icon name="copy" size="sm" aria-hidden="true" />{{ copyText('copy') }}
            </button>
          </div>
          <p class="note muted mt-3 p-3 text-[13px] leading-5 tabular-nums">
            {{ memo || copyText(gift ? 'giftHint' : 'memoHint') }}
          </p>
          <p
            role="status" class="mt-4 min-h-10 text-[13px] leading-5"
            :class="hasError ? 'problem' : 'muted'"
          >
            {{ copyText(status) }}
          </p>
          <button v-if="outcome === 'success'" type="button" class="btn btn-primary mt-2 w-full" @click="resetForm">
            {{ copyText('next') }}
          </button>
          <button v-else type="button" class="btn btn-primary mt-2 w-full" :disabled="!canSubmit" @click="submit">
            {{ copyText(saving ? 'submitting' : 'submit') }}
          </button>
        </section>
      </div>
    </div>
  </AppLayout>
</template>

<style scoped>
.credit-page { container-type: inline-size; color: var(--console-strong); }
@container (min-width: 48rem) {
  .panels { grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr); gap: 1.25rem; }
}
.muted, dt { color: var(--console-muted); }
.problem { color: var(--ui-error); }
.choices, .note { border-radius: var(--console-radius-control); background: var(--console-soft); }
.choices label { min-height: 2rem; border: 1px solid transparent; border-radius: var(--console-radius-control); }
.choices label:has(:enabled) { cursor: pointer; }
.choices label:has(:checked) {
  background: var(--console-surface);
  border-color: var(--console-line);
  color: var(--console-active-icon);
}
.choices label:has(:focus-visible) { outline: 2px solid var(--color-primary-500); }
dl > div { display: flex; justify-content: space-between; gap: .75rem; }
dt { flex-shrink: 0; }
dd { text-align: right; font-weight: 500; overflow-wrap: anywhere; }
.note { height: 6.5rem; overflow-y: auto; overflow-wrap: anywhere; }
@media (max-width: 640px) {
  .credit-page :deep(input.input) { font-size: 16px; }
}
</style>
