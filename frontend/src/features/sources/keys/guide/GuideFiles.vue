<template>
  <div class="min-w-0 space-y-4">
    <div v-for="(file, index) in files" :key="file.path" class="relative min-w-0">
      <p v-if="file.hint" class="mb-1.5 flex items-center gap-1 text-xs text-amber-600 dark:text-amber-400">
        <Icon name="exclamationCircle" size="sm" class="shrink-0" />
        {{ file.hint }}
      </p>
      <div class="su-card overflow-hidden bg-gray-900 dark:bg-dark-900">
        <div class="flex items-center justify-between gap-2 border-b border-gray-700 bg-gray-800 px-4 py-2 dark:border-dark-700 dark:bg-dark-800">
          <span class="min-w-0 font-mono text-xs text-gray-400 [overflow-wrap:anywhere]">{{ file.path }}</span>
          <button
            type="button"
            class="su-button flex min-h-9 shrink-0 items-center gap-1.5 px-2.5 py-1 text-xs font-medium sm:min-h-6"
            :class="copied === index
              ? 'bg-green-500/20 text-green-400'
              : 'bg-gray-700 text-gray-300 hover:bg-gray-600 hover:text-white'"
            :aria-label="t('keys.useKeyModal.copy') + ' ' + file.path"
            @click="copy(file.content, index, t('keys.copied'))"
          >
            <Icon :name="copied === index ? 'check' : 'clipboard'" size="sm" aria-hidden="true" />
            {{ copied === index ? t('keys.useKeyModal.copied') : t('keys.useKeyModal.copy') }}
          </button>
        </div>
        <pre
          tabindex="0"
          :aria-label="file.path"
          class="overflow-x-auto p-4 font-mono text-sm text-gray-100 focus-visible:outline-offset-[-2px]"
        ><code v-if="file.highlighted" v-html="file.highlighted"></code><code v-else v-text="file.content"></code></pre>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useKeyCopy } from '../useKeyCopy'
import type { GuideFile } from './files'

const props = defineProps<{ files: GuideFile[] }>()
const { t } = useI18n()
const { copied, copy, clear } = useKeyCopy<number>(2000)
watch(() => props.files, clear)
</script>
