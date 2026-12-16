<template>
  <UButton
    type="button"
    color="neutral"
    variant="outline"
    square
    class="size-[var(--su-control-height)] shrink-0 p-0"
    :title="t('common.refresh')"
    :aria-label="t('common.refresh')"
    :disabled="loading"
    :aria-busy="loading"
    @click="$emit('refresh')"
  >
    <Icon name="refresh" size="md" aria-hidden="true" :class="{ 'motion-safe:animate-spin': loading }" />
  </UButton>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ loading: boolean }>()
defineEmits<{ refresh: [] }>()
const { t } = useI18n()
</script>
