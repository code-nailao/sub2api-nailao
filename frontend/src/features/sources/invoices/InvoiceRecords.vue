<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useEventBus } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import { invoicesAPI, type Invoice, type InvoiceStageFilter, type InvoiceTerms } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import AdminRequesterCell from '@/features/sources/console/AdminRequesterCell.vue'
import InvoiceDownload from './InvoiceDownload.vue'
import InvoiceDetail from './InvoiceDetail.vue'
import InvoiceListState from './InvoiceListState.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import { useSupportAccess } from '../console/useSupportAccess'
import { getInvoiceStage, useInvoiceProgress } from './invoiceProgress'
import { feeCents, useInvoiceTermsText } from './invoiceTermsText'
import { useInvoiceI18n } from './messages'
import { money, useInvoicePage } from './useInvoicePage'

const props = defineProps<{ admin: boolean }>()
const { t: copyText, locale } = useInvoiceI18n()
const { stageLabel } = useInvoiceProgress(locale)
const { termsText, taxRate, feeLabel } = useInvoiceTermsText()
const app = useAppStore()
const { handleAccessError } = useSupportAccess()
const stages = ['unprocessed', 'processing', 'awaiting_delivery', 'delivered', 'rejected'] as const
const filterOptions = computed(() => {
  const options: { value: InvoiceStageFilter, label: string }[] = [
    { value: '', label: copyText('allRecords') },
    ...stages.map(value => ({ value, label: stageLabel(value, props.admin) }))
  ]
  if (props.admin) options.unshift({ value: 'open', label: locale.value.startsWith('zh') ? '进行中' : 'In progress' })
  return options
})
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage<Invoice, InvoiceStageFilter>(props.admin ? 'open' : '', (query, stage) =>
    invoicesAPI.records({ ...query, stage }, props.admin))

// An administrator can now process an application directly from the bell.
if (props.admin) useEventBus<number>('sources-invoice-reviewed').on(() => { void refresh() })

const record = shallowRef<Invoice>()
const detail = ref<InstanceType<typeof InvoiceDetail>>()

function recordTax(terms: InvoiceTerms) {
  const rate = taxRate(terms.tax_bps)
  return feeCents(terms) && terms.tax_bps !== null ? `${termsText.value.rate} ${rate}` : rate
}

const adminActions = {
  unprocessed: 'process',
  processing: 'recordInvoice',
  awaiting_delivery: 'uploadOriginal',
  delivered: 'manageFiles',
  rejected: 'details'
} as const

function open(row: Invoice) {
  record.value = row
}

function reopened(row: Invoice) {
  open(row)
  void refresh()
}

// A notification can point outside the current page or active stage filter.
const route = useRoute()
const router = useRouter()
watch(() => route.query.invoice, async (raw, _, onCleanup) => {
  if (typeof raw !== 'string' || !/^[1-9]\d*$/.test(raw) || !Number.isSafeInteger(Number(raw))) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  const query = { ...route.query }
  delete query.invoice
  try {
    const item = await invoicesAPI.record(Number(raw), props.admin, controller.signal)
    if (controller.signal.aborted) return
    if (item) open(item)
    else app.showError(copyText('loadError'))
  } catch (error) {
    if (!controller.signal.aborted && !handleAccessError(error)) app.showError(copyText('loadError'))
  } finally {
    if (!controller.signal.aborted) void router.replace({ path: route.path, query, hash: route.hash })
  }
}, { immediate: true })

function close(reload: boolean) {
  record.value = undefined
  if (reload) void refresh()
}
</script>

