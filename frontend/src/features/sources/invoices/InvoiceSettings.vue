<script setup lang="ts">
import { computed, shallowRef, useTemplateRef, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import type { InvoicePolicy } from '@/api/invoices'
import InvoicePolicyPanel from './policy/InvoicePolicyPanel.vue'
import InvoiceEstimate from './estimate/InvoiceEstimate.vue'
import { useInvoiceI18n } from './messages'
import './invoices.css'

const { t: copyText } = useInvoiceI18n()
const route = useRoute()
const estimating = computed(() => route.query.tab === 'estimate')
const workspace = useTemplateRef<HTMLElement>('workspace')
const minHeight = shallowRef<string>()
// Before hiding the long panel, keep just enough space for the current scroll
// offset. Otherwise the browser clamps it to zero when the new panel is short.
watch(estimating, () => {
  const panel = workspace.value
  const top = panel?.getBoundingClientRect().top
  if (!panel?.parentElement || !window.scrollY || top === undefined || top < 0) {
    minHeight.value = undefined
    return
  }
  const bottom = parseFloat(getComputedStyle(panel.parentElement).paddingBottom) || 0
  minHeight.value = `calc(100dvh - ${top + bottom}px)`
})

const policy = shallowRef<InvoicePolicy>()
const enabledRules = computed(() => policy.value?.rules.filter(rule => rule.enabled) ?? [])
</script>

<template>
  <AppLayout>
    <div ref="workspace" class="invoice-workspace" :style="{ minHeight }">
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
        <InvoicePolicyPanel @loaded="policy = $event" />
      </div>
      <div v-show="estimating">
        <InvoiceEstimate :rules="enabledRules" :minimum="policy?.minimum_amount_cents" />
      </div>
    </div>
  </AppLayout>
</template>
