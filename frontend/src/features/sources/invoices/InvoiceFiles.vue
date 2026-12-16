<script setup lang="ts">
import { computed, ref } from 'vue'
import { invoiceFileFormat, invoiceFormats, validateInvoiceFiles, type Invoice } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import { formatBytes, formatDateTimeToMinute } from '@/utils/format'
import InvoiceDownload from './InvoiceDownload.vue'
import { useInvoiceI18n } from './messages'

const props = defineProps<{ invoice: Invoice, admin: boolean, disabled?: boolean }>()
const files = defineModel<File[]>({ default: () => [] })
const error = defineModel<string>('error', { default: '' })
const { t: copyText, locale } = useInvoiceI18n()
const input = ref<HTMLInputElement>()
const dragging = ref(false)
const rows = computed(() => invoiceFormats.map(format => ({
  label: format.toUpperCase(),
  current: props.invoice.attachments?.find(file => file.format === format),
  selected: files.value.find(file => invoiceFileFormat(file) === format)
})).filter(row => props.admin || row.current))

function add(list?: FileList | null) {
  if (!props.admin || props.disabled || !list?.length) return
  const next = [...files.value, ...list]
  const problem = validateInvoiceFiles(next)
  error.value = problem ?? ''
  if (!problem) files.value = next
}

function pick(event: Event) {
  const target = event.target as HTMLInputElement
  add(target.files)
  target.value = ''
}

function remove(file: File) {
  if (props.disabled) return
  files.value = files.value.filter(item => item !== file)
  error.value = ''
}
</script>

<template>
  <section :aria-label="copyText('originals')">
    <div class="mb-2 flex items-center justify-between gap-2">
      <h4 class="font-medium text-highlighted">{{ copyText('originals') }}</h4>
      <span v-if="admin && invoice.status === 'pending'" class="text-xs text-muted">{{ copyText('optional') }}</span>
      <span v-else-if="admin && !invoice.attachments?.length" class="text-xs text-muted">{{ copyText('noFiles') }}</span>
    </div>
    <p v-if="!rows.length" class="text-sm text-muted">{{ copyText('numberOnlyHint') }}</p>
    <div v-else class="iv-files">
      <template v-if="admin">
        <input ref="input" type="file" hidden multiple accept=".pdf,.ofd,.xml" :disabled="disabled" @change="pick" />
        <button type="button" class="iv-drop" :class="{ 'iv-dragging': dragging }" :disabled="disabled"
          @click="input?.click()" @dragover.prevent="dragging = !disabled" @dragleave="dragging = false"
          @drop.prevent="dragging = false; add($event.dataTransfer?.files)">
          <span class="flex items-center justify-center gap-2 font-medium">
            <Icon name="upload" size="sm" aria-hidden="true" />{{ copyText('pickFiles') }}
          </span>
          <span class="text-xs text-muted">{{ copyText('fileRules') }}</span>
        </button>
      </template>
      <ul aria-live="polite">
        <li v-for="{ label, current, selected } in rows" :key="label" class="iv-file-row">
          <span class="iv-file-label">{{ label }}</span>
          <template v-if="selected">
            <span class="min-w-0 flex-1 truncate text-highlighted" :title="selected.name">{{ selected.name }}</span>
            <span v-if="current" class="shrink-0 text-warning">{{ copyText('replacing') }}</span>
            <span class="shrink-0 tabular-nums">{{ formatBytes(selected.size, 1) }}</span>
            <button type="button" class="iv-remove-file" :disabled="disabled"
              :aria-label="copyText('removeFile', { format: label })" :title="copyText('removeFile', { format: label })" @click="remove(selected)">
              <Icon name="x" size="sm" aria-hidden="true" />
            </button>
          </template>
          <template v-else-if="current">
            <span class="min-w-0 flex-1 truncate">{{ formatDateTimeToMinute(current.created_at, locale) }}</span>
            <span class="shrink-0 tabular-nums">{{ formatBytes(current.size, 1) }}</span>
            <InvoiceDownload :invoice="invoice" :file="current" :admin="admin" :disabled="disabled" />
          </template>
          <span v-else>{{ copyText('notSelected') }}</span>
        </li>
      </ul>
    </div>
  </section>
</template>
