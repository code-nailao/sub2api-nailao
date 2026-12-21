<script setup lang="ts">
import { ref } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import { ticketsAPI, type TicketAttachment } from '@/api/tickets'
import SupportImagePreview from '../console/SupportImagePreview.vue'

defineProps<{ admin: boolean; ticketId: number; attachments?: TicketAttachment[] }>()

// Thumbnails use the authenticated originals. Only fetch messages near the viewport.
const gallery = ref<HTMLElement>()
const visible = ref(false)
const { stop, isSupported } = useIntersectionObserver(gallery, entries => {
  if (!entries.some(entry => entry.isIntersecting)) return
  visible.value = true
  stop()
}, { rootMargin: '240px' })
</script>

<template>
  <ul v-if="attachments?.length" ref="gallery" class="mt-2 flex flex-wrap gap-2">
    <li
      v-for="(attachment, index) in attachments" :key="`${admin}-${ticketId}-${attachment.id}`"
      class="size-16 rounded-[var(--su-control-radius)] bg-muted sm:size-20"
    >
      <SupportImagePreview
        v-if="visible || !isSupported" :index="index"
        :load="signal => ticketsAPI(admin).image(ticketId, attachment.id, signal)"
      />
    </li>
  </ul>
</template>
