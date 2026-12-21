<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import SupportImagePreview from '../console/SupportImagePreview.vue'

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
  drop: '松开以添加图片', full: '已添加 4 张图片', unsupported: '请选择 PNG、JPEG、WebP 或 GIF 图片',
  hint: '可粘贴或拖入 PNG、JPEG、WebP、GIF，每张不超过 5 MiB',
  count: '最多添加 4 张图片，本次选择未添加。', size: '单张图片不能超过 5 MiB，本次选择未添加。',
  invalid: '请选择非空的 PNG、JPEG、WebP 或 GIF 图片，本次选择未添加。'
} : {
  add: 'Add images', remove: 'Remove image', progress: 'Image upload progress',
  drop: 'Drop to add images', full: '4 images already added', unsupported: 'Choose PNG, JPEG, WebP or GIF images',
  hint: 'Paste or drop PNG, JPEG, WebP or GIF images, up to 5 MiB each.',
  count: 'Up to 4 images allowed. No new images added.', size: 'Each image must be 5 MiB or smaller. No new images added.',
  invalid: 'Choose non-empty PNG, JPEG, WebP or GIF images. No new images added.'
})
const error = ref<'count' | 'size' | 'invalid'>()
watch(files, () => { error.value = undefined })

// During a native drag the file list is protected until drop. Use the item
// types for feedback and keep the actual validation in add().
const form = computed(() => input.value?.form)
const prompt = ref<'drop' | 'full' | 'unsupported' | 'count'>()
let depth = 0
function clearDrag() {
  depth = 0
  prompt.value = undefined
}

function drag(event: DragEvent) {
  const data = event.dataTransfer
  if (props.busy || !data) return
  const items = Array.from(data.items ?? []).filter(item => item.kind === 'file')
  if (!items.length && !data.types?.includes('Files') && !data.files?.length) return
  event.preventDefault()
  if (event.type === 'dragenter') depth++
  if (full.value) prompt.value = 'full'
  else if (items.length + files.value.length > limit) prompt.value = 'count'
  else if (items.some(item => item.type && !types.includes(item.type))) prompt.value = 'unsupported'
  else prompt.value = 'drop'
  data.dropEffect = prompt.value === 'drop' ? 'copy' : 'none'
}

// The same input owns the whole new-ticket form or public reply editor.
// Nested controls emit their own enter/leave pairs while the pointer moves.
useEventListener(form, ['dragenter', 'dragover'], drag)
useEventListener(form, 'dragleave', () => {
  if (--depth <= 0) clearDrag()
})
useEventListener(window, ['dragend', 'drop', 'blur'], clearDrag)
watch(() => props.busy, clearDrag)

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
  clearDrag()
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
    <Transition name="ticket-drop">
      <div v-if="prompt" class="ticket-drop" :class="{ 'ticket-drop-blocked': prompt !== 'drop' }" role="status">
        <span>
          <Icon :name="prompt === 'drop' ? 'upload' : 'image'" size="md" aria-hidden="true" />
          {{ text[prompt] }}
        </span>
      </div>
    </Transition>
    <div class="ticket-image-row">
      <input ref="input" hidden type="file" multiple :accept="types.join(',')" :disabled="busy || full" @change="pick" />
      <button
        type="button" class="inline-flex min-h-9 shrink-0 items-center gap-1.5 rounded-[var(--su-control-radius)] border border-dashed border-default px-2.5 text-[13px] font-medium text-default enabled:hover:bg-muted disabled:opacity-60"
        :disabled="busy || full" :title="text.hint" @click="input?.click()"
      >
        <Icon name="image" size="sm" aria-hidden="true" />{{ text.add }}
        <span class="text-xs tabular-nums text-muted">{{ files.length }}/{{ limit }}</span>
      </button>
      <span v-if="!files.length" class="text-xs leading-5 text-muted">{{ text.hint }}</span>
      <ul v-else class="flex gap-3" :aria-label="text.add">
        <li v-for="(file, index) in files" :key="index" class="relative size-12">
          <SupportImagePreview :file="file" :index="index" />
          <button
            type="button" class="absolute -top-1 -right-1 grid size-5 place-items-center rounded-full border border-default bg-default text-default enabled:hover:text-error disabled:opacity-60"
            :disabled="busy" :aria-label="`${text.remove} ${index + 1}`" :title="text.remove" @click="remove(index)"
          >
            <Icon name="x" size="xs" aria-hidden="true" />
          </button>
        </li>
      </ul>
    </div>
    <p v-if="error" role="alert" class="text-xs text-error">{{ text[error] }}</p>
    <div v-if="files.length && percent !== null" class="flex items-center gap-2 text-xs tabular-nums text-muted">
      <progress class="h-1.5 min-w-0 flex-1 accent-primary" max="100" :value="percent" :aria-label="text.progress" />
      {{ percent }}%
    </div>
  </div>
</template>
