<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAdminRequesterText } from './AdminRequester'

defineProps<{ email: string; showLabel?: boolean }>()
const { copied, copyToClipboard } = useClipboard()
const text = useAdminRequesterText()
</script>

<template>
  <span class="requester-email">
    <span class="requester-email-label" :class="{ 'sr-only': !showLabel }">{{ text.registrationEmail }}</span>
    <bdi dir="ltr" class="select-text" @click.stop :title="email">{{ email }}</bdi>
    <button
      type="button" class="requester-copy" :title="text.copyEmail" :aria-label="text.copyEmail"
      @click.stop="copyToClipboard(email, text.copiedEmail)"
    ><Icon :name="copied ? 'check' : 'copy'" size="sm" aria-hidden="true" /></button>
  </span>
</template>
