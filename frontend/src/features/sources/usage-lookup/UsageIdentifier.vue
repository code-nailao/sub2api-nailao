<script setup lang="ts">
import { computed, onScopeDispose, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import type { UsageRequestMatch } from '@/types'
import { useUsageLookupText } from './messages'
import { usageDiagnosticsLink, usageRequestLookupId } from './query'

const props = defineProps<{
  value?: string | null
  match?: UsageRequestMatch
  diagnostics?: boolean
  upstream?: boolean
  wrap?: boolean
}>()
const { t } = useI18n()
const { t: text } = useUsageLookupText()
const app = useAppStore()
const id = computed(() => usageRequestLookupId(props.value))
const sources: UsageRequestMatch[] = ['billing', 'upstream', 'diagnostic', 'client', 'gateway', 'message', 'response', 'attempt', 'row']
const source = computed(() => props.match && sources.includes(props.match) ? text('match.' + props.match) : '')
const copyLabel = computed(() => source.value && !props.upstream
  ? text('copyBillingId')
  : text('copyId', { label: props.upstream ? t('admin.usage.upstreamRequestId') : text('inputLabel') }))
const copied = ref('')
let timer: number | undefined
async function copy() {
  const value = id.value
  if (!value) return
  try {
    await navigator.clipboard.writeText(value)
    if (id.value !== value) return
    copied.value = value
    app.showSuccess(t(props.upstream ? 'admin.usage.upstreamRequestIdCopied' : 'admin.usage.requestIdCopied'))
    window.clearTimeout(timer)
    timer = window.setTimeout(() => { copied.value = '' }, 2000)
  } catch {
    app.showError(t('common.copyFailed'))
  }
}
onScopeDispose(() => window.clearTimeout(timer))
</script>

<template>
  <div class="min-w-0 text-xs" :class="{ 'max-w-48': !wrap }">
    <div v-if="id" class="flex min-w-0 items-center gap-1">
      <RouterLink
        v-if="diagnostics"
        :to="usageDiagnosticsLink(id)"
        :title="t('nav.requestDiagnostics') + ' · ' + id"
        class="min-w-0 rounded font-mono text-primary hover:underline focus-visible:ring-2 focus-visible:ring-primary"
        :class="wrap ? '[overflow-wrap:anywhere]' : 'truncate'"
      >{{ id }}</RouterLink>
      <code v-else class="min-w-0 text-toned" :class="wrap ? '[overflow-wrap:anywhere]' : 'truncate'" :title="id">{{ id }}</code>
      <button
        type="button"
        class="grid size-7 shrink-0 place-items-center rounded text-muted hover:bg-elevated hover:text-highlighted focus-visible:ring-2 focus-visible:ring-primary"
        :title="copied === id ? t('keys.copied') : source ? copyLabel : t('keys.copyToClipboard')"
        :aria-label="copyLabel"
        @click="copy"
      >
        <Icon :name="copied === id ? 'check' : 'copy'" size="sm" :class="{ 'text-success': copied === id }" aria-hidden="true" />
      </button>
    </div>
    <span v-else class="text-muted">—</span>
    <span v-if="source" class="inline-block rounded bg-primary/10 px-1.5 py-0.5 font-medium text-primary">{{ text('matchedBy', { source }) }}</span>
  </div>
</template>
