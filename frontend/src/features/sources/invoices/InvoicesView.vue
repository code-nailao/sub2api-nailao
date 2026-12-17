<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import { useSupportModes } from '@/features/sources/console/supportModes'
import { provideSupportAccess } from '../console/useSupportAccess'
import AdminInvoiceOrders from './AdminInvoiceOrders.vue'
import InvoiceOrders from './InvoiceOrders.vue'
import InvoiceRecords from './InvoiceRecords.vue'
import InvoiceHeaders from './InvoiceHeaders.vue'
import { useInvoiceAmountText } from './invoiceAmountText'
import { useInvoiceI18n } from './messages'
import './invoices.css'

const { t: copyText } = useInvoiceI18n()
const amountText = useInvoiceAmountText()
const { invoiceMode } = useSupportModes()
const route = useRoute()
const router = useRouter()
const path = computed(() => route.path.replace(/\/$/, ''))
const admin = computed(() => path.value === '/admin/orders/invoices')
const ordersTab = computed(() => admin.value && route.query.tab === 'orders')

// InvoiceRecords consumes ?invoice=. Resolve older links and conflicting tabs before it reads the query.
const invoiceLink = computed(() => {
  if (!admin.value && path.value !== '/invoices/records') return
  if (!ordersTab.value && route.query.invoice_id === undefined) return
  const invoice = [route.query.invoice, route.query.invoice_id].find(value =>
    typeof value === 'string' && /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)))
  if (!invoice) return
  const query = { ...route.query }
  query.invoice = invoice
  delete query.invoice_id
  if (ordersTab.value) delete query.tab
  return { path: route.path, query, hash: route.hash }
})
watch(invoiceLink, link => { if (link) void router.replace(link) }, { immediate: true })

function adminTab(orders: boolean) {
  const query = { ...route.query, tab: orders ? 'orders' : undefined, invoice: undefined, invoice_id: undefined }
  return { path: route.path, query, hash: route.hash }
}

const mode = provideSupportAccess('INVOICE', invoiceMode, admin)
const paused = computed(() => mode.value === 'paused')
const headers = computed(() => path.value.startsWith('/invoices/headers'))
const editId = computed(() => path.value.match(/^\/invoices\/headers\/(\d+)\/edit$/)?.[1])
const help = ref(false)
watch([path, mode], () => { help.value = false })
const tabs = [
  { key: 'orders', to: '/invoices' },
  { key: 'records', to: '/invoices/records' },
  { key: 'headers', to: '/invoices/headers' }
]
</script>

<template>
  <AppLayout>
    <EmptyState v-if="mode === 'disabled'" :title="copyText('disabled')" />
    <div v-else class="invoice-workspace">
      <div v-if="admin" class="iv-admin-head">
        <nav class="tabs iv-admin-tabs" :aria-label="copyText('admin')">
          <RouterLink class="tab" :class="{ 'tab-active': !ordersTab }" :to="adminTab(false)"
            :aria-current-value="ordersTab ? 'false' : 'page'">{{ amountText.requests }}</RouterLink>
          <RouterLink class="tab" :class="{ 'tab-active': ordersTab }" :to="adminTab(true)"
            :aria-current-value="ordersTab ? 'page' : 'false'">{{ amountText.orders }}</RouterLink>
        </nav>
        <div class="flex flex-wrap items-center gap-2">
          <RouterLink class="btn btn-ghost text-muted" to="/admin/orders/invoices/credit">
            {{ copyText('credit') }}
          </RouterLink>
          <RouterLink class="btn btn-secondary gap-1.5" to="/admin/orders/invoices/settings">
            <Icon name="cog" size="sm" aria-hidden="true" />{{ copyText('settings') }}
          </RouterLink>
        </div>
      </div>
      <div v-else-if="paused" class="mb-4">
        <h2 class="text-base font-semibold text-highlighted">{{ copyText('records') }}</h2>
        <p class="mt-1 text-sm leading-5 text-muted" role="status">{{ copyText('paused') }}</p>
      </div>
      <div v-else class="iv-nav">
        <nav class="flex min-w-0 gap-4 sm:gap-6" :aria-label="copyText('admin')">
          <RouterLink v-for="tab in tabs" :key="tab.key" :to="tab.to"
            :class="{ active: path === tab.to || (tab.key === 'headers' && headers) }">
            {{ copyText(tab.key) }}
          </RouterLink>
        </nav>
        <button class="flex shrink-0 items-center gap-1 text-muted hover:text-highlighted"
          :aria-label="copyText('help')" :title="copyText('help')" @click="help = true">
          <Icon name="infoCircle" size="md" aria-hidden="true" /><span>{{ copyText('help') }}</span>
        </button>
      </div>
      <div v-if="admin" class="iv-admin">
        <KeepAlive v-if="!invoiceLink">
          <AdminInvoiceOrders v-if="ordersTab" />
          <InvoiceRecords v-else admin />
        </KeepAlive>
      </div>
      <InvoiceRecords v-else-if="paused || path === '/invoices/records'" :admin="false" />
      <InvoiceHeaders v-else-if="headers" :create="path === '/invoices/headers/new'"
        :edit-id="editId ? Number(editId) : undefined" />
      <InvoiceOrders v-else />
    </div>
    <BaseDialog :show="help" :title="copyText('help')" body-class="invoice-dialog" close-on-click-outside @close="help = false">
      <p class="mb-4 text-sm leading-6 text-muted">{{ copyText('taxHelp') }}</p>
      <section v-for="topic in ['eligibility', 'combine', 'progress']" :key="topic" class="mb-4 last:mb-0">
        <h4 class="mb-1 font-medium text-highlighted">{{ copyText(topic) }}</h4>
        <p class="text-sm leading-6 text-muted">{{ copyText(topic + 'Text') }}</p>
      </section>
    </BaseDialog>
  </AppLayout>
</template>

<style scoped src="./invoiceAdmin.css"></style>
