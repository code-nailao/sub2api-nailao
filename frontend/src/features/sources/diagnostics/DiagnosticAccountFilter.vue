<script setup lang="ts">
import { computed, ref, shallowRef, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { list as listAccounts } from '@/api/admin/accounts'
import { useDiagnosticText } from './messages'

const props = defineProps<{ disabled?: boolean; invalid?: boolean }>()
const value = defineModel<string>({ required: true })
const name = defineModel<string>('name', { required: true })
const { t } = useI18n()
const { t: diagText } = useDiagnosticText()
const listId = useId()
const listbox = useTemplateRef<HTMLElement>('listbox')
const open = ref(false)
const activeIndex = ref(-1)
const loading = ref(false)
const failed = ref(false)
const choices = shallowRef<{ id: number; name: string }[]>([])

const text = computed({
  get: () => name.value || value.value,
  set: text => {
    value.value = text
    name.value = ''
    open.value = true
  }
})
const keyword = computed(() => {
  const query = value.value.trim()
  return open.value && !props.disabled && !name.value && !/^\d+$/.test(query) ? query : ''
})

watch(() => props.disabled, disabled => {
  if (disabled) open.value = false
})

watch(keyword, (query, _, onCleanup) => {
  activeIndex.value = -1
  choices.value = []
  failed.value = false
  loading.value = !!query
  if (!query) return

  const controller = new AbortController()
  const timer = setTimeout(async () => {
    try {
      const result = await listAccounts(1, 20, { search: query, lite: '1' }, { signal: controller.signal })
      if (!controller.signal.aborted) choices.value = result.items.map(({ id, name }) => ({ id, name }))
    } catch {
      if (!controller.signal.aborted) failed.value = true
    } finally {
      if (!controller.signal.aborted) loading.value = false
    }
  }, 300)
  onCleanup(() => {
    clearTimeout(timer)
    controller.abort()
  })
}, { flush: 'sync' })

const optionId = (index: number) => listId + '-' + index

function choose(account: { id: number; name: string }) {
  open.value = false
  value.value = String(account.id)
  name.value = account.name.trim()
}

function onKeydown(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229) return
  if (event.key === 'Escape' && keyword.value) {
    event.preventDefault()
    event.stopPropagation()
    open.value = false
    return
  }
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    open.value = true
    if (!keyword.value) return
    event.preventDefault()
    if (!choices.value.length) return
    const last = choices.value.length - 1
    activeIndex.value = event.key === 'ArrowDown'
      ? (activeIndex.value === last ? 0 : activeIndex.value + 1)
      : (activeIndex.value <= 0 ? last : activeIndex.value - 1)
    listbox.value?.children[activeIndex.value]?.scrollIntoView?.({ block: 'nearest' })
  }
  const active = choices.value[activeIndex.value]
  if (event.key === 'Enter' && active && keyword.value) {
    event.preventDefault()
    choose(active)
  }
}
</script>

<template>
  <div class="relative">
    <input
      v-model="text"
      name="account_id"
      class="input"
      role="combobox"
      aria-autocomplete="list"
      spellcheck="false"
      autocomplete="off"
      :disabled="disabled"
      :title="name || undefined"
      :placeholder="diagText('accountSearch')"
      :aria-label="diagText('accountSearch')"
      :aria-invalid="invalid || undefined"
      :aria-expanded="!!keyword"
      :aria-controls="keyword ? listId : undefined"
      :aria-activedescendant="keyword && activeIndex >= 0 ? optionId(activeIndex) : undefined"
      @focus="open = true"
      @blur="open = false"
      @keydown="onKeydown"
    />
    <div v-if="keyword" class="absolute inset-x-0 top-full z-30 mt-1 rounded-[var(--su-panel-radius)] border border-default bg-default shadow-lg">
      <ul :id="listId" ref="listbox" role="listbox" :aria-label="diagText('matchingAccounts')" class="max-h-52 overflow-auto">
        <li v-for="(account, index) in choices" :id="optionId(index)" :key="account.id"
          role="option" :aria-selected="index === activeIndex"
          class="flex cursor-pointer items-baseline justify-between gap-2 px-3 py-2 text-sm hover:bg-elevated"
          :class="{ 'bg-elevated': index === activeIndex }"
          @mousedown.prevent @click="choose(account)">
          <bdi class="min-w-0 truncate text-highlighted" :title="account.name">{{ account.name }}</bdi>
          <span class="shrink-0 text-xs text-muted">#{{ account.id }}</span>
        </li>
      </ul>
      <p v-if="loading || failed || !choices.length" role="status" class="p-3 text-xs text-muted">
        {{ loading ? t('common.loading') : diagText(failed ? 'accountSearchFailed' : 'noMatchingAccounts') }}
      </p>
    </div>
  </div>
</template>
