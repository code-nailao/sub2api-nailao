<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { getBatchUserCumulativeSpend } from '@/api/admin/dashboard'
import { getById } from '@/api/admin/users'
import Icon from '@/components/icons/Icon.vue'
import { useSourcesAdminList } from '@/views/admin/useSourcesAdminList'
import { formatUserTotal } from '../billing/userTotals'
import TicketEmail from './TicketEmail.vue'
import { useTicketText } from './ticketText'

const props = defineProps<{ userId?: number }>()
const { text } = useTicketText()
const id = computed(() => {
  const value = props.userId
  return value && Number.isSafeInteger(value) && value > 0 ? value : undefined
})
const person = ref<{ name: string; email: string; recharged?: number }>()
const spent = ref<number>()
const missing = ref(false)

// These are independent administrator reads. Keep contact details available
// while spend is loading, and never put either result in the ticket payload.
const { loading, failed, load, cancel } = useSourcesAdminList({
  request: async signal => {
    const userId = id.value
    if (!userId) throw new Error('Requester unavailable')
    const user = await getById(userId, false, signal)
    if (user.id !== userId || user.deleted_at) throw new Error('Requester unavailable')
    return { name: user.username?.trim(), email: user.email?.trim(), recharged: user.total_recharged }
  },
  apply: data => { person.value = data },
  onError: error => { missing.value = (error as { status?: number })?.status === 404 }
})
const { loading: calculating, failed: spendFailed, load: loadSpend, cancel: cancelSpend } = useSourcesAdminList({
  request: async signal => {
    const userId = id.value
    if (!userId) throw new Error('Requester unavailable')
    const summary = await getBatchUserCumulativeSpend([userId], signal)
    const amount = summary.cumulative_actual_cost?.[userId]
    // A legacy closed-day subtotal must not be presented as all-time spend.
    if (!summary.as_of || !Number.isFinite(amount)) throw new Error('Spend unavailable')
    return amount
  },
  apply: amount => { spent.value = amount }
})
watch(id, value => {
  cancel()
  cancelSpend()
  person.value = undefined
  spent.value = undefined
  missing.value = false
  if (value) {
    void load()
    void loadSpend()
  }
}, { immediate: true })
</script>

<template>
  <section class="card ticket-requester" :aria-label="text.requester">
    <header class="flex items-center justify-between gap-2">
      <h2>{{ text.requester }}</h2>
      <RouterLink
        v-if="id && !missing"
        :to="{ path: '/admin/users', query: { user_id: String(id) } }"
        class="requester-link" target="_blank" rel="noopener noreferrer"
        :title="text.openUser"
      >{{ text.manageUser }}<Icon name="externalLink" size="xs" aria-hidden="true" /></RouterLink>
    </header>
    <div class="requester-identity" :aria-busy="loading">
      <span class="requester-avatar" aria-hidden="true">
        <Icon name="user" size="md" />
      </span>
      <div class="min-w-0">
        <div class="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <span v-if="userId === undefined || loading" class="requester-placeholder w-20" aria-hidden="true" />
          <span v-else-if="!id" role="status">{{ text.accountUnavailable }}</span>
          <strong v-else-if="person"><bdi>{{ person.name || text.noUsername }}</bdi></strong>
          <span v-else role="status">{{ missing ? text.accountUnavailable : text.profileError }}</span>
          <small v-if="id" class="font-mono select-all">#{{ id }}</small>
        </div>
        <TicketEmail v-if="person?.email" :email="person.email" />
        <div v-else class="requester-email">
          <span v-if="userId === undefined || loading" class="requester-placeholder w-36" aria-hidden="true" />
          <button v-else-if="failed && !missing" class="requester-link" type="button" @click="load">{{ text.retry }}</button>
          <span v-else>—</span>
        </div>
      </div>
    </div>
    <dl class="requester-totals">
      <div>
        <dt>{{ text.recharged }}</dt>
        <dd>
          <span v-if="userId === undefined || loading" class="requester-placeholder w-16" />
          <template v-else>{{ formatUserTotal(person?.recharged) }}</template>
        </dd>
      </div>
      <div :aria-busy="calculating">
        <dt :title="text.spendRange">{{ text.spent }}</dt>
        <dd>
          <span v-if="userId === undefined || calculating" class="requester-placeholder w-16" />
          <button
            v-else-if="spendFailed && !missing" class="requester-link" type="button"
            :aria-label="text.spendError + ' · ' + text.retry" :title="text.spendError" @click="loadSpend"
          ><Icon name="refresh" size="xs" aria-hidden="true" />{{ text.retry }}</button>
          <template v-else>{{ formatUserTotal(missing ? undefined : spent) }}</template>
        </dd>
      </div>
    </dl>
  </section>
</template>
