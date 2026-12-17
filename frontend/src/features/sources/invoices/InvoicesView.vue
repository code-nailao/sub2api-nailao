<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import { useSupportModes } from '@/features/sources/console/supportModes'
import { provideSupportAccess } from '../console/useSupportAccess'
import InvoiceOrders from './InvoiceOrders.vue'
import InvoiceRecords from './InvoiceRecords.vue'
import InvoiceHeaders from './InvoiceHeaders.vue'
import { useInvoiceI18n } from './messages'
import './invoices.css'

const { t: copyText } = useInvoiceI18n()
const { invoiceMode } = useSupportModes()
const route = useRoute()
const path = computed(() => route.path.replace(/\/$/, ''))
const admin = computed(() => path.value === '/admin/orders/invoices')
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
      <div v-if="admin" class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <h2 class="text-base font-semibold text-highlighted">{{ copyText('admin') }}</h2>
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
      <InvoiceRecords v-if="admin || paused || path === '/invoices/records'" :key="admin ? 'admin' : 'user'" :admin="admin" />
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
