<template>
  <div class="flex flex-wrap items-center gap-3">
    <slot name="before"></slot>
    <UButton
      type="button"
      color="neutral"
      variant="outline"
      class="px-4"
      :aria-label="t('common.refresh')"
      :aria-busy="loading"
      :disabled="loading"
      @click="$emit('refresh')"
    >
      <Icon name="refresh" size="md" :class="[loading ? 'animate-spin' : '']" />
    </UButton>
    <slot name="after"></slot>
    <slot name="beforeCreate"></slot>
    <UButton type="button" class="px-4" @click="$emit('create')">{{ t('admin.accounts.createAccount') }}</UButton>
    <slot name="afterCreate"></slot>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ loading?: boolean }>()
defineEmits<{ refresh: [], create: [] }>()

const { t } = useI18n()
</script>
