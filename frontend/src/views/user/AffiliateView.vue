<template>
  <AppLayout>
    <div class="space-y-6">
      <MetricGrid :columns="4" :loading="loading">
        <MetricCell
          icon="gift"
          :label="t('affiliate.stats.rebateRate')"
          :value="formattedRebateRate"
          tone="accent"
        >
          <template #detail>{{ t('affiliate.stats.rebateRateHint') }}</template>
        </MetricCell>
        <MetricCell
          icon="users"
          :label="t('affiliate.stats.invitedUsers')"
          :value="detail?.aff_count?.toLocaleString() ?? '—'"
        />
        <MetricCell
          icon="dollar"
          :label="t('affiliate.stats.availableQuota')"
          :value="detail?.aff_quota == null ? '—' : formatCurrency(detail.aff_quota)"
          tone="success"
        />
        <MetricCell
          icon="trendingUp"
          :label="t('affiliate.stats.totalQuota')"
          :value="detail?.aff_history_quota == null ? '—' : formatCurrency(detail.aff_history_quota)"
        >
          <template v-if="detail && detail.aff_frozen_quota > 0" #detail>
            {{ t('affiliate.stats.frozenQuota') }}: {{ formatCurrency(detail.aff_frozen_quota) }}
          </template>
        </MetricCell>
      </MetricGrid>

      <template v-if="detail">
        <div class="card card-body">
          <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('affiliate.title') }}</h3>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.description') }}</p>

          <div class="mt-5 grid gap-4 md:grid-cols-2">
            <div class="min-w-0 space-y-2">
              <p class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('affiliate.yourCode') }}</p>
              <div class="flex flex-col items-stretch gap-2 rounded-[var(--su-control-radius)] border border-default bg-muted px-3 py-2 sm:flex-row sm:items-center">
                <code class="min-w-0 select-all break-all text-sm font-semibold text-highlighted sm:flex-1 sm:truncate" :title="detail.aff_code">{{ detail.aff_code }}</code>
                <button type="button" class="btn btn-secondary btn-sm w-full sm:w-auto sm:shrink-0" @click="copyCode">
                  <Icon name="copy" size="sm" />
                  <span>{{ t('affiliate.copyCode') }}</span>
                </button>
              </div>
            </div>

            <div class="min-w-0 space-y-2">
              <p class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('affiliate.inviteLink') }}</p>
              <div class="flex flex-col items-stretch gap-2 rounded-[var(--su-control-radius)] border border-default bg-muted px-3 py-2 sm:flex-row sm:items-center">
                <code class="min-w-0 select-all break-all text-sm text-default sm:flex-1 sm:truncate" :title="inviteLink">{{ inviteLink }}</code>
                <button type="button" class="btn btn-secondary btn-sm w-full sm:w-auto sm:shrink-0" @click="copyInviteLink">
                  <Icon name="copy" size="sm" />
                  <span>{{ t('affiliate.copyLink') }}</span>
                </button>
              </div>
            </div>
          </div>

          <div class="mt-5 border-t border-default pt-4">
            <p class="text-sm font-medium text-highlighted">{{ t('affiliate.tips.title') }}</p>
            <ol class="mt-2 list-decimal space-y-1 pl-5 text-sm text-muted">
              <li>{{ t('affiliate.tips.line1') }}</li>
              <li>{{ t('affiliate.tips.line2', { rate: formattedRebateRate }) }}</li>
              <li>{{ t('affiliate.tips.line3') }}</li>
              <li v-if="detail.aff_frozen_quota > 0">{{ t('affiliate.tips.line4') }}</li>
            </ol>
          </div>
        </div>

        <div class="card card-body">
          <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('affiliate.transfer.title') }}</h3>
              <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.transfer.description') }}</p>
            </div>
            <button
              type="button"
              class="btn btn-primary shrink-0"
              :aria-busy="transferring"
              :disabled="transferring || detail.aff_quota <= 0"
              @click="transferQuota"
            >
              <Icon v-if="transferring" name="refresh" size="sm" class="motion-safe:animate-spin" />
              <Icon v-else name="dollar" size="sm" />
              <span>{{ transferring ? t('affiliate.transfer.transferring') : t('affiliate.transfer.button') }}</span>
            </button>
          </div>
          <p v-if="detail.aff_quota <= 0" class="mt-3 text-sm text-amber-800 dark:text-amber-300">
            {{ t('affiliate.transfer.empty') }}
          </p>
        </div>

        <div ref="history" class="card card-body scroll-mt-20">
          <div class="tabs w-fit max-w-full" role="group" :aria-label="t('affiliate.title')">
            <button ref="recordsTab" type="button" class="tab" :class="{ 'tab-active': showRecords }" :aria-pressed="showRecords"
              @click="showRecords = true">{{ t('affiliate.records.title') }}</button>
            <button id="invitees-title" type="button" class="tab" :class="{ 'tab-active': !showRecords }"
              :aria-pressed="!showRecords" @click="showRecords = false; selectedInvitee = null">{{ t('affiliate.invitees.title') }}</button>
          </div>
          <RebateRecords v-if="showRecords" ref="records" :invitee="selectedInvitee" @clear="selectedInvitee = null" />
          <div v-else-if="detail.invitees.length === 0" class="mt-4 rounded-xl border border-dashed border-gray-300 p-6 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400">
            {{ t('affiliate.invitees.empty') }}
          </div>
          <div v-else class="mt-4">
            <table class="invitees w-full table-fixed text-left text-sm" aria-labelledby="invitees-title">
              <thead class="sr-only sm:not-sr-only">
                <tr class="border-b border-gray-200 text-gray-500 dark:border-dark-700 dark:text-dark-400">
                  <th scope="col" class="w-[30%] px-3 py-2 font-medium">{{ t('affiliate.invitees.columns.email') }}</th>
                  <th scope="col" class="px-3 py-2 font-medium">{{ t('affiliate.invitees.columns.username') }}</th>
                  <th scope="col" class="px-3 py-2 text-right font-medium">{{ t('affiliate.invitees.columns.rebate') }}</th>
                  <th scope="col" class="px-3 py-2 font-medium">{{ t('affiliate.invitees.columns.joinedAt') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="item in detail.invitees"
                  :key="item.user_id"
                  class="border-b border-default last:border-b-0"
                >
                  <td class="text-highlighted">{{ item.email || '-' }}</td>
                  <td class="text-default">{{ item.username || '-' }}</td>
                  <td class="text-right font-medium tabular-nums text-emerald-700 dark:text-emerald-400">
                    <span class="block text-xs text-muted sm:hidden" aria-hidden="true">{{ t('affiliate.invitees.columns.rebate') }}</span>
                    {{ formatCurrency(item.total_rebate) }}
                    <button type="button" class="ml-auto mt-1 flex items-center rounded text-xs text-primary hover:underline"
                      @click="viewRebates(item)">
                      {{ t('affiliate.records.view') }}
                      <Icon name="chevronRight" size="sm" aria-hidden="true" />
                    </button>
                  </td>
                  <td class="text-muted">{{ formatDateTime(item.created_at) || '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>
      <div v-else-if="!loading" role="alert" class="card flex flex-wrap items-center justify-between gap-3 p-6 text-sm">
        {{ t('affiliate.loadFailed') }}
        <button type="button" class="btn btn-secondary btn-sm" @click="loadAffiliateDetail()">
          {{ t('common.refresh') }}
        </button>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import RebateRecords from '@/features/sources/rebates/RebateRecords.vue'
import userAPI from '@/api/user'
import type { AffiliateInvitee, UserAffiliateDetail } from '@/types'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useClipboard } from '@/composables/useClipboard'
import { formatCurrency, formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const { copyToClipboard } = useClipboard()

const loading = ref(true)
const transferring = ref(false)
const detail = ref<UserAffiliateDetail | null>(null)
const showRecords = ref(true)
const selectedInvitee = ref<AffiliateInvitee | null>(null)
const history = ref<HTMLElement>()
const recordsTab = ref<HTMLButtonElement>()
const records = ref<InstanceType<typeof RebateRecords>>()
let detailRequest = 0

async function viewRebates(invitee: AffiliateInvitee) {
  selectedInvitee.value = invitee
  showRecords.value = true
  await nextTick()
  recordsTab.value?.focus({ preventScroll: true })
  history.value?.scrollIntoView?.({ block: 'start' })
}

const inviteLink = computed(() => {
  if (!detail.value) return ''
  if (typeof window === 'undefined') return `/register?aff=${encodeURIComponent(detail.value.aff_code)}`
  return `${window.location.origin}/register?aff=${encodeURIComponent(detail.value.aff_code)}`
})

// Rebate rate is a percentage in the range [0, 100]; backend already clamps it.
// We trim trailing zeros (e.g. 20.00 → "20", 12.50 → "12.5") for a cleaner UI.
const formattedRebateRate = computed(() => {
  const rate = detail.value?.effective_rebate_rate_percent
  return rate == null ? '—' : `${Math.round(rate * 100) / 100}%`
})

async function loadAffiliateDetail(silent = false): Promise<void> {
  const request = ++detailRequest
  if (!silent) {
    loading.value = true
  }
  try {
    const result = await userAPI.getAffiliateDetail()
    if (request !== detailRequest) return
    if (result.user_id !== authStore.user?.id) return
    detail.value = result
  } catch (error) {
    if (request === detailRequest) appStore.showError(extractApiErrorMessage(error, t('affiliate.loadFailed')))
  } finally {
    if (!silent && request === detailRequest) {
      loading.value = false
    }
  }
}

async function copyCode(): Promise<void> {
  if (!detail.value?.aff_code) return
  await copyToClipboard(detail.value.aff_code, t('affiliate.codeCopied'))
}

async function copyInviteLink(): Promise<void> {
  if (!inviteLink.value) return
  await copyToClipboard(inviteLink.value, t('affiliate.linkCopied'))
}

async function transferQuota(): Promise<void> {
  if (!detail.value || detail.value.aff_quota <= 0 || transferring.value) return
  transferring.value = true
  const owner = detail.value.user_id
  try {
    const resp = await userAPI.transferAffiliateQuota()
    if (detail.value?.user_id !== owner) return
    appStore.showSuccess(t('affiliate.transfer.success', { amount: formatCurrency(resp.transferred_quota) }))
    records.value?.refresh()
    await Promise.all([
      loadAffiliateDetail(true),
      authStore.refreshUser().catch(() => undefined),
    ])
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('affiliate.transferFailed')))
  } finally {
    transferring.value = false
  }
}

watch(() => authStore.user?.id, (userID) => {
  detail.value = null
  selectedInvitee.value = null
  showRecords.value = true
  if (!userID) {
    ++detailRequest
    loading.value = true
    return
  }
  void loadAffiliateDetail()
}, { immediate: true })
</script>

<style scoped>
.invitees td {
  padding: .75rem;
  overflow-wrap: anywhere;
}
@media (max-width: 639px) {
  .invitees, .invitees tbody { display: block; }
  .invitees tbody tr {
    display: grid;
    grid-template-columns: minmax(0, 1fr) fit-content(45%);
    gap: .25rem .75rem;
    padding: .75rem 0;
  }
  .invitees td { padding: 0; }
  .invitees td:nth-child(3) { grid-column: 2; grid-row: 1 / span 2; align-self: center; }
  .invitees td:last-child { grid-column: 1 / -1; font-size: .75rem; }
}
</style>
