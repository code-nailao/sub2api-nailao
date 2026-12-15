<template>
  <div class="flex flex-wrap justify-end gap-2 sm:gap-3">
    <UButton color="neutral" variant="outline"
      type="button"
      @click="emit('refresh')"
      :disabled="loading"
      class="su-button btn btn-secondary"
      :aria-label="t('common.refresh')"
      :title="t('common.refresh')"
    >
      <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
    </UButton>
    <div class="relative" ref="root" @focusout="onFocusOut">
      <UButton color="neutral" variant="outline"
        type="button"
        :aria-expanded="open"
        :aria-controls="open ? menuId : undefined"
        :aria-label="t('keys.columnSettings')"
        @click="open = !open"
        class="su-button btn btn-secondary px-2 md:px-3"
        :title="t('keys.columnSettings')"
      >
        <svg class="h-4 w-4 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 4.5v15m6-15v15m-10.875 0h15.75c.621 0 1.125-.504 1.125-1.125V5.625c0-.621-.504-1.125-1.125-1.125H4.125C3.504 4.5 3 5.004 3 5.625v12.75c0 .621.504 1.125 1.125 1.125z" />
        </svg>
        <span class="hidden md:inline">{{ t('keys.columnSettings') }}</span>
      </UButton>
      <div
        v-if="open"
        :id="menuId"
        role="group"
        :aria-label="t('keys.columnSettings')"
        :style="style"
        class="absolute z-50 overflow-y-auto rounded-lg border border-gray-200 bg-white py-1 shadow-lg dark:border-dark-600 dark:bg-dark-800"
      >
        <button
          v-for="col in options"
          :key="col.key"
          type="button"
          :aria-pressed="col.visible"
          @click="emit('toggle', col.key)"
          class="flex w-full items-center justify-between px-4 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
        >
          <span>{{ col.label }}</span>
          <Icon
            v-if="col.visible"
            name="check"
            size="sm"
            class="text-primary-500"
            :stroke-width="2"
          />
        </button>
      </div>
    </div>
    <UButton type="button" @click="emit('create')" class="su-button su-button-solid btn btn-primary" data-tour="keys-create-btn">
      <Icon name="plus" size="md" />
      {{ t('keys.createKey') }}
    </UButton>
  </div>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useToolbarMenu } from '@/features/sources/console/useToolbarMenu'

defineProps<{
  loading: boolean
  options: { key: string; label: string; visible: boolean }[]
}>()
const emit = defineEmits<{ refresh: []; create: []; toggle: [key: string] }>()
const { t } = useI18n()
const { open, root, style } = useToolbarMenu(192)
const menuId = useId()

function onFocusOut(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !root.value?.contains(event.relatedTarget)) {
    open.value = false
  }
}
</script>
