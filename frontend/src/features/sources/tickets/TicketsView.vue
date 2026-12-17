<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import type { Ticket } from '@/api/tickets'
import EmptyState from '@/components/common/EmptyState.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { useSupportModes } from '@/features/sources/console/supportModes'
import TicketList from './TicketList.vue'
import TicketThread from './TicketThread.vue'
import { useTicketText } from './ticketText'
import { provideSupportAccess } from '../console/useSupportAccess'
import './tickets.css'

const route = useRoute()
const router = useRouter()
const { text } = useTicketText()
const { ticketMode } = useSupportModes()
const path = computed(() => route.path.replace(/\/$/, ''))
const admin = computed(() => path.value.startsWith('/admin/'))
const mode = provideSupportAccess('TICKET', ticketMode, admin)
const disabled = computed(() => mode.value === 'disabled')
const base = computed(() => admin.value ? '/admin/tickets' : '/tickets')
const newLink = computed(() => path.value === '/tickets/new')
const onList = computed(() => path.value === base.value || newLink.value)
const preview = shallowRef<Ticket>()
watch([base, disabled], () => { preview.value = undefined })

function closeNew() {
  if (newLink.value) void router.replace({ path: base.value, query: route.query, hash: route.hash })
}

function openCreated(ticket: Ticket) {
  preview.value = ticket
  const target = `/tickets/${ticket.id}`
  if (newLink.value) void router.replace(target)
  else void router.push(target)
}

const id = computed(() => {
  const value = route.params.id
  return typeof value === 'string' && /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value))
    ? Number(value) : null
})
</script>

<template>
  <AppLayout>
    <EmptyState v-if="disabled" :title="text.disabled" />
    <div v-else class="tickets">
      <KeepAlive :key="base">
        <TicketList
          v-if="onList" :admin="admin" :base="base" :new-link="newLink"
          @select="preview = $event" @close-new="closeNew" @created="openCreated"
        />
      </KeepAlive>
      <template v-if="!onList">
        <div class="mb-4 flex items-center gap-2 text-[13px] text-muted">
          <RouterLink :to="base" class="inline-flex items-center gap-2 hover:text-highlighted">
            <Icon name="arrowLeft" size="sm" aria-hidden="true" />
            {{ admin ? text.inbox : text.mine }}
          </RouterLink>
          <span v-if="id" class="font-mono">/ #{{ id }}</span>
        </div>
        <TicketThread v-if="id" :key="base + id" :admin="admin" :id="id" :preview="preview?.id === id ? preview : undefined" />
        <p v-else role="alert">{{ text.invalid }}</p>
      </template>
    </div>
  </AppLayout>
</template>
