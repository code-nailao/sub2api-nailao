<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { invoiceFileFormat, invoicesAPI, type Invoice } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Input from '@/components/common/Input.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import InvoiceDownload from './InvoiceDownload.vue'
import InvoiceFiles from './InvoiceFiles.vue'
import InvoiceListState from './InvoiceListState.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import { useInvoiceI18n } from './messages'
import { money, useInvoicePage } from './useInvoicePage'

const props = defineProps<{ admin: boolean }>()
const { t: copyText, locale } = useInvoiceI18n()
const app = useAppStore()
const statuses = ['pending', 'issued', 'rejected'] as const
const filterOptions = computed(() => [
  { value: '', label: copyText('allRecords') },
  ...statuses.map(value => ({ value, label: copyText(value) }))
])
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage<Invoice, Invoice['status'] | ''>(props.admin ? 'pending' : '', (query, status) =>
    invoicesAPI.records({ ...query, status }, props.admin))

const record = shallowRef<Invoice>()
const pending = computed(() => props.admin && record.value?.status === 'pending')
const editable = computed(() => pending.value || (props.admin && record.value?.status === 'issued'))
const files = shallowRef<File[]>([])
const fileError = ref('')
const saveError = ref('')
const confirmed = ref(false)
const replacements = computed(() => (record.value?.attachments ?? [])
  .filter(current => files.value.some(file => invoiceFileFormat(file) === current.format))
  .map(current => current.format.toUpperCase()))
watch(files, () => { confirmed.value = false }, { flush: 'sync' })
const reject = ref(false)
const number = ref('')
const reason = ref('')
const busy = ref(false)
const canSubmit = computed(() => {
  if (!editable.value || busy.value || saveError.value === 'conflict') return false
  if (reject.value) return pending.value && !!reason.value.trim()
  return !!number.value.trim() && !fileError.value && (pending.value || files.value.length > 0)
    && (!replacements.value.length || confirmed.value)
})
const submitLabel = computed(() => {
  if (reject.value) return 'confirmReject'
  if (busy.value && files.value.length) return 'uploading'
  if (pending.value) return files.value.length ? 'issueWithFiles' : 'numberOnly'
  return replacements.value.length ? 'replaceFiles' : 'addFiles'
})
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
  files.value = []
  fileError.value = ''
  saveError.value = ''
  number.value = row.number || ''
  reason.value = ''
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
  } catch {
    if (!controller.signal.aborted) app.showError(copyText('loadError'))
  } finally {
    if (!controller.signal.aborted) void router.replace({ path: route.path, query, hash: route.hash })
  }
}, { immediate: true })

function close() {
  if (busy.value) return
  record.value = undefined
  files.value = []
  if (saveError.value === 'conflict') void refresh()
}

async function decide() {
  const row = record.value
  if (!row || !canSubmit.value) return
  if (!reject.value && [...number.value.trim()].length > 64) {
    app.showError(copyText('tooLong', { count: 64 }))
    return
  }
  const upload = !reject.value && files.value.length > 0
  busy.value = true
  saveError.value = ''
  try {
    if (upload) {
      await invoicesAPI.uploadAttachments(row, number.value, files.value)
    } else {
      await invoicesAPI.decide(row.id, reject.value
        ? { status: 'rejected', reason: reason.value.trim(), number: '' }
        : { status: 'issued', number: number.value.trim(), reason: '' })
    }
    record.value = undefined
    files.value = []
    app.showSuccess(copyText(upload ? 'uploaded' : 'updated'))
    await refresh()
  } catch (error) {
    const status = (error as { status?: number })?.status
    if (status === 409) saveError.value = 'conflict'
    else if (status === 401) saveError.value = 'sessionExpired'
    else if (upload && (status === 400 || status === 413)) saveError.value = 'invalidFiles'
    else if (upload && status === 503) saveError.value = 'fileUnavailable'
    else saveError.value = upload ? 'uploadError' : 'saveError'
  } finally {
    busy.value = false
  }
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
  <BaseDialog :show="!!record" :title="copyText('detailTitle')" body-class="invoice-dialog" @close="close">
    <div v-if="record" class="space-y-4 text-sm">
      <div class="flex items-center justify-between gap-2 border-b border-default pb-3">
        <span>#{{ record.id }}</span>
        <span class="iv-state" :class="'iv-' + record.status">{{ copyText(record.status) }}</span>
        <strong class="ml-auto text-lg tabular-nums text-highlighted">{{ money(record.amount_cents) }}</strong>
      </div>
      <InvoiceFiles v-if="!admin && record.status === 'issued'" :invoice="record" :admin="false" />
      <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2">
        <template v-for="[key, value] in fields" :key="key">
          <dt class="text-muted">{{ copyText(key) }}</dt>
          <dd class="whitespace-pre-wrap [overflow-wrap:anywhere]">{{ value }}</dd>
        </template>
      </dl>
      <form v-if="editable" id="invoice-decision" class="space-y-3 border-t border-default pt-4" @submit.prevent="decide">
        <label v-if="reject" class="block">
          <span class="input-label">{{ copyText('reason') }}</span>
          <textarea v-model="reason" :disabled="busy" class="input block" rows="3" maxlength="160" required></textarea>
        </label>
        <template v-else>
          <Input v-if="pending" v-model="number" :label="copyText('number')" :disabled="busy" required
            autocomplete="off" @keydown.enter.prevent />
          <InvoiceFiles v-model="files" v-model:error="fileError" :invoice="record" :admin="admin"
            :disabled="busy || saveError === 'conflict'" />
          <div class="iv-file-hint">
            <p v-if="fileError" role="alert" class="flex w-full items-center justify-between gap-2 text-error">
              {{ copyText(fileError) }}
              <button type="button" class="iv-link shrink-0" @click="fileError = ''">{{ copyText('dismiss') }}</button>
            </p>
            <label v-else-if="replacements.length" class="flex cursor-pointer items-center gap-2 text-default">
              <input v-model="confirmed" type="checkbox" :disabled="busy" />
              {{ copyText('confirmReplace', { formats: replacements.join(' / ') }) }}
            </label>
            <p v-else>{{ copyText(pending ? 'offline' : 'keepFiles') }}</p>
          </div>
        </template>
      </form>
    </div>
    <template v-if="editable" #footer>
      <div class="w-full">
        <p v-if="saveError" role="alert" class="mb-2 text-xs leading-5 text-error">{{ copyText(saveError) }}</p>
        <div class="flex items-center justify-between gap-2">
          <button v-if="pending" type="button" class="btn btn-secondary" :disabled="busy || saveError === 'conflict'"
            @click="reject = !reject; saveError = ''">
            {{ copyText(reject ? 'back' : 'reject') }}
          </button>
          <button v-else type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{ copyText('cancel') }}</button>
          <button type="submit" form="invoice-decision" class="btn iv-submit" :class="reject ? 'btn-danger' : 'btn-primary'"
            :disabled="!canSubmit" :aria-busy="busy">
            {{ copyText(submitLabel) }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>
