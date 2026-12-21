<script setup lang="ts">
import { computed } from 'vue'
import type { Invoice } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { formatDateTimeToMinute } from '@/utils/format'
import { getInvoiceStage } from './invoiceProgress'
import { useInvoiceTermsText } from './invoiceTermsText'
import { useInvoiceI18n } from './messages'
import { money } from './useInvoicePage'

const props = defineProps<{ record: Invoice; admin: boolean; disabled: boolean }>()
const { t: copyText, locale } = useInvoiceI18n()
const { termsText, taxRate, sellerName } = useInvoiceTermsText()
const { copied, copyToClipboard } = useClipboard()
const stage = computed(() => getInvoiceStage(props.record))
const steps = computed(() => [
  props.record.reworking ? 'reopenedStep' : 'receivedStep', 'processingStep', 'issuedStep', 'deliveredStep'
])
const canCopy = computed(() => props.admin && (props.record.status === 'pending' || props.record.reworking))
const position = computed(() => ({
  unprocessed: 0, processing: 1, awaiting_delivery: 2, delivered: 3, rejected: -1
})[stage.value])
const hint = computed(() => {
  if (props.record.reworking && !props.admin) return 'reworkProgress'
  if (stage.value === 'unprocessed') return props.admin ? 'sendHint' : 'notYetSent'
  if (stage.value === 'processing') return props.admin ? 'waitHint' : 'customerProcessing'
  if (props.admin && stage.value === 'awaiting_delivery') return 'uploadHint'
  if (props.admin && stage.value === 'delivered') return 'deliveredHint'
  return ''
})
const handoff = computed(() => {
  const { finance_sent_at: at, finance_sent_by: by } = props.record
  if (!props.admin || !at) return ''
  return [copyText('sentAt'), formatDateTimeToMinute(at, locale.value), by ? `${copyText('operator')} #${by}` : ''].filter(Boolean).join(' · ')
})

// Only copy the submitted billing fields. Delivery email, account history,
// platform fees and free-form notes are outside the finance handoff.
function copyForFinance() {
  const r = props.record
  if (!canCopy.value || props.disabled) return
  const h = r.header
  const fields = [
    [copyText('requesterRef'), '#' + r.id],
    [copyText('name'), h.name],
    [copyText('tax'), h.tax],
    [copyText('kind'), copyText(h.kind)]
  ]
  if (r.terms) {
    const terms = r.terms
    if (terms.seller) fields.push([termsText.value.seller, sellerName(terms.seller)])
    fields.push(
      [copyText('invoiceType'), termsText.value.category[terms.category]],
      [termsText.value.item, terms.item],
      [termsText.value.rate, taxRate(terms.tax_bps)]
    )
    if (terms.category === 'special' && h.kind === 'company') {
      fields.push([copyText('address'), h.address], [copyText('phone'), h.phone], [copyText('bank'), h.bank], [copyText('account'), h.account])
    }
  }
  fields.push([copyText('priceWithTax'), money(r.amount_cents)])
  const separator = locale.value.startsWith('zh') ? '　' : ' — '
  const summary = fields.filter(([, value]) => value?.trim())
    .map(([label, value]) => [label, value.trim().replace(/[\r\n\t]+/g, ' ')].join(separator)).join('\n')
  void copyToClipboard(summary, copyText('copiedFinance'))
}
</script>

<template>
  <section v-if="stage !== 'rejected'" class="iv-progress" :aria-label="copyText('workflow')">
    <ol class="iv-progress-steps">
      <li v-for="(step, index) in steps" :key="step"
        :aria-current="index === position ? 'step' : undefined"
        :class="{ reached: index <= position }">
        <span class="iv-step-marker" aria-hidden="true">
          <Icon v-if="index < position || stage === 'delivered'" name="check" size="xs" :stroke-width="2.25" />
        </span>
        {{ copyText(step) }}
      </li>
    </ol>
    <p v-if="handoff" class="text-xs leading-5 tabular-nums text-muted">{{ handoff }}</p>
    <div v-if="hint" class="iv-step-note">
      <p>{{ copyText(hint) }}</p>
      <button v-if="canCopy" type="button"
        class="btn btn-secondary iv-copy-finance" :disabled="disabled" @click="copyForFinance">
        <Icon :name="copied ? 'check' : 'copy'" size="sm" aria-hidden="true" />{{ copyText('financeCopy') }}
      </button>
    </div>
  </section>
  <p v-else-if="handoff" class="text-xs text-muted">{{ handoff }}</p>
</template>

<style scoped>
.iv-progress { display: grid; gap: 10px; }
.iv-progress-steps { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); }
.iv-progress-steps li {
  position: relative;
  display: grid;
  justify-items: center;
  align-content: start;
  gap: 6px;
  text-align: center;
  font-size: 12px;
  line-height: 16px;
  color: var(--ui-text-muted);
  overflow-wrap: anywhere;
}
.iv-progress-steps li:not(:first-child)::before {
  content: "";
  position: absolute;
  top: 8px;
  right: calc(50% + 12px);
  width: calc(100% - 24px);
  height: 1px;
  background: var(--ui-border);
}
.iv-progress-steps li.reached:not(:first-child)::before { background: var(--ui-primary); }
.iv-step-marker {
  display: grid;
  place-items: center;
  width: 16px;
  height: 16px;
  border: 1px solid var(--ui-border);
  border-radius: 50%;
}
.reached .iv-step-marker { border-color: var(--ui-primary); color: var(--ui-bg); background: var(--ui-primary); }
.iv-progress-steps [aria-current] { color: var(--ui-text-highlighted); font-weight: 600; }
[aria-current] .iv-step-marker:empty {
  background: var(--ui-bg);
  border: 4px solid var(--ui-primary);
}
.iv-step-note {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
  color: var(--ui-text-muted);
  font-size: 13px;
  line-height: 20px;
}
.iv-step-note p { flex: 1 1 184px; }
.iv-copy-finance { gap: 6px; min-height: 32px; padding: 5px 10px; font-size: 13px; }
</style>
