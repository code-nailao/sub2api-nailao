<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { InvoiceRule } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { useInvoiceTermsText } from '../invoiceTermsText'
import { usePolicyI18n } from './messages'
import { duplicateRule, parseRateBps, SELLER_TYPES, validLabel, validSeller, type RuleDraft, type RuleEditor } from './rules'

const props = defineProps<{ editor?: RuleEditor, rules: InvoiceRule[] }>()
const emit = defineEmits<{ close: [], apply: [rule: InvoiceRule] }>()
const { t: copyText } = usePolicyI18n()
const { sellerName } = useInvoiceTermsText()
const presets = [100, 300, 500, 600, 900, 1300]
const mode = ref<RuleEditor['mode']>('add')
const form = ref<RuleDraft>()
const submitted = ref(false)
const rate = ref<number | null | 'custom'>()
const customRate = ref('')
const feeRate = ref('0')

watch(() => props.editor, editor => {
  if (!editor) return
  mode.value = editor.mode
  submitted.value = false
  const source = editor.mode === 'add' ? undefined : editor.rule
  form.value = source ? { ...source } : {
    id: '', item: '', category: 'normal', tax_bps: null, fee_bps: 0, enabled: true
  }
  if (editor.mode === 'copy') form.value.id = ''
  const bps = source?.tax_bps
  const custom = typeof bps === 'number' && bps !== 0 && !presets.includes(bps)
  rate.value = custom ? 'custom' : bps
  customRate.value = custom ? String(bps / 100) : ''
  feeRate.value = String((source?.fee_bps ?? 0) / 100)
}, { immediate: true })

const sellers = computed(() => SELLER_TYPES.map(value => ({ value, label: sellerName(value) })))
const showSellerError = computed(() => submitted.value && !validSeller(form.value?.seller))
const categories = computed(() => [
  { value: 'normal', label: copyText('normal') },
  { value: 'special', label: copyText('special') }
])
const special = computed(() => form.value?.category === 'special')
const rates = computed(() => [
  ...presets.map(value => ({ value, label: value / 100 + '%' })),
  { value: 0, label: copyText('zero'), disabled: special.value },
  { value: null, label: copyText('exempt'), disabled: special.value },
  { value: 'custom', label: copyText('custom') }
])
const taxBps = computed(() => rate.value === 'custom' ? parseRateBps(customRate.value) : rate.value)
const feeBps = computed(() => parseRateBps(feeRate.value))
const rateError = computed(() => {
  if (taxBps.value === undefined) return rate.value === 'custom' ? copyText('invalidRate') : copyText('chooseTax')
  if (special.value && !taxBps.value) return copyText('positive')
  return ''
})
const showRateError = computed(() => !!rateError.value && (submitted.value || taxBps.value !== undefined))
const showFeeError = computed(() => submitted.value && feeBps.value === undefined)
const duplicate = computed(() => !!form.value && taxBps.value !== undefined && feeBps.value !== undefined &&
  duplicateRule(props.rules, { ...form.value, tax_bps: taxBps.value, fee_bps: feeBps.value }))

function apply() {
  const draft = form.value
  if (!props.editor || !draft) return
  submitted.value = true
  if (!validSeller(draft.seller) || !validLabel(draft.item, 60) ||
    taxBps.value === undefined || rateError.value || feeBps.value === undefined || duplicate.value) return
  // Keep an unchanged legacy rule free without marking it as edited.
  if (draft.fee_bps !== undefined || feeBps.value !== 0) draft.fee_bps = feeBps.value
  if (special.value || !draft.show_tax_rate) delete draft.show_tax_rate
  emit('apply', {
    ...draft, id: draft.id || crypto.randomUUID(),
    seller: draft.seller, item: draft.item.trim(), tax_bps: taxBps.value
  })
}
</script>

