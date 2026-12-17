<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { invoicesAPI, type InvoicePolicy, type InvoiceRule } from '@/api/invoices'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Input from '@/components/common/Input.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { extractApiErrorCode } from '@/utils/apiError'
import { parseCents } from '../estimate/estimate'
import { useInvoiceTermsText } from '../invoiceTermsText'
import InvoiceRuleDialog from './InvoiceRuleDialog.vue'
import { usePolicyI18n } from './messages'
import {
  hasNormalRule, MAX_MINIMUM_CENTS, MAX_RULES, serviceInvoiceDraft,
  validFeeBps, validMinimumCents, validPolicy, validSeller, type RuleEditor
} from './rules'

const emit = defineEmits<{ loaded: [policy: InvoicePolicy] }>()
const { t: copyText } = usePolicyI18n()
const { sellerName } = useInvoiceTermsText()
const saved = shallowRef<InvoicePolicy>()
const rules = ref<InvoiceRule[]>([])
const days = ref('')
const minimum = ref('')
const editor = shallowRef<RuleEditor>()
const removing = shallowRef<InvoiceRule>()
const confirmReload = ref(false)
const pending = ref<'load' | 'save'>()
const loadFailed = ref(false)
const ruleError = ref<'unknownSeller' | 'invalidFeeConfig' | 'invalidMinimumConfig'>()
const result = ref<'saved' | 'conflict' | 'saveError'>()

const locked = computed(() => !!pending.value || !!ruleError.value || result.value === 'conflict')
const full = computed(() => rules.value.length >= MAX_RULES)
const validDays = computed(() => /^\d+$/.test(days.value) && Number(days.value) <= 90)
const minimumCents = computed(() => parseCents(minimum.value))
const minimumError = computed(() => saved.value?.minimum_amount_cents !== undefined && !validMinimumCents(minimumCents.value)
  ? copyText('invalidMinimum', { max: MAX_MINIMUM_CENTS / 100 }) : '')
const dirty = computed(() => saved.value && (!validDays.value || Number(days.value) !== saved.value.processing_days ||
  minimumCents.value !== saved.value.minimum_amount_cents ||
  JSON.stringify(rules.value) !== JSON.stringify(saved.value.rules)))
const error = computed(() => {
  if (ruleError.value) return ruleError.value
  if (loadFailed.value) return 'reloadError'
  if (result.value === 'conflict') return 'conflict'
  if (!validDays.value) return 'invalidDays'
  if (!hasNormalRule(rules.value)) return 'needNormal'
  if (result.value === 'saveError' && dirty.value) return 'saveError'
  return ''
})
const canSave = computed(() => dirty.value && !locked.value && validDays.value && !minimumError.value && hasNormalRule(rules.value))

function accept(policy: InvoicePolicy) {
  if (!validPolicy(policy)) {
    // A stale draft must not overwrite an unsupported rule after a reload or save.
    if (policy?.minimum_amount_cents !== undefined && !validMinimumCents(policy.minimum_amount_cents)) {
      ruleError.value = 'invalidMinimumConfig'
    } else if (Array.isArray(policy?.rules)) {
      if (policy.rules.some(rule => !validSeller(rule?.seller))) ruleError.value = 'unknownSeller'
      else if (policy.rules.some(rule => !validFeeBps(rule.fee_bps))) ruleError.value = 'invalidFeeConfig'
    }
    throw new Error('Invalid invoice policy')
  }
  ruleError.value = undefined
  saved.value = policy
  rules.value = policy.rules.map(rule => ({ ...rule }))
  days.value = String(policy.processing_days)
  minimum.value = policy.minimum_amount_cents === undefined ? '' : (policy.minimum_amount_cents / 100).toFixed(2)
  emit('loaded', { ...policy, rules: policy.rules.map(rule => ({ ...rule })) })
}

async function load() {
  if (pending.value) return
  confirmReload.value = false
  pending.value = 'load'
  loadFailed.value = false
  try {
    accept(await invoicesAPI.policy())
    result.value = undefined
  } catch {
    loadFailed.value = true
  } finally {
    pending.value = undefined
  }
}

