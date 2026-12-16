<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import TicketList from './TicketList.vue'
import TicketNew from './TicketNew.vue'
import TicketThread from './TicketThread.vue'
import { useTicketText } from './ticketText'
import './tickets.css'

const route = useRoute()
const { text } = useTicketText()
const path = computed(() => route.path.replace(/\/$/, ''))
const admin = computed(() => path.value.startsWith('/admin/'))
const base = computed(() => admin.value ? '/admin/tickets' : '/tickets')
const id = computed(() => {
  const value = route.params.id
  return typeof value === 'string' && /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value))
    ? Number(value) : null
})
</script>

<template>
  <AppLayout>
    <div class="tickets">
      <KeepAlive :key="base">
        <TicketList v-if="path === base" :admin="admin" :base="base" />
      </KeepAlive>
      <template v-if="path !== base">
        <div class="mb-4 flex items-center gap-2 text-[13px] text-muted">
          <RouterLink :to="base" class="inline-flex items-center gap-2 hover:text-highlighted">
            <Icon name="arrowLeft" size="sm" aria-hidden="true" />
            {{ admin ? text.inbox : text.mine }}
          </RouterLink>
          <span v-if="id" class="font-mono">/ #{{ id }}</span>
        </div>
        <TicketNew v-if="path === '/tickets/new'" />
        <TicketThread v-else-if="id" :key="base + id" :admin="admin" :id="id" />
        <p v-else role="alert">{{ text.invalid }}</p>
      </template>
    </div>
  </AppLayout>
</template>
