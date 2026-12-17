<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useInvoiceTermsText } from '../invoiceTermsText'
import InvoiceMinimum from '../InvoiceMinimum.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import type { InvoiceRule } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatPricingAmount } from '@/features/sources/payment-policy/pricingDisplay'
import { estimateInvoice, parseRateBps } from './estimate'

const props = defineProps<{ rules: InvoiceRule[], minimum?: number }>()
const zh = {
  local: '仅在本页试算，不提交、不保存、不扣款。', help: '计算方式', reset: '恢复示例',
  mode: '实收口径', credit: '到账减赠送（人工 / U）', direct: '直接输入实收（线上人民币订单）', received: '实收人民币合计',
  total: '到账总额（含赠送）', bonus: '其中赠送', paid: '实收合计（含税）',
  invoice: '票内拆分', source: '开票规则', manual: '手动输入', zero: '零税率', exempt: '免税',
  normal: '普通发票', special: '专用发票', taxRate: '票面税率', net: '不含税金额', tax: '税额', gross: '价税合计',
  impact: '余额影响', balance: '可用余额', serviceRate: '开票费率（仅试算）',
  noFee: '不扣费', fee: '模拟扣取开票费', remaining: '模拟后余额', shortfall: '余额不足，还差',
  invalidAmount: '请输入非负金额，最多两位小数。', invalidBonus: '赠送不能超过到账总额。',
  invalidRate: '请输入 0 至 100 的百分数，最多两位小数。',
  paidHelp: '人工加款或 U 充值按当时到账总额减去赠送。线上人民币订单请直接填写实收合计，避免手续费或充值倍率影响试算。',
  invoiceHelp: '实收合计除以（1 + 票面税率），四舍五入到分，得到不含税金额。差额为票内税额，不影响余额。',
  impactHelp: '选择规则会带入独立扣费率，手动修改仅用于试算，留空按零计算。实收合计乘以扣费率，四舍五入到分，得到开票费。用户勾选确认并提交申请后，开票费从账户余额扣除，开票金额不变。'
}
const en: typeof zh = {
  local: 'Local estimate only. Nothing is submitted, saved or charged.', help: 'How it works', reset: 'Reset example',
  mode: 'Payment basis', credit: 'Credit less bonus (manual / U)', direct: 'Amount received (online CNY)', received: 'Total received in CNY',
  total: 'Credit incl. bonus', bonus: 'Bonus credit', paid: 'Received incl. tax',
  invoice: 'Invoice breakdown', source: 'Invoice rule', manual: 'Enter manually', zero: 'Zero-rated', exempt: 'Exempt',
  normal: 'Standard', special: 'Special VAT', taxRate: 'Invoice tax rate', net: 'Net amount', tax: 'Tax', gross: 'Invoice total',
  impact: 'Balance impact', balance: 'Available balance', serviceRate: 'Fee rate (estimate only)',
  noFee: 'No fee', fee: 'Simulated invoice fee', remaining: 'Estimated balance', shortfall: 'Balance shortfall',
  invalidAmount: 'Enter a nonnegative amount with up to two decimal places.', invalidBonus: 'Bonus exceeds total credit.',
  invalidRate: 'Enter 0 to 100 with up to two decimal places.',
  paidHelp: 'For manual or U deposits, subtract the bonus from the original credit. For online CNY orders, enter the total received directly. Payment fees or credit multipliers can change the amount credited.',
  invoiceHelp: 'Divide the total received by (1 + tax rate) and round to the nearest cent. The difference is the included tax. It does not affect the balance.',
  impactHelp: 'Selecting a rule fills in its fee rate. Edits apply only to this estimate. A blank rate means zero. Multiply the total received by the fee rate and round to the nearest cent. Confirming and submitting a request deducts the fee from the balance and leaves the invoice total unchanged.'
}
const { t: copyText, locale } = useI18n({ useScope: 'local', messages: { zh, en } })

const example = { total: '268.50', bonus: '18.50', received: '250.00', balance: '32.00', taxRate: '6', serviceRate: '' }
const form = reactive({ ...example })
const showHelp = ref(false)
const source = ref('manual')
const mode = ref<'credit' | 'direct'>('credit')
const modes = computed(() => [
  { value: 'credit', label: copyText('credit') },
  { value: 'direct', label: copyText('direct') }
])
const receiptFields = computed(() => mode.value === 'direct' ? ['received'] as const : ['total', 'bonus'] as const)
const feeOverride = ref<string>()

function resetExample() {
  Object.assign(form, example)
  mode.value = 'credit'
  source.value = 'manual'
  feeOverride.value = undefined
}

function rateLabel(bps: number | null) {
  if (bps === null) return copyText('exempt')
  return bps === 0 ? '0% · ' + copyText('zero') : bps / 100 + '%'
}

