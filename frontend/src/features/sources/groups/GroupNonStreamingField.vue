<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'

const restricted = defineModel<boolean>({ required: true })
const { t } = useI18n()
const id = useId()
</script>

<template>
  <div class="flex items-center justify-between gap-4">
    <div>
      <p :id="`${id}-label`" class="input-label mb-0">{{ t('admin.groups.nonStreaming.label') }}</p>
      <p :id="`${id}-hint`" class="input-hint">{{ t('admin.groups.nonStreaming.hint') }}</p>
    </div>
    <Toggle
      v-model="restricted"
      :aria-labelledby="`${id}-label`"
      :aria-describedby="`${id}-hint`"
      data-testid="group-non-streaming-toggle"
    />
  </div>
</template>
