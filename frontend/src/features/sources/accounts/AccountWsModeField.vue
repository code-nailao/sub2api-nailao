<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import {
  OPENAI_WS_MODE_CTX_POOL,
  OPENAI_WS_MODE_HTTP_BRIDGE,
  OPENAI_WS_MODE_OFF,
  OPENAI_WS_MODE_PASSTHROUGH,
  resolveOpenAIWSModeHintKey,
  type OpenAIWSMode
} from '@/utils/openaiWsMode'

defineProps<{ mode: 'create' | 'edit' }>()
const wsMode = defineModel<OpenAIWSMode>({ required: true })
const { t } = useI18n()
const id = useId()
const options = computed(() => [
  { value: OPENAI_WS_MODE_OFF, label: t('admin.accounts.openai.wsModeOff') },
  { value: OPENAI_WS_MODE_CTX_POOL, label: t('admin.accounts.openai.wsModeCtxPool') },
  { value: OPENAI_WS_MODE_PASSTHROUGH, label: t('admin.accounts.openai.wsModePassthrough') },
  { value: OPENAI_WS_MODE_HTTP_BRIDGE, label: t('admin.accounts.openai.wsModeHttpBridge') }
])
const hintKey = computed(() => resolveOpenAIWSModeHintKey(wsMode.value))
</script>

<template>
  <div
    :data-testid="`${mode}-openai-ws-mode`"
    class="grid grid-cols-1 gap-3 border-t border-gray-200 pt-4 sm:grid-cols-[minmax(0,1fr)_16rem] sm:items-center sm:gap-4 dark:border-dark-600"
  >
    <div class="min-w-0 [overflow-wrap:anywhere]">
      <label :for="id" class="input-label mb-0">{{ t('admin.accounts.openai.wsMode') }}</label>
      <div :id="`${id}-description`">
        <p class="input-hint">{{ t('admin.accounts.openai.wsModeDesc') }}</p>
        <p v-if="hintKey" class="input-hint">{{ t(hintKey) }}</p>
      </div>
    </div>
    <Select
      :id="id"
      v-model="wsMode"
      class="min-w-0"
      :data-testid="`${mode}-openai-ws-mode-select`"
      :aria-label="t('admin.accounts.openai.wsMode')"
      :aria-describedby="`${id}-description`"
      :options="options"
    />
  </div>
</template>
