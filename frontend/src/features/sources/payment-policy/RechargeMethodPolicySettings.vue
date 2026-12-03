<template>
  <section class="card" data-testid="recharge-method-policies">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
      <div>
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ text('title') }}</h2>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ text('hint') }}</p>
      </div>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || !!draft" @click="load">
        {{ t('common.refresh') }}
      </button>
    </div>
    <p v-if="loading" class="px-4 py-3 text-sm text-gray-500" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="loadError" class="px-4 py-3 text-sm text-red-600 dark:text-red-400" role="alert">{{ loadError }}</p>
    <p v-else-if="rows.length === 0" class="px-4 py-3 text-sm text-gray-500 dark:text-gray-400">{{ text('empty') }}</p>
    <div v-else class="overflow-x-auto">
      <table class="w-full text-left text-sm">
        <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-800 dark:text-gray-400">
          <tr>
            <th scope="col" class="px-4 py-2 font-medium">{{ t('payment.paymentMethod') }}</th>
            <th scope="col" class="px-4 py-2 font-medium">{{ text('source') }}</th>
            <th scope="col" class="px-4 py-2 font-medium">{{ t('payment.fee') }}</th>
            <th scope="col" class="px-4 py-2 font-medium">{{ text('benefit') }}</th>
            <th scope="col" class="px-4 py-2"><span class="sr-only">{{ t('common.edit') }}</span></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
          <tr v-for="[id, row] in rows" :key="id" :data-testid="`recharge-policy-${id}`">
            <th scope="row" class="px-4 py-2 font-medium text-gray-900 dark:text-white">{{ methodName(id, row.display_name) }}</th>
            <td class="px-4 py-2 text-gray-700 dark:text-gray-300">
              {{ row.route_sources?.map(sourceName).join(', ') || '—' }}
              <span v-if="row.currency" class="block text-xs text-gray-500 dark:text-gray-400">{{ row.currency }}</span>
            </td>
            <td class="px-4 py-2 text-gray-700 dark:text-gray-300">
              {{ row.fee_rate }}%
              <span class="block text-xs text-gray-500 dark:text-gray-400">{{ text(row.fee_source === 'global' ? 'inherit' : 'override') }}</span>
            </td>
            <td class="px-4 py-2 text-gray-700 dark:text-gray-300">
              {{ text(`mode.${row.benefit_mode}`) }}
              <span v-if="row.benefit_tiers?.length" class="text-xs">· {{ text('tierCount', { count: row.benefit_tiers.length }) }}</span>
              <span class="block text-xs text-gray-500 dark:text-gray-400">{{ text(row.benefit_source === 'global' ? 'inherit' : 'override') }}</span>
            </td>
            <td class="px-4 py-2 text-right">
              <button type="button" class="btn btn-secondary btn-sm" :aria-label="text('editTitle', { method: methodName(id, row.display_name) })" @click="edit(id)">
                {{ t('common.edit') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <BaseDialog
    v-if="draft"
    :show="true"
    :title="text('editTitle', { method: methodName(draft.id, data?.visible_methods?.[draft.id]?.display_name) })"
    :close-on-escape="!saving"
    :show-close-button="!saving"
    width="wide"
    @close="close"
  >
    <fieldset :disabled="saving" class="space-y-4">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label for="recharge-policy-fee-mode" class="input-label">{{ t('payment.fee') }}</label>
          <Select
            id="recharge-policy-fee-mode"
            :model-value="draft.feeMode"
            :options="feeOptions"
            :aria-label="t('payment.fee')"
            :disabled="saving"
            @update:model-value="setFeeMode"
          />
        </div>
        <div v-if="draft.feeMode === 'override'">
          <label for="recharge-policy-fee" class="input-label">{{ text('feeRate') }}</label>
          <input id="recharge-policy-fee" v-model="draft.feeRate" class="input" type="text" inputmode="decimal" aria-describedby="recharge-policy-fee-hint" />
          <p id="recharge-policy-fee-hint" class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ text('feeHint') }}</p>
        </div>
      </div>
      <div>
        <label for="recharge-policy-benefit" class="input-label">{{ text('benefit') }}</label>
        <Select
          id="recharge-policy-benefit"
          :model-value="draft.benefitMode"
          :options="benefitOptions"
          :aria-label="text('benefit')"
          :disabled="saving"
          @update:model-value="setBenefitMode"
        />
      </div>
      <RechargeBonusTierEditor v-if="draft.benefitMode === 'bonus' || draft.benefitMode === 'discount'" v-model="draft.tiers" :mode="draft.benefitMode" embedded />
      <div>
        <label for="recharge-policy-notice-mode" class="input-label">{{ text('notice') }}</label>
        <Select
          id="recharge-policy-notice-mode"
          :model-value="draft.noticeMode"
          :options="noticeOptions"
          :aria-label="text('notice')"
          :disabled="saving"
          @update:model-value="setNoticeMode"
        />
        <textarea
          v-if="draft.noticeMode === 'override'"
          v-model="draft.notice"
          :aria-label="text('notice')"
          :placeholder="text('noticeHint')"
          class="input mt-2"
          rows="3"
        />
        <p v-else class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ text('noticeDefaultHint') }}</p>
      </div>
      <p v-if="saveError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ saveError }}</p>
    </fieldset>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
      <button v-if="conflict" type="button" class="btn btn-primary" @click="reloadAfterConflict">{{ text('reloadAfterConflict') }}</button>
      <button v-else type="button" class="btn btn-primary" data-testid="save-recharge-policy" :disabled="saving" @click="save">
        {{ t(saving ? 'common.saving' : 'common.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import RechargeBonusTierEditor from '@/components/admin/settings/RechargeBonusTierEditor.vue'
import { adminPaymentAPI, type RechargeMethodPolicies } from '@/api/admin/payment'
import { METHOD_ORDER } from '@/components/payment/providerConfig'
import { useAppStore } from '@/stores'
import type { RechargeMethodPolicy } from '@/types/payment'
import { extractApiErrorCode, extractI18nErrorMessage } from '@/utils/apiError'
import {
  MAX_RECHARGE_BONUS_TIERS,
  isDuplicateRechargeBonusMinAmount,
  isRechargeBonusMinAmountValid,
  isRechargeBonusPercentValidForMode,
  sanitizeRechargeBonusTiersForSubmit,
  type RechargeBonusTierDraft,
} from '@/utils/rechargeBonus'

const props = defineProps<{ refreshKey?: number }>()
const { t } = useI18n()
const appStore = useAppStore()
const text = (key: string, params: Record<string, unknown> = {}) => t(`admin.settings.payment.methodPolicies.${key}`, params)
const data = shallowRef<RechargeMethodPolicies>()
const loading = ref(false)
const loadError = ref('')
const saving = ref(false)
const saveError = ref('')
const conflict = ref(false)
let loadNumber = 0
let pendingRefresh = false

interface PolicyDraft {
  id: string
  revision: string
  feeMode: RechargeMethodPolicy['fee_mode']
  feeRate: string
  benefitMode: RechargeMethodPolicy['benefit_mode']
  tiers: RechargeBonusTierDraft[]
  noticeMode: RechargeMethodPolicy['notice_mode']
  notice: string
}
const draft = ref<PolicyDraft>()
const feeOptions = computed(() => [
  { value: 'inherit', label: text('inherit') },
  { value: 'override', label: text('override') },
])
const benefitOptions = computed(() => [
  { value: 'inherit', label: text('inherit') },
  ...(['off', 'bonus', 'discount'] as const).map((mode) => ({ value: mode, label: text(`mode.${mode}`) })),
])
const noticeOptions = computed(() => [
  { value: 'inherit', label: text('noticeDefault') },
  { value: 'override', label: text('override') },
])

function setFeeMode(value: unknown) {
  if (draft.value && (value === 'inherit' || value === 'override')) draft.value.feeMode = value
}

function setBenefitMode(value: unknown) {
  if (draft.value && (value === 'inherit' || value === 'off' || value === 'bonus' || value === 'discount')) {
    draft.value.benefitMode = value
  }
}

function setNoticeMode(value: unknown) {
  if (draft.value && (value === 'inherit' || value === 'override')) draft.value.noticeMode = value
}

const order: readonly string[] = METHOD_ORDER
const rank = (id: string) => order.includes(id) ? order.indexOf(id) : order.length
const rows = computed(() => Object.entries(data.value?.visible_methods ?? {}).sort(([left], [right]) =>
  rank(left) - rank(right) || left.localeCompare(right),
))

const methodName = (id: string, label?: string) => label || t(`payment.methods.${id}`, id)
function sourceName(source: string): string {
  const labels: Record<string, string> = {
    alipay: 'providerAlipay', wxpay: 'providerWxpay', easypay: 'providerEasypay',
    stripe: 'providerStripe', airwallex: 'providerAirwallex',
  }
  return labels[source] ? t(`admin.settings.payment.${labels[source]}`) : source
}

async function load() {
  pendingRefresh = false
  const request = ++loadNumber
  loading.value = true
  loadError.value = ''
  try {
    const response = await adminPaymentAPI.getRechargeMethodPolicies()
    if (request === loadNumber) data.value = response.data
  } catch (error: unknown) {
    if (request === loadNumber) loadError.value = extractI18nErrorMessage(error, t, 'payment.errors', text('loadError'))
  } finally {
    if (request === loadNumber) loading.value = false
  }
}

watch(() => props.refreshKey, () => {
  if (draft.value) pendingRefresh = true
  else void load()
}, { immediate: true })

function edit(id: string) {
  if (!data.value || loading.value) return
  const policy = data.value.methods[id]
  saveError.value = ''
  conflict.value = false
  draft.value = {
    id,
    revision: data.value.revision,
    feeMode: policy?.fee_mode || 'inherit',
    feeRate: String(policy?.fee_rate ?? data.value.visible_methods[id]?.fee_rate ?? ''),
    benefitMode: policy?.benefit_mode || 'inherit',
    tiers: policy?.benefit_tiers?.map((tier) => ({ ...tier })) ?? [],
    noticeMode: policy?.notice_mode || 'inherit',
    notice: policy?.notice ?? '',
  }
}

function close() {
  if (saving.value) return
  draft.value = undefined
  if (pendingRefresh) void load()
}

function reloadAfterConflict() {
  draft.value = undefined
  void load()
}

async function save() {
  const current = draft.value
  if (!current || !data.value || saving.value || conflict.value) return
  const { id, revision, feeMode, feeRate, benefitMode, tiers, noticeMode, notice } = current
  const policy: RechargeMethodPolicy = { fee_mode: feeMode, benefit_mode: benefitMode, notice_mode: noticeMode }
  if (feeMode === 'override') {
    if (!/^\d+(?:\.\d{1,2})?$/.test(feeRate.trim()) || Number(feeRate) > 100) {
      saveError.value = text('feeHint')
      return
    }
    policy.fee_rate = Number(feeRate)
  }
  if (benefitMode === 'bonus' || benefitMode === 'discount') {
    if (tiers.length === 0 || tiers.length > MAX_RECHARGE_BONUS_TIERS || tiers.some((tier, index) =>
      !isRechargeBonusMinAmountValid(tier.min_amount) || !isRechargeBonusPercentValidForMode(tier.bonus_percent, benefitMode) ||
      isDuplicateRechargeBonusMinAmount(tiers, index),
    )) {
      saveError.value = text('tiersRequired')
      return
    }
    policy.benefit_tiers = sanitizeRechargeBonusTiersForSubmit(tiers)
  }
  if (noticeMode === 'override') policy.notice = notice
  const methods = { ...data.value.methods }
  if (feeMode === 'inherit' && benefitMode === 'inherit' && noticeMode === 'inherit') delete methods[id]
  else methods[id] = policy

  saving.value = true
  saveError.value = ''
  try {
    data.value = (await adminPaymentAPI.updateRechargeMethodPolicies({ revision, methods })).data
    draft.value = undefined
    appStore.showSuccess(text('saved'))
    if (pendingRefresh) void load()
  } catch (error: unknown) {
    conflict.value = extractApiErrorCode(error) === 'RECHARGE_METHOD_POLICIES_CONFLICT'
    saveError.value = conflict.value ? text('conflict') : extractI18nErrorMessage(error, t, 'payment.errors', text('saveError'))
  } finally {
    saving.value = false
  }
}
</script>
