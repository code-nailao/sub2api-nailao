<script setup lang="ts">
import { useTeamText } from './text'
defineProps<{ page: number; pages: number; total: number }>()
defineEmits<{ change: [page: number] }>()
const t = useTeamText()
</script>

<template>
  <div v-if="total || page > 1" class="team-actions justify-end py-3 text-sm text-muted">
    <span class="me-auto">{{ t.total }} {{ total }}</span>
    <button class="btn btn-secondary btn-sm" :disabled="page <= 1" @click="$emit('change', page - 1)">{{ t.prev }}</button>
    {{ page }} / {{ Math.max(pages, 1) }}
    <button class="btn btn-secondary btn-sm" :disabled="page >= pages" @click="$emit('change', page + 1)">{{ t.next }}</button>
  </div>
</template>
