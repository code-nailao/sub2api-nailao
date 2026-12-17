<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useObjectUrl } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useSupportAccess } from '../console/useSupportAccess'

const props = defineProps<{
  index: number
  file?: File
  load?: (signal: AbortSignal) => Promise<Blob>
}>()
const { locale } = useI18n()
const { handleAccessError } = useSupportAccess()
const text = computed(() => locale.value.startsWith('zh') ? {
  preview: '预览图片', retry: '重试', failed: '图片加载失败', loading: '加载图片中', zoom: '查看原始尺寸', fit: '适应窗口'
} : {
  preview: 'Preview image', retry: 'Retry', failed: 'Image failed to load', loading: 'Loading image', zoom: 'Show actual size', fit: 'Fit to window'
})
const title = computed(() => `${text.value.preview} ${props.index + 1}`)
const open = ref(false)
const zoomed = ref(false)
const failed = ref(false)
const downloaded = shallowRef<Blob>()
const url = useObjectUrl(() => failed.value ? undefined : props.file ?? downloaded.value)
const controller = new AbortController()

function fail() {
  open.value = false
  failed.value = true
  downloaded.value = undefined
}

async function loadImage() {
  failed.value = false
  if (!props.load) return
  const { signal } = controller
  try {
    const blob = await props.load(signal)
    if (!signal.aborted) downloaded.value = blob
  } catch (error) {
    if (!signal.aborted && !handleAccessError(error)) fail()
  }
}

watch(() => props.file, () => {
  open.value = false
  failed.value = false
})
onMounted(loadImage)
onBeforeUnmount(() => controller.abort())
</script>

<template>
  <button
    v-if="failed" type="button"
    class="flex size-full flex-col items-center justify-center gap-1 rounded-[var(--su-control-radius)] bg-muted text-xs text-muted hover:text-highlighted"
    :aria-label="`${text.failed} · ${text.retry} ${index + 1}`" :title="text.failed" @click="loadImage"
  >
    <Icon name="refresh" size="sm" aria-hidden="true" />{{ text.retry }}
  </button>
  <button
    v-else-if="url" type="button" aria-haspopup="dialog" :aria-label="title" :title="title"
    class="block size-full cursor-zoom-in overflow-hidden rounded-[var(--su-control-radius)] border border-default bg-muted hover:border-primary"
    @click="zoomed = false; open = true"
  >
    <img :key="url" :src="url" alt="" class="size-full object-cover" draggable="false" @error="fail" />
  </button>
  <span v-else class="grid size-full place-items-center text-muted" role="status">
    <Icon name="image" size="md" class="motion-safe:animate-pulse" aria-hidden="true" />
    <span class="sr-only">{{ text.loading }}</span>
  </span>
  <BaseDialog
    v-if="open && url" :show="open" :title="title" width="extra-wide"
    :close-on-click-outside="true" @close="open = false"
  >
    <div class="max-h-[70dvh] overflow-auto">
      <button
        type="button" class="block min-w-full" :class="zoomed ? 'w-max cursor-zoom-out' : 'w-full cursor-zoom-in'"
        :aria-label="zoomed ? text.fit : text.zoom" :title="zoomed ? text.fit : text.zoom" @click="zoomed = !zoomed"
      >
        <img :src="url" :alt="title" class="mx-auto" :class="zoomed ? 'max-w-none' : 'max-h-[70dvh] max-w-full object-contain'" @error="fail" />
      </button>
    </div>
  </BaseDialog>
</template>
