<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useEventBus } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import { invoicesAPI, type Invoice } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import InvoiceDownload from './InvoiceDownload.vue'
import InvoiceDetail from './InvoiceDetail.vue'
import InvoiceListState from './InvoiceListState.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import { useSupportAccess } from '../console/useSupportAccess'
import { useInvoiceI18n } from './messages'
import { money, useInvoicePage } from './useInvoicePage'

const props = defineProps<{ admin: boolean }>()
const { t: copyText, locale } = useInvoiceI18n()
const app = useAppStore()
const { handleAccessError } = useSupportAccess()
const statuses = ['pending', 'issued', 'rejected'] as const
const filterOptions = computed(() => [
  { value: '', label: copyText('allRecords') },
  ...statuses.map(value => ({ value, label: copyText(value) }))
])
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage<Invoice, Invoice['status'] | ''>(props.admin ? 'pending' : '', (query, status) =>
    invoicesAPI.records({ ...query, status }, props.admin))

// An administrator can now process an application directly from the bell.
if (props.admin) useEventBus<number>('sources-invoice-reviewed').on(() => { void refresh() })

const record = shallowRef<Invoice>()
const detail = ref<InstanceType<typeof InvoiceDetail>>()

function open(row: Invoice) {
  record.value = row
}

// A notification can point outside the current page or active status filter.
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
  <div class="iv-tools">
    <SearchInput v-model="search" :placeholder="copyText('recordSearch')" @search="find" />
    <Select v-model="filter" class="iv-filter" :options="filterOptions"
      :searchable="false" :aria-label="copyText('status')" />
    <button class="btn btn-secondary size-9 shrink-0 p-0" :aria-label="copyText('refresh')" :disabled="loading" @click="refresh">
      <Icon name="refresh" size="sm" aria-hidden="true" />
    </button>
  </div>
  <section class="iv-panel iv-list" :aria-label="copyText('records')" :aria-busy="loading">
    <table class="iv-table iv-records" :aria-label="copyText('records')">
      <colgroup>
        <col style="width: 22%" /><col /><col style="width: 18%" />
        <col style="width: max(108px, 14%)" /><col style="width: 154px" />
      </colgroup>
      <thead>
        <tr>
          <th scope="col">{{ copyText('requestNo') }}</th><th scope="col">{{ copyText('headers') }}</th>
          <th scope="col" class="iv-right">{{ copyText('amount') }}</th><th scope="col">{{ copyText('status') }}</th>
          <th scope="col" class="iv-right">{{ copyText('actions') }}</th>
        </tr>
      </thead>
      <tbody v-if="!failed">
        <tr v-for="row in items" :key="row.id">
          <td><strong>#{{ row.id }}</strong><small>{{ formatDateTimeToMinute(row.created_at, locale) }}</small></td>
          <td><strong :title="row.header.name">{{ row.header.name }}</strong>
            <small>{{ copyText(row.header.kind) }} · {{ copyText('summary') }} {{ row.order_ids.length }}</small>
          </td>
          <td class="iv-right"><strong>{{ money(row.amount_cents) }}</strong></td>
          <td><span class="iv-state" :class="'iv-' + row.status">{{ copyText(row.status) }}</span></td>
          <td class="iv-right">
            <div class="flex items-center justify-end gap-3">
              <template v-if="!admin && row.status === 'issued'">
                <InvoiceDownload v-if="row.attachments?.length" :invoice="row" :admin="false" :disabled="loading" />
                <span v-else class="text-xs text-muted">{{ copyText('noFiles') }}</span>
              </template>
              <button class="iv-link py-2" :disabled="loading" @click="open(row)">
                {{ copyText(admin && row.status === 'pending' ? 'process' : admin && row.status === 'issued' ? 'manageFiles' : 'details') }}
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
    <InvoiceDetail v-if="record" :key="record.id" ref="detail" :record="record" :admin="admin" @close="close" />
  </BaseDialog>
</template>
