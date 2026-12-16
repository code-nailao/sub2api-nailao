<template>
  <BaseDialog
    :show="show"
    :title="isDeposit ? t('admin.users.deposit') : t('admin.users.withdraw')"
    width="narrow"
    :close-on-escape="!submitting"
    @close="close"
  >
    <form v-if="user" id="balance-form" class="space-y-5" @submit.prevent="submit">
      <div class="min-w-0 text-sm">
        <p class="min-w-0 select-all overflow-x-auto whitespace-nowrap font-medium text-highlighted [overflow-wrap:anywhere]">{{ user.email }}</p>
        <p class="mt-1 text-muted">
          {{ t('admin.users.currentBalance') }}
          <span class="ms-1 select-all tabular-nums text-default">{{ symbol }}{{ formatBalance(user.balance) }}</span>
        </p>
      </div>

      <div v-if="isDeposit">
        <div class="grid gap-3 min-[400px]:grid-cols-2">
          <div v-for="field in fields" :key="field.name" class="min-w-0">
            <label class="input-label" :for="field.name">{{ t(field.label) }}</label>
            <UInput
              :id="field.name"
              v-model="form[field.name]"
              :name="field.name"
              inputmode="decimal"
              autocomplete="off"
              required
              :readonly="submitting || uncertain"
              :aria-invalid="field.invalid"
              aria-describedby="deposit-hint"
              variant="none"
              class="flex w-full"
              :ui="{
                base: ['input h-[var(--su-control-height)] ps-8 tabular-nums', field.invalid && 'input-error'],
                leading: 'pointer-events-none ps-3 text-muted'
              }"
              @focus="selectZero"
            >
              <template #leading><span aria-hidden="true">¥</span></template>
            </UInput>
          </div>
        </div>
        <p
          id="deposit-hint"
          class="mt-2 min-h-8 text-xs/4 sm:min-h-4"
          :class="error ? 'text-error' : uncertain ? 'text-warning' : 'text-muted'"
          role="status"
        >
          {{ error || (uncertain ? t('admin.users.depositUncertain') : t('admin.users.depositHint')) }}
        </p>
        <label class="mt-3 block">
          <span class="input-label">{{ t('admin.users.notes') }}</span>
          <textarea v-model="form.notes" rows="2" class="input resize-y" :readonly="submitting || uncertain" />
        </label>
      </div>

      <template v-else>
        <div>
          <label class="input-label" for="withdraw-amount">{{ t('admin.users.withdrawAmount') }}</label>
          <div class="flex gap-2">
            <div class="relative min-w-0 flex-1">
              <span class="pointer-events-none absolute start-3 top-1/2 -translate-y-1/2 text-muted">$</span>
              <input
                id="withdraw-amount" v-model="form.withdraw" type="number" inputmode="decimal"
                step="any" min="0" required class="input ps-8 tabular-nums" :disabled="submitting"
              />
            </div>
            <button type="button" class="btn btn-secondary shrink-0" :disabled="submitting" @click="form.withdraw = user.balance">
              {{ t('admin.users.withdrawAll') }}
            </button>
          </div>
        </div>
        <div>
          <label class="input-label" for="withdraw-notes">{{ t('admin.users.notes') }}</label>
          <textarea id="withdraw-notes" v-model="form.notes" rows="3" class="input" :disabled="submitting" />
        </div>
      </template>

      <dl class="space-y-2 border-t border-default pt-4 text-sm tabular-nums" aria-live="polite">
        <div v-if="isDeposit" class="flex items-center justify-between gap-3">
          <dt class="shrink-0 text-muted">{{ t('admin.users.depositPrincipal') }}</dt>
          <dd class="min-w-0 select-all overflow-x-auto whitespace-nowrap font-medium text-highlighted">{{ principal }}</dd>
        </div>
        <div class="flex items-center justify-between gap-3">
          <dt class="shrink-0 text-muted">{{ isDeposit ? t('admin.users.depositBalance') : t('admin.users.newBalance') }}</dt>
          <dd class="min-w-0 select-all overflow-x-auto whitespace-nowrap font-semibold text-highlighted">{{ afterBalance }}</dd>
        </div>
      </dl>
    </form>

    <template #footer>
      <button
        v-if="isDeposit" type="button" class="btn btn-ghost btn-icon me-auto"
        :disabled="!canSubmit || uncertain" :title="t('admin.users.copyDeposit')"
        :aria-label="t('admin.users.copyDeposit')" @click="copyDetails"
      >
        <Icon name="copy" size="sm" aria-hidden="true" />
      </button>
      <button type="button" class="btn btn-secondary" :disabled="submitting" @click="close">
        {{ t('common.cancel') }}
      </button>
      <button
        type="submit" form="balance-form" class="btn min-w-24"
        :class="isDeposit ? 'btn-primary' : 'btn-danger'" :disabled="!canSubmit"
      >
        <span class="grid">
          <span class="invisible col-start-1 row-start-1" aria-hidden="true">{{ confirmText }}</span>
          <span class="col-start-1 row-start-1">
            {{ submitting ? t('common.saving') : uncertain ? t('admin.users.retryDeposit') : confirmText }}
          </span>
        </span>
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useSessionStorage } from '@vueuse/core'
import UInput from '@nuxt/ui/components/Input.vue'
import { adminAPI } from '@/api/admin'
import { balanceCents, type BalanceCredit } from '@/api/admin/users'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { AdminUser } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ show: boolean, user: AdminUser | null, operation: 'add' | 'subtract' }>()
const emit = defineEmits<{ close: [], success: [] }>()
const { t } = useI18n()
const appStore = useAppStore()
const auth = useAuthStore()
const { copyToClipboard } = useClipboard()

