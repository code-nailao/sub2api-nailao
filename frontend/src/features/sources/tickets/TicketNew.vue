<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { categories, createTicket, type TicketCategory } from '@/api/tickets'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useTicketText } from './ticketText'

const router = useRouter()
const app = useAppStore()
const { text } = useTicketText()
const category = ref<TicketCategory | ''>('')
const title = ref('')
const body = ref('')
const busy = ref(false)
const valid = computed(() => title.value.trim().length >= 3 && body.value.trim().length >= 8)
let left = false
onBeforeUnmount(() => { left = true })

async function submit() {
  if (busy.value || !category.value || !valid.value) return
  busy.value = true
  try {
    const ticket = await createTicket({ category: category.value, title: title.value.trim(), body: body.value.trim() })
    if (left) return
    app.showSuccess(text.value.createdOk)
    void router.replace(`/tickets/${ticket.id}`)
  } catch {
    busy.value = false
    if (!left) app.showError(text.value.savingFailed)
  }
}
</script>

<template>
  <h1 class="mb-5">{{ text.create }}</h1>
  <form class="card grid max-w-4xl gap-5 p-4 sm:p-6" autocomplete="off" :aria-busy="busy" @submit.prevent="submit">
    <label class="grid gap-2">
      <span>{{ text.category }}</span>
      <select v-model="category" name="category" class="input max-w-xs" :disabled="busy" required>
        <option disabled value="">{{ text.choose }}</option>
        <option v-for="item in categories" :key="item" :value="item">{{ text.categories[item] }}</option>
      </select>
    </label>
    <label class="grid min-w-0 gap-2">
      <span class="flex justify-between">{{ text.title }}<small>{{ title.length }} / 60</small></span>
      <input v-model="title" name="title" class="input" :disabled="busy" :placeholder="text.titleHint" minlength="3" maxlength="60" required />
    </label>
    <label class="grid min-w-0 gap-2">
      <span class="flex justify-between">{{ text.description }}<small>{{ body.length }} / 2000</small></span>
      <textarea v-model="body" name="body" class="input" :disabled="busy" :placeholder="text.bodyHint" rows="8" minlength="8" maxlength="2000" required />
    </label>
    <p class="ticket-notice"><Icon name="shield" size="sm" />{{ text.privacy }}</p>
    <div class="flex justify-end gap-2 border-t border-default pt-4">
      <RouterLink class="btn btn-secondary" to="/tickets">{{ text.cancel }}</RouterLink>
      <button type="submit" class="btn btn-primary" :disabled="busy || !valid || !category">{{ text.submit }}</button>
    </div>
  </form>
</template>
