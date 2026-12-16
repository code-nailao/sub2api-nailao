<script setup lang="ts">
import { computed } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { useAdminComplianceStore } from '@/stores/adminCompliance'
import MessageCenter from '@/features/sources/notifications/MessageCenter.vue'

const auth = useAuthStore()
const compliance = useAdminComplianceStore()
const scope = computed(() => {
  if (!auth.isAuthenticated || !auth.user?.id) return undefined
  if (auth.user.role === 'user') return 'user'
  if (auth.user.role === 'admin' && compliance.initialized && !compliance.shouldShow &&
    !compliance.loading && compliance.status?.required === false) return 'admin'
  return undefined
})
</script>

<template>
  <!-- The header persists across routes. Each authenticated identity owns its requests and dialogs. -->
  <div class="shrink-0">
    <MessageCenter v-if="scope" :key="`${scope}:${auth.user?.id}`" :scope="scope" />
    <span v-else class="block size-9" aria-hidden="true"></span>
  </div>
</template>