async function save() {
  if (!saved.value || !canSave.value) return
  const policy = {
    revision: saved.value.revision,
    processing_days: Number(days.value),
    ...(saved.value.minimum_amount_cents === undefined ? {} : { minimum_amount_cents: minimumCents.value }),
    rules: rules.value.map(rule => ({ ...rule }))
  }
  if (!validPolicy(policy)) {
    result.value = 'saveError'
    return
  }
  pending.value = 'save'
  loadFailed.value = false
  result.value = undefined
  try {
    const updated = await invoicesAPI.savePolicy(policy)
    if (policy.minimum_amount_cents !== undefined && updated.minimum_amount_cents === undefined) {
      throw new Error('Unconfirmed invoice minimum')
    }
    accept(updated)
    result.value = 'saved'
  } catch (failure) {
    const apiError = failure as { status?: number, response?: { status?: number } }
    const status = apiError?.status ?? apiError?.response?.status
    const conflict = status === 409 || status === 412 || extractApiErrorCode(failure) === 'INVOICE_POLICY_CONFLICT'
    result.value = conflict ? 'conflict' : 'saveError'
  } finally {
    pending.value = undefined
  }
}

function addServiceDraft() {
  if (!saved.value || saved.value.rules.length || rules.value.length || locked.value) return
  rules.value = serviceInvoiceDraft()
  if (days.value === '0') days.value = '3'
}

function applyRule(rule: InvoiceRule) {
  if (!editor.value || locked.value || !validSeller(rule.seller) || !validFeeBps(rule.fee_bps)) return
  if (editor.value.mode === 'edit') {
    const index = rules.value.findIndex(row => row.id === rule.id)
    if (index >= 0) rules.value[index] = rule
  } else if (!full.value) {
    rules.value.push(rule)
  }
  editor.value = undefined
}

function removeRule() {
  if (!removing.value || locked.value) return
  rules.value = rules.value.filter(rule => rule.id !== removing.value?.id)
  removing.value = undefined
}

function ruleLabel(rule: InvoiceRule) {
  const parts = [sellerName(rule.seller), rule.item, copyText(rule.category)]
  if (rules.value.some(other => other.id !== rule.id && other.seller === rule.seller &&
    other.item === rule.item && other.category === rule.category)) {
    parts.push(rule.tax_bps === null ? copyText('exempt') : copyText('tax') + ' ' + rule.tax_bps / 100 + '%',
      copyText('fee') + ' ' + (rule.fee_bps ?? 0) / 100 + '%')
  }
  return parts.join(' · ')
}

function actionLabel(action: string, rule: InvoiceRule) {
  return [copyText(action), ruleLabel(rule)].join(' · ')
}

onMounted(load)
</script>

