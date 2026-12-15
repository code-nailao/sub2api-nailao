<template>
  <UModal
    open
    scrollable
    :close="false"
    :transition="false"
    :dismissible="cancelOnBackdrop && !verifying"
    :content="{ onCloseAutoFocus: restoreFocus, onEscapeKeyDown: preventEscape }"
    :ui="{
      overlay: 'z-[60] bg-black/50',
      content: 'max-w-md divide-none',
      header: 'justify-center pb-0 text-center',
      wrapper: 'min-w-0',
      title: 'text-xl',
      description: 'text-toned',
      body: 'space-y-5'
    }"
    @update:open="onOpenChange"
  >
    <template #title>
      <span class="mx-auto mb-3 flex size-12 items-center justify-center rounded-full bg-muted text-primary">
        <Icon :name="icon" size="lg" aria-hidden="true" />
      </span>
      {{ title }}
    </template>
    <template #description>
      {{ hint }}
      <span v-if="account" class="mt-1 block font-medium text-highlighted [overflow-wrap:anywhere]">
        {{ account }}
      </span>
    </template>
    <template #body>
      <div :aria-busy="verifying">
        <slot />
      </div>
      <p v-if="verifying" role="status" class="flex items-center justify-center gap-2 text-sm text-muted">
        <LoadingSpinner size="sm" aria-hidden="true" />
        {{ t('common.verifying') }}
      </p>
      <button type="button" class="btn btn-secondary min-h-11 w-full" :disabled="verifying" @click="emit('cancel')">
        {{ t('common.cancel') }}
      </button>
    </template>
  </UModal>
</template>

<script setup lang="ts">
import UModal from '@nuxt/ui/components/Modal.vue'
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  title: string
  hint: string
  icon: 'shield' | 'lock'
  account?: string
  verifying: boolean
  cancelOnBackdrop?: boolean
}>()
const emit = defineEmits<{ cancel: [] }>()
const { t } = useI18n()
const previousFocus = document.activeElement

function onOpenChange(open: boolean) {
  if (!open) emit('cancel')
}

function preventEscape(event: KeyboardEvent) {
  event.preventDefault()
}

function restoreFocus(event: Event) {
  event.preventDefault()
  if (previousFocus instanceof HTMLElement && previousFocus.isConnected) {
    previousFocus.focus()
  }
}
</script>
