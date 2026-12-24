<script setup lang="ts">
import { type errorKey, useTeamText } from './text'
defineProps<{ source: { loading: boolean; error?: ReturnType<typeof errorKey>; load: () => Promise<void> }; empty?: boolean }>()
const t = useTeamText()
</script>

<template>
  <div v-if="source.error" role="alert" class="team-actions py-4 text-error">
    {{ t[source.error] }} <button type="button" class="btn btn-secondary btn-sm" @click="source.load()">{{ t.retry }}</button>
  </div>
  <p v-else-if="source.loading" class="py-6 text-center text-muted" role="status">{{ t.loading }}</p>
  <template v-else-if="empty"><slot name="empty"><p class="py-6 text-center text-muted">{{ t.empty }}</p></slot></template>
  <slot v-else />
</template>
