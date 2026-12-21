<script lang="ts">
import { computed, onBeforeUnmount, onDeactivated, shallowReactive, watch } from 'vue'

// The same invoice can be open in the list and a dialog at the same time.
const activeDownloads = shallowReactive(new Map<number, symbol>())
</script>

<script setup lang="ts">
import { invoiceFormats, invoicesAPI, type Invoice, type InvoiceAttachment } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useSupportAccess } from '../console/useSupportAccess'
import { packageInvoiceFiles } from './invoiceArchive'
import { useInvoiceI18n } from './messages'

// Forward the notification row's class and click listener to the direct action only.
defineOptions({ inheritAttrs: false })
const props = defineProps<{
  invoice: Pick<Invoice, 'id' | 'status' | 'stage' | 'reworking' | 'attachments'>
  admin: boolean
  file?: InvoiceAttachment
  archived?: boolean
  bulkOnly?: boolean
  disabled?: boolean
}>()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const { t: copyText, locale } = useInvoiceI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const owner = Symbol()
const zipOwner = Symbol()
const loading = computed(() => activeDownloads.get(props.invoice.id) === owner)
const zipping = computed(() => activeDownloads.get(props.invoice.id) === zipOwner)
const unavailable = computed(() => props.disabled || (!props.admin && mode.value === 'disabled'))
const locked = computed(() => unavailable.value || activeDownloads.has(props.invoice.id))

function validFile(file?: InvoiceAttachment): file is InvoiceAttachment {
  return !!file && Number.isSafeInteger(file.id) && file.id > 0 && invoiceFormats.includes(file.format)
    && Number.isSafeInteger(file.size) && file.size > 0
}

const files = computed(() => {
  const { id, status, stage, reworking, attachments } = props.invoice
  if (status !== 'issued' || !Number.isSafeInteger(id) || id <= 0) return []
  // History is loaded separately. Only an explicit staff action can use a file outside the current delivery.
  if (props.archived) return props.admin && validFile(props.file) ? [props.file] : []
  if (reworking || (stage && stage !== 'delivered')) return []
  const current = invoiceFormats.map(format => attachments?.find(file => file.format === format)).filter(validFile)
  const selected = props.file
  return selected ? current.filter(file => file.id === selected.id && file.format === selected.format) : current
})
const bulk = computed(() => files.value.length > 1)
const showZip = computed(() => props.bulkOnly && bulk.value)
const zipLabel = computed(() => `${copyText('download')} ZIP`)
const format = computed(() => files.value[0]?.format.toUpperCase())
const label = computed(() => {
  if (!bulk.value) {
    const single = copyText('downloadFormat', { format: format.value })
    return props.archived ? `${single} · ${copyText('reworkHistory')} #${props.file?.id}` : single
  }
  const all = zh.value ? '全部下载' : 'Download all'
  return props.bulkOnly ? all : `${all} (${files.value.length})`
})

// A temporary loss of access or a replaced file invalidates the whole in-flight batch,
// even if the previous state is restored before the next await resumes.
let revision = 0
function interrupt() { revision++ }
watch([
  unavailable, () => props.admin, () => props.archived, () => props.bulkOnly, () => props.invoice.id,
  () => files.value.map(file => `${file.id}:${file.format}:${file.size}`).join(',')
], interrupt, { flush: 'sync' })
onBeforeUnmount(interrupt)
onDeactivated(interrupt)

function startDownload(name: string, blob: Blob) {
  const link = document.createElement('a')
  const url = URL.createObjectURL(blob)
  try {
    link.href = url
    link.download = name
    document.body.appendChild(link)
    link.click()
  } finally {
    link.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

function report(started: number, missed: string[]) {
  const count = zh.value ? `已发起 ${started} 份下载。` : `Started ${started} of ${started + missed.length} downloads. `
  const hint = zh.value ? '若浏览器拦截多个文件，可在详情中下载 ZIP。' : 'If your browser blocks multiple downloads, download a ZIP in Details.'
  if (!missed.length) {
    app.showInfo(count + hint, 5000)
    return
  }
  const retry = zh.value
    ? `${missed.join('、')} 未能发起，请在详情中逐份重试。`
    : `${missed.join(', ')} did not start. Retry each file in Details. `
  app.showError(count + retry + (started > 1 ? hint : ''), 7000)
}

async function download(asZip = false) {
  if (locked.value || !files.value.length || (props.bulkOnly && !bulk.value) || (asZip && !showZip.value)) return
  const { id } = props.invoice
  const { admin, archived } = props
  const initial = revision
  const batch = files.value.map(file => ({ ...file }))
  const started = new Set<string>()
  const inputs: { file: InvoiceAttachment; blob: Blob }[] = []
  activeDownloads.set(id, asZip ? zipOwner : owner)
  try {
    for (const file of batch) {
      if (initial !== revision) return
      try {
        const blob = await invoicesAPI.downloadAttachment(id, file, admin)
        if (initial !== revision) return
        if (asZip) {
          inputs.push({ file, blob })
          continue
        }
        const version = archived ? `-archive-${file.id}` : ''
        startDownload(`invoice-${id}${version}.${file.format}`, blob)
        started.add(file.format)
      } catch (error) {
        if (initial !== revision) return
        if (asZip || batch.length === 1) throw error
        const status = (error as { status?: number } | null)?.status
        if (handleAccessError(error) || status === 401 || status === 403) break
      }
    }
    if (asZip) {
      const zip = await packageInvoiceFiles(id, inputs)
      if (initial !== revision) return
      startDownload(`invoice-${id}.zip`, zip)
      app.showInfo(zh.value ? '已发起 ZIP 下载。' : 'ZIP download started.')
    } else if (batch.length > 1) {
      report(started.size, batch.filter(file => !started.has(file.format)).map(file => file.format.toUpperCase()))
    }
  } catch (error) {
    if (initial !== revision || handleAccessError(error)) return
    const zipError = zh.value ? '无法下载 ZIP，请刷新后重试或逐份下载。' : 'Could not download the ZIP. Refresh to retry or download files individually.'
    app.showError(asZip ? zipError : copyText('downloadError'))
  } finally {
    activeDownloads.delete(id)
  }
}
</script>

<template>
  <button v-if="files.length && (!bulkOnly || bulk)" type="button"
    class="iv-download" :class="{ 'iv-quick': !file && !bulkOnly, 'iv-bulk': bulk }"
    :disabled="locked" :aria-label="label" :title="label"
    :aria-busy="loading" @click="download()" v-bind="$attrs">
    <Icon :name="loading ? 'refresh' : 'download'" :size="bulk && !bulkOnly ? 'xs' : 'sm'"
      :class="{ 'motion-safe:animate-spin': loading }" aria-hidden="true" />
    <span v-if="bulk">{{ label }}</span>
    <span v-else-if="!file || archived">{{ format }}</span>
    <span v-else-if="!admin">{{ copyText('download') }}</span>
  </button>
  <button v-if="showZip" type="button" class="iv-download iv-zip" :disabled="locked"
    :aria-label="zipLabel" :aria-busy="zipping" @click="download(true)">
    <Icon v-if="zipping" name="refresh" size="sm" class="absolute motion-safe:animate-spin" aria-hidden="true" />
    <span :class="{ invisible: zipping }">{{ zipLabel }}</span>
  </button>
</template>

<style scoped>
.iv-quick.iv-bulk { gap: 3px; padding-inline: 3px; }
.iv-zip { position: relative; color: var(--ui-text-muted); }
.iv-download:focus-visible { outline: 2px solid var(--ui-primary); outline-offset: 1px; }
</style>
