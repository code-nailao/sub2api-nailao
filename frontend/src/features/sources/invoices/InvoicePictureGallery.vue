<script setup lang="ts">
import { computed, onActivated, onDeactivated, ref, useId, watch } from 'vue'
import { invoicesAPI, type InvoicePicture } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import SupportImagePreview from '../console/SupportImagePreview.vue'
import { useSupportAccess } from '../console/useSupportAccess'
import { useInvoiceI18n } from './messages'

const props = defineProps<{
  invoiceId: number
  pictures: InvoicePicture[]
  admin: boolean
  archived?: boolean
  disabled?: boolean
}>()
const { locale, t: copyText } = useInvoiceI18n()
const { mode } = useSupportAccess()
const zh = computed(() => locale.value.startsWith('zh'))
const heading = computed(() => {
  if (props.archived) return zh.value ? '历史补充图片' : 'Archived supplementary images'
  if (props.admin) return zh.value ? '已交付的补充图片' : 'Delivered supplementary images'
  return copyText('pictures')
})
const listId = useId()
const active = ref(true)
const expanded = ref(false)
// Keep routine screenshots visible, but don't fetch multi-megabyte scans
// simply because someone opened an invoice to check its number.
const eagerPreviewBytes = 2 * 1024 * 1024
function deferredLabel(bytes: number) {
  return bytes > eagerPreviewBytes ? `${(bytes / 1048576).toFixed(1)} MiB` : undefined
}
const visible = computed(() => active.value && Number.isSafeInteger(props.invoiceId) && props.invoiceId > 0 &&
  (props.admin || (!props.archived && mode.value !== 'disabled')))
const items = computed(() => {
  const seen = new Set<number>()
  return (props.pictures ?? []).filter(picture => {
    if (!picture || !Number.isSafeInteger(picture.id) || picture.id <= 0 || seen.has(picture.id) ||
        !Number.isSafeInteger(picture.size) || picture.size <= 0 ||
        (picture.format !== 'jpg' && picture.format !== 'png')) return false
    seen.add(picture.id)
    return true
  })
})

// Historical deliveries can coexist in the same dialog. Only load the one explicitly expanded.
watch([() => props.invoiceId, () => props.admin, () => props.archived, () => props.disabled,
  () => items.value.map(item => item.id).join(',')], () => { expanded.value = false })
onDeactivated(() => {
  active.value = false
  expanded.value = false
})
onActivated(() => { active.value = true })

function label(index: number, download = false) {
  if (zh.value) return `${download ? '下载' : '预览'}${heading.value} ${index + 1}`
  return `${download ? 'Download' : 'Preview'} ${props.archived ? 'archived ' : ''}supplementary image ${index + 1}`
}

function filename(picture: InvoicePicture) {
  return `invoice-${props.invoiceId}-${props.archived ? 'archive-' : ''}picture-${picture.id}.${picture.format}`
}
</script>

<template>
  <section v-if="visible && items.length" class="iv-picture-gallery min-w-0" :aria-label="heading">
    <button v-if="archived" type="button"
      class="inline-flex min-h-8 items-center gap-1 text-xs font-medium text-muted enabled:hover:text-highlighted disabled:opacity-60"
      :aria-expanded="expanded" :aria-controls="listId" :disabled="disabled" @click="expanded = !expanded">
      <Icon :name="expanded ? 'chevronDown' : 'chevronRight'" size="sm" aria-hidden="true" />
      {{ heading }} ({{ items.length }})
    </button>
    <h4 v-else class="mb-2 font-medium text-highlighted">{{ heading }}</h4>
    <div :id="listId" :hidden="archived && !expanded">
      <ul v-if="!archived || expanded" class="flex flex-wrap gap-2">
        <li v-for="(picture, index) in items"
          :key="`${admin}-${archived}-${invoiceId}-${picture.id}-${picture.format}-${picture.size}`"
          class="grid" :class="archived ? 'w-16 grid-rows-[4rem_2rem]' : 'w-20 grid-rows-[5rem_2rem] sm:w-24 sm:grid-rows-[6rem_2rem]'">
          <SupportImagePreview :index="index" :label="label(index)" :disabled="disabled"
            :deferred-label="deferredLabel(picture.size)"
            :load="signal => invoicesAPI.downloadPicture(invoiceId, picture, admin, signal)">
            <template #actions="{ url }">
              <a v-if="url" :href="url" :download="filename(picture)"
                :aria-label="`${label(index, true)} (${picture.format.toUpperCase()})`" :title="label(index, true)"
                class="inline-flex items-center justify-center gap-1 rounded-[var(--su-control-radius)] text-xs font-medium text-primary hover:bg-muted">
                <Icon name="download" size="sm" aria-hidden="true" />{{ picture.format.toUpperCase() }}
              </a>
              <span v-else-if="picture.size > eagerPreviewBytes" class="self-center text-center text-xs text-muted">
                {{ zh ? '点击预览' : 'Preview' }}
              </span>
            </template>
          </SupportImagePreview>
        </li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.iv-picture-gallery :deep(:is(button, a):focus-visible) { outline: 2px solid var(--ui-primary, currentColor); outline-offset: 1px; }
</style>
