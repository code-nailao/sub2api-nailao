<script setup lang="ts">
import { onMounted, ref } from 'vue'
import Pagination from '@/components/common/Pagination.vue'
import { automationAPI, type AuditRecord, type AutomationPage, type AutomationQuery } from './api'
import { useAutomationText } from './messages'
import { optionalAccountID, useAutomationRead } from './useAutomationRead'

const { label, date } = useAutomationText()
const actions = ['policy_saved', 'plan_saved', 'plan_canceled', 'pause_applied', 'pause_skipped', 'restore_requested',
  'restore_applied', 'restore_skipped', 'admission_held', 'admission_passed', 'admission_blocked', 'promotion_applied']
const columns = ['time', 'action', 'account', 'plan', 'actor', 'revision']
const account = ref('')
const action = ref('')
const invalidFilter = ref(false)
const query = ref<AutomationQuery>({ page: 1, page_size: 20 })
const { data, loading, failed, load } = useAutomationRead<AutomationPage<AuditRecord>>()

async function refresh(page = query.value.page) {
  query.value = { ...query.value, page }
  const params = query.value
  await load(signal => automationAPI.audit(params, signal))
  if (data.value?.page === page && data.value.pages < page && page > 1) await refresh(data.value.pages)
}
function apply() {
  const id = optionalAccountID(account.value)
  invalidFilter.value = id === null
  if (id === null) return
  query.value = { page: 1, page_size: 20, account_id: id, action: action.value || undefined }
  void refresh()
}
onMounted(() => { void refresh() })
</script>

<template>
  <section class="card min-w-0 space-y-3 overflow-hidden">
    <div class="px-4 pt-4 sm:px-5 sm:pt-5">
      <form class="flex flex-wrap items-end gap-2" @submit.prevent="apply">
        <label class="space-y-1 text-sm"><span>{{ label('accountID') }}</span><input v-model="account" class="input w-32" inputmode="numeric" /></label>
        <label class="space-y-1 text-sm"><span>{{ label('action') }}</span><select v-model="action" class="input"><option value="">{{ label('all') }}</option>
          <option v-for="value in actions" :key="value" :value="value">{{ label(value) }}</option></select></label>
        <button type="submit" class="btn btn-secondary">{{ label('filter') }}</button>
        <button type="button" class="btn btn-secondary" :disabled="loading" @click="refresh()">{{ label('refresh') }}</button>
      </form>
      <p v-if="invalidFilter" role="alert" class="mt-2 text-sm text-red-600 dark:text-red-400">{{ label('invalid') }}</p>
    </div>
    <p v-if="loading" role="status" class="px-5 pb-4 text-sm text-muted">{{ label('loading') }}</p>
    <div v-else-if="failed" role="alert" class="flex items-center justify-between gap-2 px-5 pb-4 text-sm text-red-600 dark:text-red-400">{{ label('readFailed') }}
      <button type="button" class="btn btn-secondary" @click="refresh()">{{ label('retry') }}</button></div>
    <p v-else-if="data && !data.items.length" role="status" class="px-5 pb-4 text-sm text-muted">{{ label('empty') }}</p>
    <div v-else-if="data" class="overflow-x-auto">
      <table class="w-full min-w-[40rem] text-left text-sm">
        <thead class="bg-elevated text-toned"><tr><th v-for="column in columns" :key="column" scope="col" class="px-4 py-2">{{ label(column) }}</th></tr></thead>
        <tbody class="divide-y divide-default">
          <tr v-for="event in data.items" :key="event.id">
            <td class="px-4 py-3 tabular-nums">{{ date(event.created_at) }}</td>
            <td class="px-4 py-3">{{ label(event.action) }}
              <p v-if="event.reason" class="text-xs text-muted">{{ label(event.reason) }}</p>
              <p v-if="event.previous_concurrency != null && event.new_concurrency != null" class="text-xs text-muted">{{ label('versions') }} · {{ event.previous_concurrency }} → {{ event.new_concurrency }}</p></td>
            <td class="px-4 py-3">{{ event.account_id ? `#${event.account_id}` : '—' }}</td>
            <td class="px-4 py-3">{{ event.plan_id ? `#${event.plan_id}` : '—' }}</td>
            <td class="px-4 py-3">{{ event.actor_id ? `#${event.actor_id}` : label('system') }}</td>
            <td class="px-4 py-3 tabular-nums">{{ event.policy_revision }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <Pagination v-if="data && data.pages > 1" :total="data.total" :page="query.page" :page-size="query.page_size" :show-page-size-selector="false" :show-jump="false" @update:page="refresh" />
  </section>
</template>
