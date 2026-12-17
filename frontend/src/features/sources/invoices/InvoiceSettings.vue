<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import type { InvoicePolicy, InvoiceRule } from '@/api/invoices'
import InvoicePolicyPanel from './policy/InvoicePolicyPanel.vue'
import InvoiceEstimate from './estimate/InvoiceEstimate.vue'
import { useInvoiceI18n } from './messages'
import './invoices.css'

const { t: copyText } = useInvoiceI18n()
const route = useRoute()
const estimating = computed(() => route.query.tab === 'estimate')
const rules = shallowRef<InvoiceRule[]>([])
function updateAvailableRules(policy: InvoicePolicy) {
  rules.value = policy.rules.filter(rule => rule.enabled)
}
</script>

<template>
  <AppLayout>
    <div class="invoice-workspace">
      <div class="iv-nav flex-wrap">
        <nav class="flex gap-5" :aria-label="copyText('settings')">
          <RouterLink replace :to="{ path: route.path }" :class="{ active: !estimating }"
            :aria-current="!estimating ? 'page' : undefined">{{ copyText('rules') }}</RouterLink>
          <RouterLink replace :to="{ path: route.path, query: { tab: 'estimate' } }" :class="{ active: estimating }"
            :aria-current="estimating ? 'page' : undefined">{{ copyText('estimate') }}</RouterLink>
        </nav>
        <RouterLink class="iv-link inline-flex items-center gap-1 text-[13px]" to="/admin/orders/invoices">
          <Icon name="arrowLeft" size="sm" aria-hidden="true" />{{ copyText('admin') }}
        </RouterLink>
      </div>
      <!-- Keep unsaved rule edits and sample inputs separate across tab switches. -->
      <div v-show="!estimating">
        <InvoicePolicyPanel @loaded="updateAvailableRules" />
      </div>
      <div v-show="estimating">
        <InvoiceEstimate :rules="rules" />
      </div>
    </div>
  </AppLayout>
</template>
