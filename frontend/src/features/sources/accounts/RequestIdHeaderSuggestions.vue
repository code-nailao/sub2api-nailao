<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'

export interface RequestIdHeaderSuggestion {
  names: string[]
  source: 'gateway' | 'account_test' | ''
  conflict: boolean
}

const props = defineProps<{ suggestion: RequestIdHeaderSuggestion; routeChanged: boolean }>()
const model = defineModel<string>({ required: true })
const auth = useAuthStore()
const { t } = useI18n()

// Render only known labels. A response can never supply arbitrary button text
// or change which headers the original free-form input accepts.
const allowed = [
  'X-Request-ID', 'Request-ID', 'X-RequestId', 'X-Client-Request-ID',
  'X-Oneapi-Request-Id', 'X-Goog-Request-ID', 'XAI-Request-ID'
]
const source = computed(() => {
  if (props.suggestion.source === 'gateway') return t('admin.accounts.requestIdSuggestions.gateway')
  if (props.suggestion.source === 'account_test') return t('admin.accounts.requestIdSuggestions.accountTest')
  return ''
})
const names = computed(() => {
  const { names, conflict } = props.suggestion
  if (!source.value || !Array.isArray(names) || typeof conflict !== 'boolean') return []
  return allowed.filter(name => names.includes(name))
})
const isCurrent = (name: string) => name.toLowerCase() === model.value.trim().toLowerCase()
</script>

<template>
  <div v-if="auth.isAdmin" class="mt-2 space-y-1.5 text-xs text-muted" data-testid="request-id-suggestions">
    <p v-if="routeChanged">{{ t('admin.accounts.requestIdSuggestions.changed') }}</p>
    <template v-else>
      <p v-if="source && suggestion.conflict" class="text-amber-700 dark:text-amber-300">
        {{ t('admin.accounts.requestIdSuggestions.conflict') }}
      </p>
      <p v-if="!names.length">{{ t('admin.accounts.requestIdSuggestions.empty') }}</p>
      <template v-else>
        <p>
          <span class="mr-1 font-medium text-default">{{ source }}</span>
          {{ t('admin.accounts.requestIdSuggestions.hint') }}
        </p>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="name in names"
            :key="name"
            type="button"
            class="btn btn-secondary btn-sm max-w-full"
            :disabled="isCurrent(name)"
            @click="model = name"
          >
            <span>{{ isCurrent(name) ? t('admin.accounts.requestIdSuggestions.current') : t('admin.accounts.requestIdSuggestions.use') }}</span>
            <code class="break-all text-xs">{{ name }}</code>
          </button>
        </div>
      </template>
    </template>
  </div>
</template>