<template>
  <section class="invoice-policy card min-w-0 text-sm text-default" :aria-busy="!!pending">
    <div v-if="!saved" class="flex min-h-60 flex-wrap content-center items-center justify-center gap-3 px-4 text-center text-muted">
      <template v-if="loadFailed">
        <p role="alert">{{ copyText(ruleError ?? 'loadError') }}</p>
        <button type="button" class="btn btn-secondary btn-sm" @click="load">{{ copyText('retry') }}</button>
      </template>
      <p v-else role="status">{{ copyText('loading') }}</p>
    </div>
    <template v-else>
      <header class="flex flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-5">
        <p class="min-w-0 flex-1 basis-48 text-[13px] leading-5 text-muted">{{ copyText('history') }}</p>
        <div class="ml-auto flex items-center gap-3">
          <span class="text-xs tabular-nums text-muted">{{ rules.length }} / {{ MAX_RULES }}</span>
          <button type="button" class="btn btn-secondary" :disabled="locked || full"
            :title="full ? copyText('limit', { max: MAX_RULES }) : undefined" @click="editor = { mode: 'add' }">
            <Icon name="plus" size="sm" aria-hidden="true" />{{ copyText('add') }}
          </button>
        </div>
      </header>

      <table v-if="rules.length" class="w-full table-fixed text-left text-[13px]">
        <thead class="bg-muted text-xs text-muted">
          <tr>
            <th scope="col">{{ copyText('seller') }}</th>
            <th scope="col">{{ copyText('item') }}</th>
            <th scope="col" class="w-28">{{ copyText('category') }}</th>
            <th scope="col" class="w-24">{{ copyText('tax') }}</th>
            <th scope="col" class="w-24">{{ copyText('fee') }}</th>
            <th scope="col" class="w-20 text-center">{{ copyText('enabled') }}</th>
            <th scope="col" class="w-36 text-right">{{ copyText('actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="rule in rules" :key="rule.id" :class="{ 'text-muted': !rule.enabled }" class="hover:bg-muted">
            <td class="seller font-medium" :class="{ 'text-highlighted': rule.enabled }">{{ sellerName(rule.seller) }}</td>
            <td class="item">{{ rule.item }}</td>
            <td class="category">{{ copyText(rule.category) }}</td>
            <td class="rate tabular-nums">
              <span class="rate-label text-xs text-muted">{{ copyText('tax') }}</span>
              {{ rule.tax_bps === null ? copyText('exempt') : rule.tax_bps / 100 + '%' }}
            </td>
            <td class="fee tabular-nums">
              <span class="rate-label text-xs text-muted">{{ copyText('fee') }}</span>
              <span v-if="rule.fee_bps" :class="{ 'font-medium text-highlighted': rule.enabled }">{{ rule.fee_bps / 100 }}%</span>
              <span v-else class="text-muted">{{ copyText('noFee') }}</span>
            </td>
            <td class="enabled text-center">
              <Toggle v-model="rule.enabled" :aria-label="actionLabel('enabled', rule)" :disabled="locked" />
            </td>
            <td class="actions">
              <div class="flex items-center justify-end gap-1">
                <button type="button" class="btn btn-ghost btn-icon" :title="copyText('edit')" :aria-label="actionLabel('edit', rule)"
                  :disabled="locked" @click="editor = { mode: 'edit', rule }">
                  <Icon name="edit" size="sm" aria-hidden="true" />
                </button>
                <button type="button" class="btn btn-ghost btn-icon" :title="copyText('copy')" :aria-label="actionLabel('copy', rule)"
                  :disabled="locked || full" @click="editor = { mode: 'copy', rule }">
                  <Icon name="copy" size="sm" aria-hidden="true" />
                </button>
                <button type="button" class="btn btn-ghost btn-icon hover:text-error" :title="copyText('remove')"
                  :aria-label="actionLabel('remove', rule)" :disabled="locked" @click="removing = rule">
                  <Icon name="trash" size="sm" aria-hidden="true" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
      <div v-else class="flex min-h-44 flex-col items-center justify-center gap-1.5 border-t border-default p-4 text-center">
        <Icon name="document" size="lg" class="mb-1 text-muted" aria-hidden="true" />
        <p class="font-medium text-highlighted">{{ copyText('empty') }}</p>
        <p class="text-[13px] text-muted">{{ copyText(saved.rules.length ? 'restore' : 'fallback') }}</p>
        <button v-if="!saved.rules.length" type="button" class="btn btn-secondary mt-2" data-service-draft
          :disabled="locked" @click="addServiceDraft">{{ copyText('serviceDraft') }}</button>
      </div>

      <p v-if="!saved.rules.length && rules.length" class="border-t border-default px-4 py-3 text-[13px] text-muted sm:px-5">
        {{ copyText('verifyDraft') }}
      </p>
      <div v-if="saved.minimum_amount_cents !== undefined"
        class="flex flex-wrap items-center justify-between gap-3 border-t border-default px-4 py-4 sm:px-5">
        <div class="min-w-0 flex-1 basis-64">
          <label for="invoice-minimum" class="font-medium text-highlighted">{{ copyText('minimum') }}</label>
          <p class="mt-1 text-xs text-muted">{{ copyText('minimumHint') }}</p>
        </div>
        <div class="w-44">
          <Input id="invoice-minimum" v-model="minimum" inputmode="decimal" autocomplete="off"
            :disabled="locked" :error="minimumError" class="[&_.input-error-text]:sr-only">
            <template #prefix><span aria-hidden="true">¥</span></template>
          </Input>
        </div>
      </div>
      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-default px-4 py-4 sm:px-5">
        <div>
          <label for="invoice-days" class="font-medium text-highlighted">{{ copyText('days') }}</label>
          <p class="mt-1 text-xs text-muted">{{ copyText('hideDays') }}</p>
        </div>
        <div class="flex items-center gap-2">
          <div class="w-20">
            <Input id="invoice-days" v-model="days" type="number" :disabled="locked" />
          </div>
          <span class="text-[13px] text-muted">{{ copyText('unit') }}</span>
        </div>
      </div>

      <footer class="sticky bottom-0 z-10 flex flex-wrap items-center gap-3 border-t border-default bg-default px-4 py-3 sm:px-5">
        <p v-if="error || minimumError" role="alert" class="min-w-0 flex-1 basis-56 text-[13px] text-error">
          {{ error ? copyText(error) : minimumError }}
        </p>
        <p v-else role="status" class="text-[13px] text-muted">
          {{ pending === 'load' ? copyText('loading') : dirty ? copyText('unsaved') : result === 'saved' ? copyText('saved') : '' }}
        </p>
        <div class="ml-auto flex flex-wrap justify-end gap-2">
          <button type="button" class="btn btn-ghost" :disabled="!!pending" @click="dirty ? confirmReload = true : load()">
            {{ copyText('reload') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="!canSave" @click="save">
            {{ copyText(pending === 'save' ? 'saving' : 'save') }}
          </button>
        </div>
      </footer>

      <InvoiceRuleDialog :editor="editor" :rules="rules" @close="editor = undefined" @apply="applyRule" />
      <ConfirmDialog :show="!!removing" :title="copyText('remove')" danger :confirm-text="copyText('delete')" :cancel-text="copyText('cancel')"
        :message="removing ? copyText('confirmRemove', { rule: ruleLabel(removing) }) : ''"
        @cancel="removing = undefined" @confirm="removeRule" />
      <ConfirmDialog :show="confirmReload" :title="copyText('reload')" :message="copyText('discard')" :confirm-text="copyText('reload')"
        :cancel-text="copyText('cancel')" danger @cancel="confirmReload = false" @confirm="load" />
    </template>
  </section>
</template>

<style scoped>
.invoice-policy { container: invoice-policy / inline-size; }
footer { border-radius: 0 0 var(--su-panel-radius) var(--su-panel-radius); }
tr { border-top: 1px solid var(--ui-border); }
th, td { padding-inline: 10px; }
th { height: 38px; font-weight: 500; }
td { height: 58px; padding-block: 10px; overflow-wrap: anywhere; }
:is(th, td):first-child { padding-left: 20px; }
:is(th, td):last-child { padding-right: 20px; }
.rate-label { display: none; }
.actions > div { margin-right: -8px; }

@container invoice-policy (max-width: 816px) {
  table, tbody { display: block; }
  thead { display: none; }
  tr {
    display: grid;
    grid-template-columns: auto auto minmax(0, 1fr) auto;
    grid-template-areas: "seller seller seller enabled" "item item item item" "category rate fee actions";
    gap: 4px 16px;
    align-items: center;
    padding: 14px 16px 10px;
  }
  tr > td, tr > td:first-child, tr > td:last-child { min-width: 0; height: auto; padding: 0; }
  .seller { grid-area: seller; font-size: 14px; }
  .item { grid-area: item; color: var(--ui-text-muted); }
  .category { grid-area: category; }
  .rate { grid-area: rate; }
  .fee { grid-area: fee; }
  .rate-label { display: inline; margin-right: 4px; }
  .enabled { grid-area: enabled; text-align: right; }
  .actions { grid-area: actions; }
  .actions button { min-height: 38px; min-width: 38px; }
}
@container invoice-policy (max-width: 500px) {
  tr {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-areas: "seller enabled" "item item" "rate fee" "category actions";
    gap: 6px 10px;
  }
}
</style>
