<script setup lang="ts">
import { computed } from 'vue'
import type { Invoice, InvoiceTerms } from '@/api/invoices'
import { feeCents, useInvoiceTermsText } from './invoiceTermsText'
import { money } from './useInvoicePage'

const props = defineProps<{ terms: InvoiceTerms, status: Invoice['status'], admin?: boolean }>()
const { termsText, taxRate, feeLabel, sellerName } = useInvoiceTermsText()
const fee = computed(() => feeCents(props.terms))
</script>

<template>
  <section class="space-y-2 rounded-[var(--su-panel-radius)] border border-default bg-muted px-3 py-3 sm:px-4"
    :aria-label="termsText.snapshot">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-medium text-highlighted">{{ termsText.snapshot }}</h4>
      <span class="iv-tag">{{ termsText.category[terms.category] }}</span>
    </div>
    <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 [overflow-wrap:anywhere]">
      <template v-if="admin && terms.seller">
        <dt class="text-muted">{{ termsText.seller }}</dt>
        <dd>{{ sellerName(terms.seller) }}</dd>
      </template>
      <dt class="text-muted">{{ termsText.item }}</dt>
      <dd>{{ terms.item }}</dd>
    </dl>
    <dl class="flex flex-wrap justify-between gap-2 border-t border-default pt-2 text-xs text-muted [overflow-wrap:anywhere]">
      <div>
        <dt>{{ termsText.net }}</dt>
        <dd class="text-sm font-medium tabular-nums text-highlighted">{{ money(terms.net_cents) }}</dd>
      </div>
      <div>
        <dt>{{ termsText.rate }}</dt>
        <dd class="text-sm font-medium tabular-nums text-highlighted">{{ taxRate(terms.tax_bps) }}</dd>
      </div>
      <div>
        <dt>{{ termsText.tax }}</dt>
        <dd class="text-sm font-medium tabular-nums text-highlighted">{{ money(terms.tax_cents) }}</dd>
      </div>
    </dl>
    <div v-if="fee" class="space-y-1 border-t border-default pt-2 text-xs text-muted [overflow-wrap:anywhere]">
      <dl class="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <div class="flex flex-wrap items-baseline gap-x-2">
          <dt>{{ feeLabel(status, terms) }}</dt>
          <dd class="text-sm font-medium tabular-nums text-highlighted">{{ money(fee) }}</dd>
        </div>
        <div v-if="terms.fee_bps && terms.fee_bps > 0" class="flex items-baseline gap-2">
          <dt>{{ termsText.feeRate }}</dt>
          <dd class="tabular-nums">{{ terms.fee_bps / 100 }}%</dd>
        </div>
      </dl>
      <p class="leading-5">{{ status !== 'rejected' ? termsText.chargedNote : terms.fee_refunded ? termsText.refundedNote : termsText.refundUnknown }}</p>
    </div>
    <p v-if="status === 'pending' && terms.processing_days > 0" class="text-xs leading-5 text-muted">
      {{ termsText.estimate(terms.processing_days) }}
    </p>
  </section>
</template>