<template>
  <div class="iv-tools" :lang="locale">
    <SearchInput v-model="search" :class="{ 'iv-admin-search': admin }"
      :placeholder="copyText(admin ? 'adminRecordSearch' : 'recordSearch')" @search="find" />
    <Select v-model="filter" class="iv-filter" :options="filterOptions"
      :searchable="false" :aria-label="copyText('status')" />
    <button class="btn btn-secondary size-9 shrink-0 p-0" :aria-label="copyText('refresh')" :disabled="loading" @click="refresh">
      <Icon name="refresh" size="sm" aria-hidden="true" />
    </button>
  </div>
  <section class="iv-panel iv-list" :aria-label="copyText('records')" :aria-busy="loading">
    <table class="iv-table iv-records" :class="{ 'iv-admin-records': admin }"
      :lang="locale" :aria-label="copyText('records')">
      <colgroup>
        <col class="iv-id-col" />
        <col v-if="admin" class="iv-requester-col" />
        <col />
        <col class="iv-amount-col" />
        <col class="iv-progress-col" />
        <col class="iv-action-col" />
      </colgroup>
      <thead>
        <tr>
          <th scope="col">{{ copyText('requestNo') }}</th>
          <th v-if="admin" scope="col">{{ copyText('applicant') }}</th>
          <th scope="col">{{ copyText('headers') }}</th>
          <th scope="col" class="iv-right iv-record-amount">{{ copyText('amount') }}</th>
          <th scope="col">{{ copyText('status') }}</th>
          <th scope="col" class="iv-right">{{ copyText('actions') }}</th>
        </tr>
      </thead>
      <tbody v-if="!failed">
        <tr v-for="row in items" :key="row.id">
          <td class="iv-record-id">
            <strong>#{{ row.id }}</strong>
            <small>{{ formatDateTimeToMinute(row.created_at, locale) }}</small>
          </td>
          <td v-if="admin" class="iv-record-requester">
            <span class="iv-card-label">{{ copyText('applicant') }}</span>
            <AdminRequesterCell v-if="row.user_id" :user-id="row.user_id" :requester="row.requester" />
            <span v-else class="text-muted">—</span>
          </td>
          <td class="iv-record-buyer">
            <span v-if="admin" class="iv-card-label">{{ copyText('headers') }}</span>
            <strong :title="row.header.name">{{ row.header.name }}</strong>
            <small>
              <template v-if="row.terms">{{ termsText.category[row.terms.category] }} · {{ recordTax(row.terms) }}</template>
              <template v-else>{{ copyText(row.header.kind) }}</template>
              · {{ copyText('summary') }} {{ row.order_ids.length }}
            </small>
          </td>
          <td class="iv-right iv-record-amount">
            <strong>{{ money(row.amount_cents) }}</strong>
            <small v-if="feeCents(row.terms)" class="iv-record-fee">
              {{ feeLabel(row.status, row.terms) }} {{ money(feeCents(row.terms)) }}
            </small>
          </td>
          <td class="iv-record-stage">
            <span class="iv-state" :class="'iv-' + getInvoiceStage(row)">
              {{ stageLabel(getInvoiceStage(row), admin) }}
            </span>
            <small v-if="row.reworking">{{ locale.startsWith('zh') ? '重新处理' : 'Reopened' }}</small>
          </td>
          <td class="iv-right iv-record-actions">
            <div class="flex flex-wrap items-center justify-end gap-x-3 gap-y-1">
              <template v-if="!admin">
                <InvoiceDownload v-if="getInvoiceStage(row) === 'delivered'"
                  :invoice="row" :admin="false" :disabled="loading" />
                <span v-else-if="getInvoiceStage(row) === 'awaiting_delivery'"
                  class="text-xs text-muted">{{ copyText('noFiles') }}</span>
              </template>
              <button class="iv-link py-2" :disabled="loading" @click="open(row)">
                {{ copyText(admin ? adminActions[getInvoiceStage(row)] : 'details') }}
              </button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
    <InvoiceListState v-if="failed || !items.length" :pending="!ready" :failed="failed"
      :title="copyText('noRecords')" @retry="refresh" />
    <Pagination v-if="total && !failed" v-model:page="page" v-model:page-size="pageSize" :total="total" />
  </section>
  <BaseDialog :show="!!record" :title="copyText('detailTitle')" body-class="flex flex-col p-0 sm:p-0"
    @close="detail?.close()">
    <InvoiceDetail v-if="record" :key="record.id + '-' + record.rework_id" ref="detail" :record="record"
      :admin="admin" @close="close" @reopened="reopened" />
  </BaseDialog>
</template>

