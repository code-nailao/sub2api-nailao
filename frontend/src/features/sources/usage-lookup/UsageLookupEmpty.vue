<script setup lang="ts">
import { computed } from 'vue'
import { useUsageLookupText } from './messages'

const props = defineProps<{
  lookup?: string
  blocked: boolean
  admin?: boolean
}>()
const { t: text } = useUsageLookupText()
// Only the submitted search selects guidance. Match labels come from request_match.
const prefix = computed(() => props.lookup?.startsWith('^'))
const historyHint = computed(() => {
  if (props.lookup?.startsWith('msg_')) return 'messageHistory'
  if (props.lookup?.startsWith('resp_')) return 'responseHistory'
  return ''
})
</script>

<template>
  <div role="status" class="space-y-1.5 text-balance text-center text-sm text-muted [overflow-wrap:anywhere]">
    <p class="font-medium text-highlighted">
      {{ text(blocked ? 'matchEmpty' : admin && !prefix ? 'noMatch' : 'noPersonalMatch') }}
    </p>
    <p v-if="historyHint">{{ text(historyHint) }}</p>
    <p>{{ text('billingUnknown') }} {{ text(prefix ? 'prefixMiss' : lookup ? 'billingId' : 'noMatchHint') }}</p>
    <slot />
  </div>
</template>