const { termsText, sellerName } = useInvoiceTermsText()
const sources = computed(() => [
  { value: 'manual', label: copyText('manual'), bps: undefined, feeBps: undefined },
  { value: 'zero', label: rateLabel(0), bps: 0, feeBps: undefined },
  { value: 'exempt', label: copyText('exempt'), bps: null, feeBps: undefined },
  ...props.rules.filter(rule => rule.enabled).map(rule => ({
    value: 'rule:' + rule.id,
    label: [sellerName(rule.seller), rule.item, copyText(rule.category), rateLabel(rule.tax_bps),
      termsText.value.feeRate + ' ' + (rule.fee_bps ?? 0) / 100 + '%'].join(' · '),
    bps: rule.tax_bps,
    feeBps: rule.fee_bps ?? 0
  }))
])
const selected = computed(() => sources.value.find(option => option.value === source.value))
watch(selected, (option, previous) => {
  if (!option) source.value = 'manual'
  if (option?.feeBps !== previous?.feeBps) feeOverride.value = undefined
})
const manual = computed(() => source.value === 'manual')
const taxBps = computed(() => manual.value ? parseRateBps(form.taxRate) : selected.value?.bps)
// Keep manual input separate from an override of the selected rule, including an explicit blank.
const serviceRate = computed({
  get() {
    const bps = selected.value?.feeBps
    return bps === undefined ? form.serviceRate : feeOverride.value ?? String(bps / 100)
  },
  set(value: string) {
    if (selected.value?.feeBps === undefined) form.serviceRate = value
    else feeOverride.value = value
  }
})
const estimate = computed(() => estimateInvoice({
  ...form, mode: mode.value, taxBps: taxBps.value, serviceRate: serviceRate.value
}))
const errors = computed(() => {
  const data = estimate.value
  return {
    received: data.paid === undefined ? copyText('invalidAmount') : '',
    total: data.total === undefined ? copyText('invalidAmount') : '',
    bonus: data.bonus === undefined ? copyText('invalidAmount') : data.exceedsTotal ? copyText('invalidBonus') : '',
    balance: data.balance === undefined ? copyText('invalidAmount') : '',
    taxRate: data.taxBps === undefined ? copyText('invalidRate') : '',
    serviceRate: data.serviceBps === undefined ? copyText('invalidRate') : ''
  }
})

function money(cents: number | undefined) {
  if (cents === undefined) return '—'
  const digits = String(cents).padStart(3, '0')
  return formatPricingAmount(digits.slice(0, -2) + '.' + digits.slice(-2), 'CNY', locale.value)
}

const moneyUI = {
  base: 'input border border-default bg-default h-[var(--su-control-height)] ps-8 tabular-nums',
  leading: 'pointer-events-none ps-3 text-muted'
}
const rateUI = {
  base: 'input border border-default bg-default h-[var(--su-control-height)] pe-8 tabular-nums',
  trailing: 'pointer-events-none pe-3 text-muted'
}
</script>

