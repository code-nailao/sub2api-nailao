<script setup lang="ts">
import { ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useTeamText } from './text'

defineProps<{ title: string; value: string }>()
defineEmits<{ close: [] }>()
const t = useTeamText()
const reveal = ref(false)
const { copied, copyToClipboard } = useClipboard()
</script>

<template>
  <BaseDialog show :title="title" width="narrow" :close-on-click-outside="false" @close="$emit('close')">
    <div class="team-form">
      <p>{{ t.oneTime }}</p>
      <input :value="reveal ? value : '••••••••••••'" readonly class="input font-mono" :aria-label="title" autocomplete="off" />
      <div class="team-actions justify-end">
        <button type="button" class="btn btn-secondary" @click="reveal = !reveal">{{ reveal ? t.hide : t.reveal }}</button>
        <button type="button" class="btn btn-primary" @click="copyToClipboard(value, t.copied)">{{ copied ? t.copied : t.copy }}</button>
        <button type="button" class="btn btn-secondary" @click="$emit('close')">{{ t.close }}</button>
      </div>
    </div>
  </BaseDialog>
</template>