<template>
  <BaseDialog :show="!!editor" :title="copyText(mode)" body-class="[scrollbar-gutter:stable]" @close="emit('close')">
    <form v-if="form" id="invoice-rule" class="grid min-w-0 gap-4" autocomplete="off" novalidate @submit.prevent="apply">
      <p class="text-sm leading-5 text-muted">{{ copyText('guidance') }}</p>
      <div class="min-w-0">
        <label for="invoice-rule-seller" class="input-label">
          {{ copyText('seller') }} <span aria-hidden="true" class="text-error">*</span>
        </label>
        <Select id="invoice-rule-seller" v-model="form.seller" :options="sellers" :searchable="false"
          :placeholder="copyText('chooseSeller')" :error="showSellerError"
          :aria-label="form.seller ? [copyText('seller'), sellerName(form.seller)].join(' · ') : copyText('seller')"
          :aria-describedby="showSellerError ? 'invoice-rule-seller-error' : undefined" />
        <p v-if="showSellerError" id="invoice-rule-seller-error" role="alert" class="mt-1.5 text-sm text-error">
          {{ copyText('chooseSeller') }}
        </p>
      </div>
      <Input id="invoice-rule-item" v-model="form.item" :label="copyText('item')" :hint="copyText('itemHint')" required
        :error="submitted && !validLabel(form.item, 60) ? copyText('invalidItem') : undefined" />
      <div class="grid min-w-0 gap-3 sm:grid-cols-2">
        <div class="min-w-0">
          <label for="invoice-rule-category" class="input-label">{{ copyText('category') }}</label>
          <Select id="invoice-rule-category" v-model="form.category" :aria-label="copyText('category')" :options="categories" />
        </div>
        <div class="min-w-0">
          <label for="invoice-rule-rate" class="input-label">{{ copyText('tax') }}</label>
          <Select id="invoice-rule-rate" v-model="rate" :aria-label="copyText('tax')" :placeholder="copyText('chooseTax')"
            :options="rates" :searchable="false" :error="showRateError && rate !== 'custom'"
            :aria-describedby="showRateError && rate !== 'custom' ? 'invoice-rule-rate-error' : undefined" />
        </div>
        <div v-if="rate === 'custom'" class="min-w-0 sm:col-span-2">
          <label for="invoice-rule-custom" class="input-label">{{ copyText('customTax') }}</label>
          <div class="relative">
            <input id="invoice-rule-custom" v-model="customRate" class="input pr-9" type="text" inputmode="decimal"
              placeholder="0 – 100" :aria-invalid="showRateError" :class="{ 'input-error': showRateError }"
              :aria-describedby="showRateError ? 'invoice-rule-rate-error' : undefined" />
            <span class="pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm text-muted">%</span>
          </div>
        </div>
        <p v-if="showRateError" id="invoice-rule-rate-error" role="alert" class="text-sm text-error sm:col-span-2">
          {{ rateError }}
        </p>
      </div>
      <div class="grid min-w-0 gap-2 border-t border-default pt-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <label for="invoice-rule-fee" class="text-sm font-medium text-default">{{ copyText('fee') }}</label>
            <p id="invoice-rule-fee-zero" class="text-xs text-muted">{{ copyText('zeroFee') }}</p>
          </div>
          <div class="relative w-28">
            <input id="invoice-rule-fee" v-model="feeRate" class="input pr-9 tabular-nums" type="text" inputmode="decimal"
              placeholder="0 – 100" :aria-invalid="showFeeError" :class="{ 'input-error': showFeeError }"
              :aria-describedby="showFeeError ? 'invoice-rule-fee-error' : 'invoice-rule-fee-zero invoice-rule-fee-hint'" />
            <span class="pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm text-muted">%</span>
          </div>
        </div>
        <p v-if="showFeeError" id="invoice-rule-fee-error" role="alert" class="text-sm text-error">
          {{ copyText('invalidRate') }}
        </p>
        <p id="invoice-rule-fee-hint" class="text-[13px] leading-5 text-muted">{{ copyText('feeHint') }}</p>
      </div>
      <div v-if="!special" class="flex items-center justify-between gap-2">
        <label class="text-sm font-medium text-default" for="invoice-rule-show-tax">{{ copyText('showTax') }}</label>
        <Toggle id="invoice-rule-show-tax" :model-value="!!form.show_tax_rate" :aria-label="copyText('showTax')"
          @update:model-value="form.show_tax_rate = $event" />
      </div>
      <div class="flex items-center justify-between gap-2">
        <label class="text-sm font-medium text-default" for="invoice-rule-enabled">{{ copyText('enabled') }}</label>
        <Toggle id="invoice-rule-enabled" v-model="form.enabled" :aria-label="copyText('enabled')" />
      </div>
      <p v-if="submitted && duplicate" role="alert" class="text-sm text-error">{{ copyText('duplicate') }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" @click="emit('close')">{{ copyText('cancel') }}</button>
      <button type="submit" form="invoice-rule" class="btn btn-primary">{{ copyText('apply') }}</button>
    </template>
  </BaseDialog>
</template>