<template>
  <div class="iv-estimate">
    <div class="estimate-toolbar">
      <p>{{ copyText('local') }}</p>
      <div class="flex flex-wrap gap-1">
        <button type="button" class="btn btn-ghost btn-sm" @click="resetExample">
          <Icon name="refresh" size="sm" aria-hidden="true" />{{ copyText('reset') }}
        </button>
        <button type="button" class="btn btn-ghost btn-sm" @click="showHelp = true">
          <Icon name="infoCircle" size="sm" aria-hidden="true" />{{ copyText('help') }}
        </button>
      </div>
    </div>

    <div class="iv-panel tabular-nums">
      <div class="estimate-base">
        <div class="estimate-mode">
          <label for="estimate-mode" class="input-label">{{ copyText('mode') }}</label>
          <Select id="estimate-mode" v-model="mode" :options="modes" :searchable="false"
            :aria-label="[copyText('mode'), copyText(mode)].join(' · ')">
            <template #option="{ option, selected: active }">
              <span class="min-w-0 whitespace-normal">{{ option.label }}</span>
              <Icon v-if="active" name="check" size="sm" aria-hidden="true" class="shrink-0" />
            </template>
          </Select>
        </div>
        <div v-for="field in receiptFields" :key="field" :class="{ 'estimate-direct': field === 'received' }">
          <label class="input-label" :for="'estimate-' + field">{{ copyText(field) }}</label>
          <UInput :id="'estimate-' + field" v-model="form[field]" class="flex w-full" :ui="moneyUI"
            inputmode="decimal" autocomplete="off" variant="none"
            :aria-invalid="!!errors[field]" :aria-describedby="errors[field] ? 'error-' + field : undefined">
            <template #leading><span aria-hidden="true">¥</span></template>
          </UInput>
          <p v-if="errors[field]" :id="'error-' + field" class="estimate-error">{{ errors[field] }}</p>
        </div>
        <div class="estimate-paid">
          <span>{{ copyText('paid') }}</span>
          <output :for="mode === 'direct' ? 'estimate-received' : 'estimate-total estimate-bonus'">{{ money(estimate.paid) }}</output>
        </div>
        <InvoiceMinimum v-if="minimum" class="col-span-full" :minimum="minimum" :amount="estimate.paid" :format="money" />
      </div>

      <div class="estimate-comparison">
        <section :aria-label="copyText('invoice')">
          <h3><Icon name="document" size="md" aria-hidden="true" />{{ copyText('invoice') }}</h3>
          <div class="estimate-fields">
            <div>
              <label for="estimate-source" class="input-label">{{ copyText('source') }}</label>
              <Select id="estimate-source" v-model="source" :options="sources" @change="feeOverride = undefined"
                :aria-label="[copyText('source'), selected?.label].join(' · ')" :title="selected?.label">
                <template #option="{ option, selected: active }">
                  <span class="min-w-0 whitespace-normal [overflow-wrap:anywhere]">{{ option.label }}</span>
                  <Icon v-if="active" name="check" size="sm" aria-hidden="true" class="shrink-0" />
                </template>
              </Select>
            </div>
            <div>
              <label for="estimate-tax" class="input-label">{{ copyText('taxRate') }}</label>
              <UInput v-if="manual" id="estimate-tax" v-model="form.taxRate" class="flex w-full" :ui="rateUI"
                inputmode="decimal" autocomplete="off" variant="none" :aria-invalid="!!errors.taxRate"
                :aria-describedby="errors.taxRate ? 'error-tax' : undefined">
                <template #trailing><span aria-hidden="true">%</span></template>
              </UInput>
              <output v-else id="estimate-tax" class="estimate-rate">
                {{ taxBps === undefined ? '—' : rateLabel(taxBps) }}
              </output>
              <p v-if="errors.taxRate" id="error-tax" class="estimate-error">{{ errors.taxRate }}</p>
            </div>
          </div>
          <dl aria-live="polite">
            <div><dt>{{ copyText('net') }}</dt><dd>{{ money(estimate.net) }}</dd></div>
            <div>
              <dt>{{ copyText('tax') }}<span v-if="manual && taxBps === 0"> · {{ copyText('zero') }}</span></dt>
              <dd>{{ money(estimate.tax) }}</dd>
            </div>
            <div class="estimate-result"><dt>{{ copyText('gross') }}</dt><dd>{{ money(estimate.paid) }}</dd></div>
          </dl>
        </section>

        <section :aria-label="copyText('impact')">
          <h3>
            <Icon name="creditCard" size="md" aria-hidden="true" />{{ copyText('impact') }}
            <span v-if="estimate.serviceBps === 0" class="iv-tag ms-auto font-normal">{{ copyText('noFee') }}</span>
          </h3>
          <div class="estimate-fields">
            <div>
              <label for="estimate-balance" class="input-label">{{ copyText('balance') }}</label>
              <UInput id="estimate-balance" v-model="form.balance" class="flex w-full" :ui="moneyUI"
                inputmode="decimal" autocomplete="off" variant="none" :aria-invalid="!!errors.balance"
                :aria-describedby="errors.balance ? 'error-balance' : undefined">
                <template #leading><span aria-hidden="true">¥</span></template>
              </UInput>
              <p v-if="errors.balance" id="error-balance" class="estimate-error">{{ errors.balance }}</p>
            </div>
            <div>
              <label for="estimate-service" class="input-label">{{ copyText('serviceRate') }}</label>
              <UInput id="estimate-service" v-model="serviceRate" placeholder="0" class="flex w-full" :ui="rateUI"
                inputmode="decimal" autocomplete="off" variant="none" :aria-invalid="!!errors.serviceRate"
                :aria-describedby="errors.serviceRate ? 'error-service' : undefined">
                <template #trailing><span aria-hidden="true">%</span></template>
              </UInput>
              <p v-if="errors.serviceRate" id="error-service" class="estimate-error">{{ errors.serviceRate }}</p>
            </div>
          </div>
          <dl aria-live="polite">
            <div><dt>{{ copyText('balance') }}</dt><dd>{{ money(estimate.balance) }}</dd></div>
            <div><dt>{{ copyText('fee') }}</dt><dd>{{ estimate.fee ? '−' : '' }}{{ money(estimate.fee) }}</dd></div>
            <div v-if="estimate.shortfall" class="estimate-result estimate-shortfall">
              <dt><Icon name="exclamationTriangle" size="sm" aria-hidden="true" />{{ copyText('shortfall') }}</dt>
              <dd>{{ money(estimate.shortfall) }}</dd>
            </div>
            <div v-else class="estimate-result"><dt>{{ copyText('remaining') }}</dt><dd>{{ money(estimate.remaining) }}</dd></div>
          </dl>
        </section>
      </div>
    </div>

    <BaseDialog :show="showHelp" :title="copyText('help')" body-class="invoice-dialog" close-on-click-outside
      @close="showHelp = false">
      <section v-for="key in ['paid', 'invoice', 'impact']" :key="key" class="mb-4 last:mb-0">
        <h4 class="mb-1 text-sm font-medium text-highlighted">{{ copyText(key) }}</h4>
        <p class="text-sm leading-6 text-muted">{{ copyText(key + 'Help') }}</p>
      </section>
    </BaseDialog>
  </div>
</template>

<style scoped src="./estimate.css"></style>
