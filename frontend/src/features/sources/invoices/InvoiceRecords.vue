<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { invoicesAPI, type Invoice } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Input from '@/components/common/Input.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import { useInvoiceI18n } from './messages'
import { money, useInvoicePage } from './useInvoicePage'

const props = defineProps<{ admin: boolean }>()
const { t: copyText, locale } = useInvoiceI18n()
const app = useAppStore()
const statuses = ['pending', 'issued', 'rejected'] as const
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage<Invoice, Invoice['status'] | ''>(props.admin ? 'pending' : '', (query, status) =>
    invoicesAPI.records({ ...query, status }, props.admin))

const record = shallowRef<Invoice>()
const pending = computed(() => props.admin && record.value?.status === 'pending')
const reject = ref(false)
const number = ref('')
const reason = ref('')
const busy = ref(false)
const fields = computed(() => {
  const r = record.value
  if (!r) return []
  const h = r.header
  return [
    ['created', formatDateTimeToMinute(r.created_at, locale.value)], ['name', h.name], ['kind', copyText(h.kind)],
    ['tax', h.tax], ['address', h.address], ['phone', h.phone], ['bank', h.bank], ['account', h.account],
    ['email', r.email], ['note', r.note], ['orderIds', r.order_ids.join(', ')], ['number', r.number], ['reason', r.reason]
  ].filter(([, value]) => value)
})

function open(row: Invoice) {
  record.value = row
  reject.value = false
  number.value = ''
  reason.value = ''
}

async function decide() {
  if (busy.value || !record.value || !pending.value) return
  if (!(reject.value ? reason.value : number.value).trim()) return
  if (!reject.value && [...number.value.trim()].length > 64) {
    app.showError(copyText('tooLong', { count: 64 }))
    return
  }
  busy.value = true
  try {
    await invoicesAPI.decide(record.value.id, reject.value
      ? { status: 'rejected', reason: reason.value.trim(), number: '' }
      : { status: 'issued', number: number.value.trim(), reason: '' })
    record.value = undefined
    app.showSuccess(copyText('updated'))
    await refresh()
  } catch {
    app.showError(copyText('saveError'))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="iv-tools">
    <SearchInput v-model="search" :placeholder="copyText('recordSearch')" @search="find" />
    <select v-model="filter" class="input" :aria-label="copyText('status')">
      <option value="">{{ copyText('allRecords') }}</option>
      <option v-for="status in statuses" :key="status" :value="status">{{ copyText(status) }}</option>
    </select>
    <button class="btn btn-secondary size-9 shrink-0 p-0" :aria-label="copyText('refresh')" :disabled="loading" @click="refresh">
      <Icon name="refresh" size="sm" aria-hidden="true" />
    </button>
  </div>
  <section class="iv-panel" :aria-label="copyText('records')" :aria-busy="loading">
    <table class="iv-table iv-records" :aria-label="copyText('records')">
      <colgroup>
        <col style="width: 26%" /><col style="width: 27%" /><col style="width: 19%" />
        <col style="width: 16%" /><col style="width: 12%" />
      </colgroup>
      <thead>
        <tr>
          <th scope="col">{{ copyText('requestNo') }}</th><th scope="col">{{ copyText('headers') }}</th>
          <th scope="col" class="iv-right">{{ copyText('amount') }}</th><th scope="col">{{ copyText('status') }}</th>
          <th scope="col" class="iv-right">{{ copyText('actions') }}</th>
        </tr>
      </thead>
      <tbody v-if="!ready && !failed" aria-hidden="true">
        <tr v-for="n in 6" :key="n">
          <td v-for="cell in 5" :key="cell"><Skeleton width="72%" height="14px" class="animate-none" /></td>
        </tr>
      </tbody>
      <tbody v-else-if="!failed">
        <tr v-for="row in items" :key="row.id">
          <td><strong>#{{ row.id }}</strong><small>{{ formatDateTimeToMinute(row.created_at, locale) }}</small></td>
          <td><strong :title="row.header.name">{{ row.header.name }}</strong>
            <small>{{ copyText(row.header.kind) }} · {{ copyText('summary') }} {{ row.order_ids.length }}</small>
          </td>
          <td class="iv-right"><strong>{{ money(row.amount_cents) }}</strong></td>
          <td><span class="iv-state" :class="'iv-' + row.status">{{ copyText(row.status) }}</span></td>
          <td class="iv-right">
            <button class="iv-link py-2" :disabled="loading" @click="open(row)">
              {{ copyText(admin && row.status === 'pending' ? 'process' : 'details') }}
            </button>
          </td>
        </tr>
      </tbody>
    </table>
    <EmptyState v-if="failed" :title="copyText('loadError')" :action-text="copyText('retry')" :action-icon="false" @action="refresh" />
    <EmptyState v-else-if="ready && !items.length" :title="copyText('noRecords')" />
    <Pagination v-if="total && !failed" v-model:page="page" v-model:page-size="pageSize" :total="total" />
  </section>
  <BaseDialog :show="!!record" :title="copyText('detailTitle')" body-class="invoice-dialog" :show-close-button="!busy"
    @close="!busy && (record = undefined)">
    <div v-if="record" class="space-y-4 text-sm">
      <div class="flex items-center justify-between gap-2 border-b border-default pb-3">
        <span>#{{ record.id }}</span>
        <span class="iv-state" :class="'iv-' + record.status">{{ copyText(record.status) }}</span>
        <strong class="ml-auto text-lg tabular-nums text-highlighted">{{ money(record.amount_cents) }}</strong>
      </div>
      <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2">
        <template v-for="[key, value] in fields" :key="key">
          <dt class="text-muted">{{ copyText(key) }}</dt>
          <dd class="whitespace-pre-wrap [overflow-wrap:anywhere]">{{ value }}</dd>
        </template>
      </dl>
      <form v-if="pending" id="invoice-decision" class="border-t border-default pt-4" @submit.prevent="decide">
        <label v-if="reject" class="block">
          <span class="input-label">{{ copyText('reason') }}</span>
          <textarea v-model="reason" :disabled="busy" class="input block" rows="3" maxlength="160" required></textarea>
        </label>
        <template v-else>
          <p class="mb-3 text-xs leading-5 text-muted">{{ copyText('offline') }}</p>
          <Input v-model="number" :label="copyText('number')" :disabled="busy" required />
        </template>
      </form>
    </div>
    <template v-if="pending" #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="reject = !reject">
        {{ copyText(reject ? 'back' : 'reject') }}
      </button>
      <button type="submit" form="invoice-decision" class="btn" :class="reject ? 'btn-danger' : 'btn-primary'"
        :disabled="busy || !(reject ? reason : number).trim()">
        {{ copyText(reject ? 'confirmReject' : 'confirmIssued') }}
      </button>
    </template>
  </BaseDialog>
</template>
