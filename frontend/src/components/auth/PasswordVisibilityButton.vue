<template>
  <UButton
    type="button"
    variant="ghost"
    color="neutral"
    square
    :disabled="disabled"
    :aria-controls="inputId"
    :aria-label="`${t('common.view')} ${label}`"
    :aria-pressed="visible"
    class="absolute inset-y-0 right-0 w-11 justify-center focus-visible:ring-inset"
    @click="visible = !visible"
  >
    <Icon :name="visible ? 'eyeOff' : 'eye'" size="md" aria-hidden="true" />
  </UButton>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  inputId: string
  label: string
  disabled?: boolean
}>()

const visible = defineModel<boolean>({ required: true })
const { t } = useI18n()
</script>
