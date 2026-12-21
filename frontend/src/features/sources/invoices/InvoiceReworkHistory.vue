<script setup lang="ts">
import { ref, shallowRef, watch } from 'vue'
import { invoicesAPI, type Invoice, type InvoiceRework } from '@/api/invoices'
import { formatDateTimeToMinute } from '@/utils/format'
import InvoiceDownload from './InvoiceDownload.vue'
import InvoicePictureGallery from './InvoicePictureGallery.vue'
import { useInvoiceI18n } from './messages'

const props = defineProps<{ record: Invoice }>()
const { t: copyText, locale } = useInvoiceI18n()
const history = shallowRef<InvoiceRework[]>([])
const failed = ref(false)
const attempt = ref(0)

// The list deliberately omits the archived files and internal notes.
watch([() => props.record, attempt], async ([row], _, onCleanup) => {
  history.value = []
  failed.value = false
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    const detail = row.reworks?.length ? row : await invoicesAPI.record(row.id, true, controller.signal)
    if (controller.signal.aborted) return
    if (!detail?.reworks?.length || detail.reworks[0].id !== row.rework_id) {
      failed.value = true
      return
    }
    history.value = detail.reworks
  } catch {
    if (!controller.signal.aborted) failed.value = true
  }
}, { immediate: true })
</script>

<template>
  <div class="iv-history rounded-[var(--su-panel-radius)] border border-default px-3 py-2 text-sm">
    <div v-if="failed" class="flex flex-wrap justify-between gap-2" role="status">
      {{ copyText('reworkHistoryError') }}
      <button type="button" class="iv-link" @click="attempt++">{{ copyText('refresh') }}</button>
    </div>
    <div v-else-if="!history.length" class="h-5 w-36 rounded bg-muted motion-safe:animate-pulse" aria-busy="true"></div>
    <template v-else>
      <p v-if="record.reworking" class="mb-2 border-b border-default pb-2">
        <span class="mr-2 text-muted">{{ copyText('reworkReason') }}</span>{{ history[0].reason }}
      </p>
      <details>
        <summary class="cursor-pointer font-medium">
          {{ copyText('reworkHistory') }} ({{ history.length }})
          <span class="ml-1 text-xs font-normal text-muted">{{ copyText('internal') }}</span>
        </summary>
        <ol class="divide-y divide-default">
          <li v-for="item in history" :key="item.id" class="space-y-1 py-2 last:pb-0">
            <p class="text-xs leading-5 text-muted">
              {{ formatDateTimeToMinute(item.created_at, locale) }} · {{ copyText('operator') }} #{{ item.created_by }}
            </p>
            <p class="whitespace-pre-wrap">{{ item.reason }}</p>
            <div class="flex flex-wrap items-center justify-between gap-x-2">
              <p><span class="mr-2 text-muted">{{ copyText('previousNumber') }}</span>{{ item.previous_number }}</p>
              <div class="flex flex-wrap gap-x-1">
                <InvoiceDownload v-for="file in item.attachments" :key="file.id"
                  :invoice="record" :file="file" admin archived />
              </div>
            </div>
            <InvoicePictureGallery v-if="item.pictures?.length" :invoice-id="record.id" :pictures="item.pictures" admin archived />
          </li>
        </ol>
      </details>
    </template>
  </div>
</template>

<style scoped>
.iv-history { overflow-wrap: anywhere; }
</style>
