<script setup lang="ts">
import { computed, ref } from 'vue'
import { invoicesAPI, type Invoice, type InvoiceAttachment } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useSupportAccess } from '../console/useSupportAccess'
import { useInvoiceI18n } from './messages'

const props = defineProps<{
  invoice: Pick<Invoice, 'id' | 'status' | 'attachments'>
  admin: boolean
  file?: InvoiceAttachment
  disabled?: boolean
}>()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const { t: copyText } = useInvoiceI18n()
const loading = ref(false)
// The list offers a one-click PDF when available. Details expose every format.
const attachment = computed(() => props.file ??
  props.invoice.attachments?.find(file => file.format === 'pdf') ?? props.invoice.attachments?.[0])
const format = computed(() => attachment.value?.format.toUpperCase())

async function download() {
  const file = attachment.value
  const { id, status } = props.invoice
  if ((!props.admin && mode.value === 'disabled') || !file || status !== 'issued' || props.disabled || loading.value) return
  loading.value = true
  try {
    const blob = await invoicesAPI.downloadAttachment(id, file, props.admin)
    const link = document.createElement('a')
    link.href = URL.createObjectURL(blob)
    link.download = `invoice-${id}.${file.format}`
    document.body.appendChild(link)
    try {
      link.click()
    } finally {
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(link.href), 1000)
    }
  } catch (error) {
    if (!handleAccessError(error)) app.showError(copyText('downloadError'))
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <button v-if="attachment && invoice.status === 'issued'" type="button"
    class="iv-download" :class="{ 'iv-quick': !file }" :disabled="disabled || loading"
    :aria-label="copyText('downloadFormat', { format })" :title="copyText('downloadFormat', { format })"
    :aria-busy="loading" @click="download">
    <Icon :name="loading ? 'refresh' : 'download'" size="sm" :class="{ 'motion-safe:animate-spin': loading }" aria-hidden="true" />
    <span v-if="!file">{{ format }}</span>
    <span v-else-if="!admin">{{ copyText('download') }}</span>
  </button>
</template>
