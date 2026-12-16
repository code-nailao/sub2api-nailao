<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import TicketImagePreview from './TicketImagePreview.vue'

const props = defineProps<{ busy: boolean; progress: number | null }>()
const files = defineModel<File[]>({ required: true })
const input = ref<HTMLInputElement>()
const types = ['image/png', 'image/jpeg', 'image/webp', 'image/gif']
const limit = 4
const full = computed(() => files.value.length >= limit)
const percent = computed(() => props.progress === null ? null : Math.min(100, Math.max(0, Math.round(props.progress))))
const { locale } = useI18n()
const text = computed(() => locale.value.startsWith('zh') ? {
  add: '添加图片', remove: '移除图片', progress: '图片上传进度',
  hint: '可粘贴或拖入 PNG、JPEG、WebP、GIF，每张不超过 5 MiB',
  count: '最多添加 4 张图片，本次选择未添加。', size: '单张图片不能超过 5 MiB，本次选择未添加。',
  invalid: '请选择非空的 PNG、JPEG、WebP 或 GIF 图片，本次选择未添加。'
} : {
  add: 'Add images', remove: 'Remove image', progress: 'Image upload progress',
  hint: 'Paste or drop PNG, JPEG, WebP or GIF images, up to 5 MiB each.',
  count: 'Up to 4 images allowed. No new images added.', size: 'Each image must be 5 MiB or smaller. No new images added.',
  invalid: 'Choose non-empty PNG, JPEG, WebP or GIF images. No new images added.'
})
const error = ref<'count' | 'size' | 'invalid'>()
watch(files, () => { error.value = undefined })

function add(incoming: File[]) {
  if (props.busy || !incoming.length) return
  if (files.value.length + incoming.length > limit) error.value = 'count'
  else if (incoming.some(file => !file.size || !types.includes(file.type))) error.value = 'invalid'
  else if (incoming.some(file => file.size > 5 * 1024 * 1024)) error.value = 'size'
  else files.value = [...files.value, ...incoming]
}

function pick(event: Event) {
  const target = event.target as HTMLInputElement
  add(Array.from(target.files ?? []))
  target.value = ''
}

function transferFiles(data: DataTransfer | null) {
  if (data?.files?.length) return Array.from(data.files)
  return Array.from(data?.items ?? [])
    .filter(item => item.kind === 'file')
    .map(item => item.getAsFile())
    .filter((file): file is File => file !== null)
}

function paste(event: ClipboardEvent) {
  const images = transferFiles(event.clipboardData).filter(file => file.type.startsWith('image/'))
  if (!images.length || props.busy) return
  event.preventDefault()
  add(images)
}

function drop(event: DragEvent) {
  const incoming = transferFiles(event.dataTransfer)
  if (!incoming.length) return
  event.preventDefault()
  add(incoming)
}

function remove(index: number) {
  if (!props.busy) files.value = files.value.filter((_, i) => i !== index)
}

defineExpose({ paste, drop })
</script>

<template>
  <div class="grid min-w-0 gap-2">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <input ref="input" hidden type="file" multiple :accept="types.join(',')" :disabled="busy || full" @change="pick" />
      <button
        type="button" class="inline-flex min-h-9 shrink-0 items-center gap-1.5 rounded-[var(--su-control-radius)] border border-dashed border-default px-2.5 text-[13px] font-medium text-default enabled:hover:bg-muted disabled:opacity-60"
        :disabled="busy || full" @click="input?.click()"
      >
        <Icon name="image" size="sm" aria-hidden="true" />{{ text.add }}
        <span class="text-xs tabular-nums text-muted">{{ files.length }}/{{ limit }}</span>
      </button>
      <span class="flex-auto basis-48 text-xs leading-5 text-muted">{{ text.hint }}</span>
    </div>
    <ul v-if="files.length" class="flex flex-wrap gap-3 pt-1" :aria-label="text.add">
      <li v-for="(file, index) in files" :key="index" class="relative size-16">
        <TicketImagePreview :file="file" :index="index" />
        <button
          type="button" class="absolute -top-1 -right-1 grid size-6 place-items-center rounded-full border border-default bg-default text-default enabled:hover:text-error disabled:opacity-60"
          :disabled="busy" :aria-label="`${text.remove} ${index + 1}`" :title="text.remove" @click="remove(index)"
        >
          <Icon name="x" size="sm" aria-hidden="true" />
        </button>
      </li>
    </ul>
    <p v-if="error" role="alert" class="text-xs text-error">{{ text[error] }}</p>
    <div v-if="files.length && percent !== null" class="flex items-center gap-2 text-xs tabular-nums text-muted">
      <progress class="h-1.5 min-w-0 flex-1 accent-primary" max="100" :value="percent" :aria-label="text.progress" />
      {{ percent }}%
    </div>
  </div>
</template>
