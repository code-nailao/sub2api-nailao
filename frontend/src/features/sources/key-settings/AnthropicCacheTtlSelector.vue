<template>
  <div>
    <label for="key-form-anthropic-cache-ttl" class="input-label">{{ t('keys.anthropicCacheTtl.label') }}</label>
    <Select
      id="key-form-anthropic-cache-ttl"
      :model-value="mode"
      :options="options"
      :aria-label="t('keys.anthropicCacheTtl.label')"
      aria-describedby="key-form-anthropic-cache-ttl-hint"
      @update:model-value="updateMode"
    />
    <p id="key-form-anthropic-cache-ttl-hint" class="input-hint">{{ t('keys.anthropicCacheTtl.hint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import type { AnthropicCacheTtlMode } from '@/types'

const mode = defineModel<AnthropicCacheTtlMode>({ required: true })
const { t } = useI18n()
const options = computed(() => [
  { value: 'inherit', label: t('keys.anthropicCacheTtl.inherit') },
  { value: 'off', label: t('keys.anthropicCacheTtl.off') },
  { value: '5m', label: t('keys.anthropicCacheTtl.fiveMinutes') },
  { value: '1h', label: t('keys.anthropicCacheTtl.oneHour') }
])

function updateMode(value: string | number | boolean | null) {
  if (value === 'inherit' || value === 'off' || value === '5m' || value === '1h') {
    mode.value = value
  }
}
</script>
