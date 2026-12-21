<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useTicketText } from './ticketText'

defineProps<{ email: string }>()
const { copied, copyToClipboard } = useClipboard()
const { text } = useTicketText()
</script>

<template>
  <span class="requester-email">
    <span class="sr-only">{{ text.registrationEmail }}</span>
    <bdi dir="ltr" class="select-text" :title="email">{{ email }}</bdi>
    <button
      type="button" class="requester-copy" :title="text.copyEmail" :aria-label="text.copyEmail"
      @click="copyToClipboard(email, text.copiedEmail)"
    ><Icon :name="copied ? 'check' : 'copy'" size="sm" aria-hidden="true" /></button>
  </span>
</template>
