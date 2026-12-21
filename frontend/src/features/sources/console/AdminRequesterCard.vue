<script setup lang="ts">
import { ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { getBatchUserCumulativeSpend } from '@/api/admin/dashboard'
import { getById } from '@/api/admin/users'
import Icon from '@/components/icons/Icon.vue'
import { useSourcesAdminList } from '@/views/admin/useSourcesAdminList'
import { formatUserTotal } from '../billing/userTotals'
import { useAdminRequester } from './AdminRequester'
import AdminRequesterEmail from './AdminRequesterEmail.vue'
import './AdminRequester.css'

const props = defineProps<{ userId?: number; title?: string; compact?: boolean }>()
const { auth, id, userLink, text } = useAdminRequester(props)
const person = ref<{ name: string; email: string; recharged?: number }>()
const spent = ref<number>()
const missing = ref(false)

// These are independent administrator reads. Keep contact details available
// while spend is loading without adding either result to the parent record.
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
  <section
    v-if="auth.isAdmin" class="card ticket-requester" :class="{ 'requester-compact': compact }"
    :aria-label="title || text.requester"
  >
    <header class="flex items-center justify-between gap-2">
      <h2>{{ title || text.requester }}</h2>
      <RouterLink
        v-if="userLink && !missing"
        :to="userLink"
        class="requester-link" target="_blank" rel="noopener noreferrer"
        :title="text.openUser"
      >{{ text.manageUser }}<Icon name="externalLink" size="xs" aria-hidden="true" /></RouterLink>
    </header>
    <div class="requester-identity" :aria-busy="loading">
      <span v-if="!compact" class="requester-avatar" aria-hidden="true">
        <Icon name="user" size="md" />
      </span>
      <div class="min-w-0">
        <div class="requester-account flex min-w-0 flex-wrap items-baseline gap-x-2">
          <span v-if="userId === undefined || loading" class="requester-placeholder w-20" aria-hidden="true" />
          <span v-else-if="!id" role="status">{{ text.accountUnavailable }}</span>
          <bdi v-else-if="person" class="requester-username" :title="person.name">{{ person.name || text.noUsername }}</bdi>
          <span v-else role="status">{{ missing ? text.accountUnavailable : text.profileError }}</span>
          <span v-if="id" class="requester-id font-mono select-all">#{{ id }}</span>
        </div>
        <AdminRequesterEmail v-if="person?.email" :key="person.email" :email="person.email" :show-label="compact" />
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