<style scoped>
.iv-tools .iv-filter { width: 12.5rem; }
.iv-tools:lang(zh) .iv-filter { width: 9rem; }
@container invoices (min-width: 861px) {
  .iv-tools .iv-admin-search { max-width: 24rem; }
}
.iv-id-col { width: max(156px, 16%); }
.iv-requester-col { width: 24%; }
.iv-amount-col { width: 15%; }
.iv-progress-col { width: 176px; }
.iv-admin-records .iv-progress-col { width: 144px; }
.iv-records:lang(zh) .iv-progress-col { width: 116px; }
/* Leave room for the file buttons and Details after horizontal cell padding. */
.iv-action-col { width: 248px; }
.iv-records:lang(zh) .iv-action-col { width: 224px; }
.iv-admin-records .iv-action-col { width: 136px; }
.iv-admin-records:lang(zh) .iv-action-col { width: 104px; }
.iv-admin-records .iv-record-amount { padding-left: 10px; }
.iv-card-label { display: none; color: var(--ui-text-muted); font-size: 12px; }
.iv-records :is(.iv-record-amount strong, .iv-record-buyer small, .iv-record-fee) {
  white-space: normal;
  word-break: keep-all;
  overflow-wrap: anywhere;
  line-height: 1.125rem;
}
@container invoices (max-width: 900px) {
  .iv-records, .iv-records tbody { display: block; }
  .iv-records :is(thead, colgroup) { display: none; }
  .iv-records tr {
    display: grid;
    align-items: center;
    height: auto;
    gap: 8px 16px;
    padding: 12px 14px;
    border-top: 1px solid var(--ui-border);
    grid-template-columns: repeat(2, minmax(0, 1fr)) minmax(0, .75fr);
    grid-template-rows: auto auto;
    grid-template-areas: "identity buyer amount" "state action action";
  }
  .iv-admin-records tr {
    grid-template-areas: "identity state amount" "requester buyer action";
  }
  .iv-records tbody tr:first-child { border-top-color: transparent; }
  .iv-table.iv-records tbody tr > td { min-width: 0; height: auto; padding: 0; border: none; }
  .iv-records .iv-record-id { grid-area: identity; }
  .iv-records .iv-record-requester { grid-area: requester; align-self: start; }
  .iv-records .iv-record-buyer { grid-area: buyer; align-self: start; }
  .iv-records .iv-record-amount { grid-area: amount; align-self: start; }
  .iv-records .iv-record-stage { grid-area: state; align-self: center; text-align: left; }
  .iv-records .iv-record-actions { grid-area: action; }
  .iv-card-label { display: block; }
  .iv-record-buyer strong, .iv-record-id small,
  .iv-record-requester :deep(.requester-name bdi),
  .iv-record-requester :deep(.requester-email bdi) {
    white-space: normal;
    overflow-wrap: anywhere;
  }
}
@container invoices (max-width: 580px) {
  .iv-records tr {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-areas: "identity amount" "buyer buyer" "state action";
  }
  .iv-admin-records tr {
    grid-template-areas: "identity amount" "requester requester" "buyer buyer" "state action";
  }
  .iv-admin-records :is(.iv-record-requester, .iv-record-buyer) {
    display: grid;
    grid-template-columns: 5.5rem minmax(0, 1fr);
    column-gap: 8px;
  }
  .iv-admin-records:lang(zh) :is(.iv-record-requester, .iv-record-buyer) {
    grid-template-columns: 4em minmax(0, 1fr);
  }
  .iv-card-label { grid-row: span 2; }
}
@container invoices (max-width: 480px) {
  .iv-tools > div:first-child { flex-basis: 100%; }
  .iv-tools .iv-filter { flex: 1; min-width: 0; }
  .iv-records:not(.iv-admin-records) tr {
    grid-template-areas: "identity amount" "buyer state" "action action";
  }
  .iv-records:not(.iv-admin-records) .iv-record-stage { text-align: right; }
}
@container invoices (max-width: 320px) {
  .iv-records:not(.iv-admin-records) tr {
    grid-template-areas: "identity amount" "buyer buyer" "state state" "action action";
  }
  .iv-admin-records tr {
    grid-template-areas: "identity amount" "requester requester" "buyer buyer" "state state" "action action";
  }
  .iv-records:not(.iv-admin-records) .iv-record-stage { text-align: left; }
}
</style>
