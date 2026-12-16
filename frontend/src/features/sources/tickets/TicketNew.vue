<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { createTicket, type Ticket, type TicketCategory, type TicketQuota } from '@/api/tickets'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useTicketText } from './ticketText'

const props = defineProps<{ show: boolean; quota?: TicketQuota; atLimit: boolean; refreshing: boolean }>()
const emit = defineEmits<{ close: []; created: [ticket: Ticket]; refresh: []; limit: [] }>()
const app = useAppStore()
const { text, categoryOptions, quotaLabel } = useTicketText()
const category = ref<TicketCategory | ''>('')
const title = ref('')
const body = ref('')
const busy = ref(false)
const valid = computed(() => !props.atLimit && !!category.value && title.value.trim().length >= 3 && body.value.trim().length >= 8)
let left = false
onBeforeUnmount(() => { left = true })

watch(() => props.show, show => {
  if (!show) return
  busy.value = false
  category.value = ''
  title.value = ''
  body.value = ''
})

async function submit() {
  if (!props.show || busy.value || !category.value || !valid.value) return
  busy.value = true
  try {
    const ticket = await createTicket({ category: category.value, title: title.value.trim(), body: body.value.trim() })
    if (left || !props.show) return
    app.showSuccess(text.value.createdOk)
    emit('created', ticket)
  } catch (error) {
    busy.value = false
    if (left || !props.show) return
    const failure = error as { status?: number; reason?: string } | null
    if (failure?.status === 409 && failure.reason === 'TICKET_DAILY_LIMIT') {
      app.showWarning(text.value.limitReached)
      emit('limit')
    } else app.showError(text.value.savingFailed)
  }
}
</script>

<template>
  <BaseDialog
    :show="show" :title="text.create" :close-on-escape="!busy" :show-close-button="!busy"
    @close="emit('close')"
  >
    <form id="ticket-new" class="grid gap-4" autocomplete="off" :aria-busy="busy" @submit.prevent="submit">
      <div class="flex min-h-6 items-center justify-between gap-2 text-xs text-muted">
        <div aria-live="polite">
          <span v-if="quota" class="tabular-nums">{{ quotaLabel(quota) }}</span>
          <span v-else>{{ refreshing ? text.loading : text.quotaUnavailable }}</span>
          <span v-if="quota?.limit"> · {{ text.quotaReset }}</span>
          <p v-if="atLimit" class="mt-1 text-default">{{ text.limitReached }}</p>
        </div>
        <button
          class="btn btn-ghost btn-icon shrink-0" type="button" :disabled="busy || refreshing"
          :aria-label="text.refreshQuota" :title="text.refreshQuota" @click="emit('refresh')"
        >
          <Icon name="refresh" size="sm" />
        </button>
      </div>
      <label class="grid min-w-0 gap-2">
        <span class="flex items-center justify-between text-sm font-medium text-highlighted">
          {{ text.title }}
          <small class="text-xs font-normal tabular-nums text-muted">{{ title.length }} / 60</small>
        </span>
        <input
          v-model="title" name="title" class="input min-w-0" :disabled="busy" :placeholder="text.titleHint"
          minlength="3" maxlength="60" required
        />
      </label>
      <div class="grid min-w-0 gap-2">
        <label for="ticket-category" class="text-sm font-medium text-highlighted">{{ text.problemCategory }}</label>
        <Select
          id="ticket-category" v-model="category" class="min-w-0" :aria-label="text.problemCategory"
          :options="categoryOptions" :placeholder="text.choose" :searchable="false" :disabled="busy"
        />
      </div>
      <div class="grid min-w-0 gap-2">
        <label for="ticket-body" class="flex items-center justify-between text-sm font-medium text-highlighted">
          {{ text.description }}
          <small class="text-xs font-normal tabular-nums text-muted">{{ body.length }} / 2000</small>
        </label>
        <textarea
          id="ticket-body" v-model="body" name="body" class="input min-w-0 resize-y leading-6"
          :disabled="busy" :placeholder="text.bodyHint" rows="6" minlength="8" maxlength="2000"
          aria-describedby="ticket-privacy" required
        />
        <p id="ticket-privacy" class="flex items-start gap-1.5 text-xs leading-5 text-muted">
          <Icon name="shield" size="sm" class="mt-0.5 shrink-0" aria-hidden="true" />{{ text.privacy }}
        </p>
      </div>
    </form>
    <template #footer>
      <div class="ticket-new-actions flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ text.cancel }}</button>
        <button type="submit" form="ticket-new" class="btn btn-primary" :disabled="busy || !valid">
          {{ text.submit }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>
