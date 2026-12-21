<script setup lang="ts">
import { RouterLink } from 'vue-router'
import { useAdminRequester } from './AdminRequester'
import AdminRequesterEmail from './AdminRequesterEmail.vue'
import './AdminRequester.css'

const props = defineProps<{ userId: number; requester?: { email: string; username: string } }>()
const { auth, id, userLink, text } = useAdminRequester(props)
</script>

<template>
  <div v-if="auth.isAdmin" class="ticket-requester-cell">
    <template v-if="requester && userLink">
      <RouterLink
        :to="userLink" class="requester-name" target="_blank" rel="noopener noreferrer"
        :title="text.openUser" @click.stop
      >
        <bdi class="truncate">{{ requester.username?.trim() || text.noUsername }}</bdi>
        <span class="requester-id font-mono">#{{ id }}</span>
      </RouterLink>
      <AdminRequesterEmail v-if="requester.email" :key="requester.email" :email="requester.email" />
    </template>
    <span v-else class="requester-id font-mono">{{ id ? '#' + id : '—' }}</span>
  </div>
</template>
