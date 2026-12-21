<script setup lang="ts">
import { computed, ref } from 'vue'
import { invoiceFileFormat, invoiceFormats, invoicePictureMaxMiB, invoiceSelection, validateInvoiceFiles, type Invoice } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import { formatBytes, formatDateTimeToMinute } from '@/utils/format'
import SupportImagePreview from '../console/SupportImagePreview.vue'
import InvoiceDownload from './InvoiceDownload.vue'
import { getInvoiceStage } from './invoiceProgress'
import { useInvoiceI18n } from './messages'

const props = defineProps<{ invoice: Invoice, admin: boolean, disabled?: boolean }>()
const files = defineModel<File[]>({ default: () => [] })
const error = defineModel<string>('error', { default: '' })
const { t: copyText, locale } = useInvoiceI18n()
const input = ref<HTMLInputElement>()
const pictureInput = ref<HTMLInputElement>()
const picturePicker = ref<HTMLButtonElement>()
const selectedPictures = computed(() => invoiceSelection(files.value).pictures)
const picker = ref<HTMLButtonElement>()
const dragging = ref(false)
const stage = computed(() => getInvoiceStage(props.invoice))
const canSaveNumberOnly = computed(() => props.invoice.status === 'pending' ||
  (props.invoice.reworking && (stage.value === 'unprocessed' || stage.value === 'processing')))
const currentFiles = computed(() => !props.invoice.reworking && stage.value === 'delivered'
  ? props.invoice.attachments ?? [] : [])
const rows = computed(() => invoiceFormats.map(format => ({
  label: format.toUpperCase(),
  current: currentFiles.value.find(file => file.format === format),
  selected: props.admin ? files.value.find(file => invoiceFileFormat(file) === format) : undefined
})).filter(row => props.admin || row.current))

function add(list?: FileList | File[] | null) {
  if (!props.admin || props.disabled || !list?.length) return
  const next = [...files.value, ...list]
  const problem = validateInvoiceFiles(next)
  error.value = problem ?? ''
  if (!problem) files.value = next
}

function paste(event: ClipboardEvent) {
  if (!props.admin || props.disabled) return
  const images = Array.from(event.clipboardData?.files ?? []).filter(file => file.type.startsWith('image/'))
  if (!images.length) return
  event.preventDefault()
  add(images)
}

defineExpose({ paste })

function pick(event: Event) {
  const target = event.target as HTMLInputElement
  add(target.files)
  target.value = ''
}

function remove(file: File) {
  if (!props.admin || props.disabled) return
  files.value = files.value.filter(item => item !== file)
  error.value = ''
  const target = invoiceFileFormat(file) ? picker : picturePicker
  target.value?.focus({ preventScroll: true })
}
</script>

<template>
  <section :aria-label="copyText('originals')">
    <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-medium text-highlighted">{{ copyText('originals') }}</h4>
      <span v-if="admin && canSaveNumberOnly" class="text-xs text-muted">{{ copyText('optional') }}</span>
      <span v-else-if="admin && !currentFiles.length" class="text-xs text-muted">{{ copyText('noFiles') }}</span>
      <div v-else-if="currentFiles.length > 1" class="ml-auto flex flex-wrap items-center justify-end gap-x-1">
        <InvoiceDownload :invoice="invoice" :admin="admin" :disabled="disabled" bulk-only />
      </div>
    </div>
    <p v-if="!rows.length" class="text-sm text-muted">{{ copyText('numberOnlyHint') }}</p>
    <div v-else class="iv-files">
      <template v-if="admin">
        <input ref="input" type="file" hidden multiple accept=".pdf,.ofd,.xml,.jpg,.jpeg,.png" :aria-label="copyText('pickFiles')"
          :disabled="disabled" @change="pick" />
        <button ref="picker" type="button" class="iv-drop" :class="{ 'iv-dragging': dragging }" :disabled="disabled"
          @click="input?.click()" @dragover.prevent="dragging = !disabled" @dragleave="dragging = false"
          @drop.prevent="dragging = false; add($event.dataTransfer?.files)">
          <span class="flex items-center justify-center gap-2 font-medium">
            <Icon name="upload" size="sm" aria-hidden="true" />{{ copyText('pickFiles') }}
          </span>
          <span class="text-xs text-muted">{{ copyText('fileRules') }}</span>
        </button>
      </template>
      <ul aria-live="polite">
        <li v-for="{ label, current, selected } in rows" :key="label" class="iv-file-row" aria-atomic="true">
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
    <div v-if="admin" class="iv-pictures mt-3 space-y-2" @dragover.prevent
      @drop.prevent="add($event.dataTransfer?.files)">
      <div class="flex flex-wrap items-center justify-between gap-x-2">
        <h4 class="font-medium text-highlighted">{{ copyText('pictures') }}</h4>
        <input ref="pictureInput" type="file" hidden multiple accept=".jpg,.jpeg,.png"
          :aria-label="copyText('pictures')" :disabled="disabled" @change="pick" />
        <button ref="picturePicker" type="button" class="iv-link inline-flex items-center gap-1 py-1"
          :disabled="disabled || selectedPictures.length >= 3" @click="pictureInput?.click()">
          <Icon name="image" size="sm" aria-hidden="true" />{{ copyText('addPictures') }}
        </button>
      </div>
      <p class="text-xs leading-5 text-muted">{{ copyText('pictureHint', { limit: invoicePictureMaxMiB }) }} · {{ copyText('picturePaste') }}</p>
      <ul v-if="selectedPictures.length" class="flex flex-wrap gap-3" aria-live="polite">
        <li v-for="(file, index) in selectedPictures" :key="index" class="relative size-16">
          <SupportImagePreview :file="file" :index="index" :disabled="disabled" />
          <button type="button" :aria-label="copyText('pictureRemove', { index: index + 1 })"
            :disabled="disabled" class="iv-remove-picture" @click="remove(file)">
            <Icon name="x" size="xs" aria-hidden="true" />
          </button>
        </li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.iv-remove-file:focus-visible { outline: 2px solid var(--ui-primary); outline-offset: 1px; }
.iv-remove-picture {
  position: absolute;
  top: -5px;
  right: -5px;
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  color: var(--ui-text);
  background: var(--ui-bg);
  border: 1px solid var(--ui-border);
  border-radius: 50%;
}
.iv-remove-picture:hover:enabled { color: var(--ui-error); }
.iv-remove-picture:focus-visible { outline: 2px solid var(--ui-primary); }
</style>
