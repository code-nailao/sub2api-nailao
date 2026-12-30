<script setup lang="ts">
import { computed, ref } from 'vue'
import { safeHubIcon } from './hubTypes'

const props = defineProps<{ icon?: string }>()
const source = computed(() => safeHubIcon(props.icon))
const failed = ref<string>()
</script>

<template>
  <img v-if="source && source !== failed" :key="source" :src="source" alt=""
    :class="{'rounded bg-black p-0.5': source === '/ops-assets/model-hub.png'}"
    class="shrink-0 object-contain" referrerpolicy="no-referrer" @error="failed = source" />
  <svg v-else aria-hidden="true" class="shrink-0" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round">
    <path d="m12 3 10 5-10 5L2 8l10-5Zm-10 9 10 5 10-5M2 16l10 5 10-5" />
  </svg>
</template>
