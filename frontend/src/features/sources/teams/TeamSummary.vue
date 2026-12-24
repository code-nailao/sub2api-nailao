<script setup lang="ts">
import { RouterLink } from 'vue-router'
import { useTeams } from './state'
import { useTeamText } from './text'

const directory = useTeams()
const t = useTeamText()
</script>

<template>
  <section v-if="directory.enabled" class="flex flex-wrap items-center gap-4 rounded-[var(--console-radius-card)] border border-[var(--console-line)] bg-[var(--console-surface)] p-4 text-sm">
    <div class="flex min-w-0 flex-wrap items-center gap-x-6 gap-y-3">
      <div class="flex items-center gap-2">
        <span class="text-muted">{{ t.joined }}</span>
        <strong class="text-lg tabular-nums">{{ directory.data.length }}</strong>
      </div>
      <div v-if="directory.current" class="flex min-w-0 items-center gap-2">
        <span class="shrink-0 text-muted">{{ t.current }}</span>
        <strong class="truncate">{{ directory.current.name }}</strong>
      </div>
    </div>
    <div class="ms-auto flex flex-wrap gap-2">
      <RouterLink class="btn btn-secondary btn-sm" to="/teams">{{ t.browse }}</RouterLink>
      <RouterLink v-if="directory.current" class="btn btn-primary btn-sm" :to="'/teams/' + directory.current.id">{{ t.enter }}</RouterLink>
    </div>
  </section>
</template>