const isDeposit = computed(() => props.operation === 'add')
const symbol = computed(() => isDeposit.value ? '¥' : '$')
const form = reactive({ total: '0', bonus: '0', withdraw: 0, notes: '' })
const submitting = ref(false)
const uncertain = ref(false)

// Persist before sending so a refresh, including one during a timeout, keeps the same request.
type PendingCredit = BalanceCredit & { totalCents: number, notes?: string }
const pending = useSessionStorage<Record<string, PendingCredit>>('sub2api:admin:pending-credits', {}, {
  flush: 'sync', writeDefaults: false
})
const scope = computed(() => `${auth.user?.id}:${props.user?.id}`)

watch([() => props.show, scope, isDeposit], ([show, key, deposit]) => {
  if (!show) return
  const previous = deposit ? pending.value[key] : undefined
  uncertain.value = !!previous
  form.total = previous ? String(previous.totalCents / 100) : '0'
  form.bonus = previous ? String(previous.bonus_cents / 100) : '0'
  form.withdraw = 0
  form.notes = previous?.notes ?? ''
}, { immediate: true })

const total = computed(() => balanceCents(form.total))
const bonus = computed(() => balanceCents(form.bonus))
const exceedsTotal = computed(() => total.value != null && bonus.value != null && bonus.value > total.value)
const fields = computed(() => [
  { name: 'total', label: 'admin.users.depositAmount', invalid: total.value == null },
  { name: 'bonus', label: 'admin.users.depositBonus', invalid: bonus.value == null || exceedsTotal.value }
] as const)
const error = computed(() => {
  if (total.value == null || bonus.value == null) return t('admin.users.depositPrecision')
  return exceedsTotal.value ? t('admin.users.depositBonusExceeded') : ''
})
const canSubmit = computed(() => !!props.user && !submitting.value && (isDeposit.value
  ? !!auth.user?.id && !!total.value && !error.value
  : Number.isFinite(form.withdraw) && form.withdraw > 0))
const confirmText = computed(() => isDeposit.value ? t('admin.users.confirmDeposit') : t('admin.users.confirmWithdraw'))

const formatBalance = new Intl.NumberFormat('en-US', {
  useGrouping: false, minimumFractionDigits: 2, maximumFractionDigits: 8
}).format
const principal = computed(() => total.value == null || bonus.value == null || exceedsTotal.value
  ? '—' : `¥${((total.value - bonus.value) / 100).toFixed(2)}`)
const afterBalance = computed(() => {
  // A refreshed balance might already include a credit awaiting confirmation.
  if (!props.user || uncertain.value || (isDeposit.value && total.value == null)) return '—'
  const change = isDeposit.value ? (total.value ?? 0) / 100 : -form.withdraw
  const value = props.user.balance + change
  return symbol.value + formatBalance(Math.abs(value) < 1e-10 ? 0 : value)
})

function selectZero(event: FocusEvent) {
  const input = event.target as HTMLInputElement
  if (input.value === '0') input.select()
}

function copyDetails() {
  if (!total.value || bonus.value == null || error.value || uncertain.value) return
  void copyToClipboard([
    `${t('admin.users.depositAmount')} ¥${(total.value / 100).toFixed(2)}`,
    `${t('admin.users.depositBonus')} ¥${(bonus.value / 100).toFixed(2)}`,
    `${t('admin.users.depositPrincipal')} ${principal.value}`,
    `${t('admin.users.depositBalance')} ${afterBalance.value}`
  ].join('\n'))
}

function close() {
  if (!submitting.value) emit('close')
}

async function submit() {
  if (!props.show || !props.user || !canSubmit.value) return
  const { id, balance } = props.user
  if (!isDeposit.value && form.withdraw > balance) {
    appStore.showError(t('admin.users.insufficientBalance'))
    return
  }

  const key = scope.value
  const previous = pending.value[key]
  const deposit = isDeposit.value
  submitting.value = true
  try {
    if (deposit) {
      if (!total.value || bonus.value == null) return
      const credit = previous ?? {
        totalCents: total.value, notes: form.notes, bonus_cents: bonus.value, credit_ref: crypto.randomUUID()
      }
      pending.value[key] = credit
      await adminAPI.users.updateBalance(id, credit.totalCents / 100, 'add', credit.notes ?? '', {
        bonus_cents: credit.bonus_cents, credit_ref: credit.credit_ref
      })
      delete pending.value[key]
    } else {
      await adminAPI.users.updateBalance(id, form.withdraw, 'subtract', form.notes)
    }
    appStore.showSuccess(t('common.success'))
    emit('success')
    if (scope.value === key && isDeposit.value === deposit) emit('close')
  } catch (e) {
    if (deposit && pending.value[key]) {
      const status = (e as { status?: number } | null)?.status
      // A rejection on a later retry cannot resolve an earlier unknown outcome.
      if (!previous && status && status >= 400 && status < 500 && status !== 408 && status !== 409) {
        delete pending.value[key]
      } else if (scope.value === key && isDeposit.value) {
        uncertain.value = true
      }
    }
    appStore.showError(extractApiErrorMessage(e, t('common.error')))
  } finally {
    submitting.value = false
  }
}
</script>
