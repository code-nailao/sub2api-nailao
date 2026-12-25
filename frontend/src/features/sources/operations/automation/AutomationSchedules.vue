<script setup lang="ts">
import { onMounted, ref, shallowRef } from 'vue'
import { RouterLink } from 'vue-router'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { isStepUpCancelled, type StepUpController } from '@/composables/useStepUp'
import { authTypes, automationAPI, type AutomationAccount, type AutomationPage, type AutomationPlan, type AutomationQuery } from './api'
import AutomationScheduleEditor from './AutomationScheduleEditor.vue'
import { useAutomationText } from './messages'
import { optionalAccountID, useAutomationRead } from './useAutomationRead'

const props = defineProps<{ stepUp: StepUpController }>()
const { label, date, errorText } = useAutomationText()
const pageSize = 10
const states = ['scheduled', 'paused', 'awaiting_probe', 'completed', 'skipped', 'canceled', 'review']
const search = ref('')
const auth = ref('')
const planAccount = ref('')
const kind = ref('')
const state = ref('')
const invalidFilter = ref(false)
const accountQuery = ref<AutomationQuery>({ page: 1, page_size: pageSize })
const planQuery = ref<AutomationQuery>({ page: 1, page_size: pageSize })
const { data: accounts, loading: accountsLoading, failed: accountsFailed, load: loadAccounts } = useAutomationRead<AutomationPage<AutomationAccount>>()
const { data: plans, loading: plansLoading, failed: plansFailed, load: loadPlans } = useAutomationRead<AutomationPage<AutomationPlan>>()
const selected = shallowRef<AutomationAccount>()
const editorBusy = ref(false)
const action = shallowRef<{ item: AutomationPlan; type: 'restore' | 'cancel' }>()
const pending = ref(false)
const error = ref('')
const notice = ref('')

async function accountsPage(page = accountQuery.value.page) {
  accountQuery.value = { ...accountQuery.value, page }
  const query = accountQuery.value
  await loadAccounts(signal => automationAPI.accounts(query, signal))
}
async function plansPage(page = planQuery.value.page) {
  planQuery.value = { ...planQuery.value, page }
  const query = planQuery.value
  await loadPlans(signal => automationAPI.plans(query, signal))
  if (plans.value?.page === page && plans.value.pages < page && page > 1) await plansPage(plans.value.pages)
}
function applyAccountFilters() {
  accountQuery.value = { page: 1, page_size: pageSize, search: search.value.trim() || undefined, auth_type: auth.value || undefined }
  void accountsPage()
}
function applyPlanFilters() {
  const id = optionalAccountID(planAccount.value)
  invalidFilter.value = id === null
  if (id === null) return
  planQuery.value = { page: 1, page_size: pageSize, account_id: id, kind: kind.value || undefined, state: state.value || undefined }
  void plansPage()
}
function begin(item: AutomationPlan, type: 'restore' | 'cancel') {
  notice.value = ''
  error.value = ''
  action.value = { item, type }
}
function close() {
  if (!pending.value) action.value = undefined
}
async function commit() {
  const target = action.value
  if (!target || pending.value) return
  pending.value = true
  error.value = ''
  try {
    await props.stepUp.run(() => automationAPI.update(target.item, target.type))
    notice.value = label(target.type === 'cancel' ? 'planCanceled' : 'restoreQueued')
    action.value = undefined
    await plansPage()
  } catch (err) {
    if (!isStepUpCancelled(err)) error.value = errorText(err, 'writeFailed')
  } finally {
    pending.value = false
  }
}
onMounted(() => { void accountsPage(); void plansPage() })
</script>

<template>
  <div class="space-y-4">
    <div class="grid min-w-0 items-start gap-4 xl:grid-cols-2">
      <section class="card min-w-0 space-y-3 overflow-hidden p-4 sm:p-5">
        <h2 class="font-semibold text-highlighted">{{ label('selectAccount') }}</h2>
        <form class="flex flex-wrap items-end gap-2" @submit.prevent="applyAccountFilters">
          <label class="min-w-32 flex-1 space-y-1 text-sm"><span>{{ label('search') }}</span><input v-model="search" type="search" class="input" maxlength="80" /></label>
          <label class="space-y-1 text-sm"><span>{{ label('auth') }}</span><select v-model="auth" class="input">
            <option value="">{{ label('all') }}</option><option v-for="type in authTypes" :key="type" :value="type">{{ label(type) }}</option>
          </select></label>
          <button type="submit" class="btn btn-secondary">{{ label('filter') }}</button>
        </form>
        <p v-if="accountsLoading" role="status" class="text-sm text-muted">{{ label('loading') }}</p>
        <div v-else-if="accountsFailed" role="alert" class="flex items-center justify-between gap-2 text-sm text-red-600 dark:text-red-400">{{ label('readFailed') }}
          <button type="button" class="btn btn-secondary" @click="accountsPage()">{{ label('retry') }}</button></div>
        <p v-else-if="accounts && !accounts.items.length" role="status" class="text-sm text-muted">{{ label('empty') }}</p>
        <ul v-else-if="accounts" class="divide-y divide-default">
          <li v-for="item in accounts.items" :key="item.id" class="flex items-center justify-between gap-2 py-2 text-sm">
            <div class="min-w-0"><p class="truncate font-medium">{{ item.name }} <span class="text-muted">#{{ item.id }}</span></p>
              <p class="text-xs text-muted">{{ label(item.auth_type) }} · {{ label(item.schedulable ? 'on' : 'off') }}</p></div>
            <button type="button" :aria-pressed="selected?.id === item.id" class="btn btn-secondary shrink-0" :disabled="editorBusy" @click="selected = item">
              {{ label(selected?.id === item.id ? 'selected' : 'pick') }}</button>
          </li>
        </ul>
        <Pagination v-if="accounts && accounts.pages > 1" :total="accounts.total" :page="accountQuery.page" :page-size="pageSize" :show-page-size-selector="false" :show-jump="false" @update:page="accountsPage" />
      </section>
      <AutomationScheduleEditor :account="selected" :step-up="stepUp" @saved="plansPage(1)" @busy="editorBusy = $event" />
    </div>
    <section class="card min-w-0 space-y-3 overflow-hidden">
      <div class="space-y-3 px-4 pt-4 sm:px-5 sm:pt-5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="font-semibold text-highlighted">{{ label('planList') }}</h2>
          <RouterLink to="/admin/accounts" class="text-sm font-medium text-primary-600 hover:underline dark:text-primary-400">{{ label('accountManagement') }}</RouterLink>
        </div>
        <form class="flex flex-wrap items-end gap-2" @submit.prevent="applyPlanFilters">
          <label class="space-y-1 text-sm"><span>{{ label('accountID') }}</span><input v-model="planAccount" class="input w-28" inputmode="numeric" /></label>
          <label class="space-y-1 text-sm"><span>{{ label('kind') }}</span><select v-model="kind" class="input"><option value="">{{ label('all') }}</option><option value="timer">{{ label('timer') }}</option><option value="admission">{{ label('admission') }}</option></select></label>
          <label class="space-y-1 text-sm"><span>{{ label('state') }}</span><select v-model="state" class="input"><option value="">{{ label('all') }}</option><option v-for="value in states" :key="value" :value="value">{{ label(value) }}</option></select></label>
          <button type="submit" class="btn btn-secondary">{{ label('filter') }}</button>
          <button type="button" class="btn btn-secondary" :disabled="plansLoading" @click="plansPage()">{{ label('refresh') }}</button>
        </form>
        <p v-if="invalidFilter" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ label('invalid') }}</p>
        <p v-if="notice" role="status" class="text-sm text-green-700 dark:text-green-300">{{ notice }}</p>
      </div>
      <p v-if="plansLoading" role="status" class="px-5 pb-4 text-sm text-muted">{{ label('loading') }}</p>
      <div v-else-if="plansFailed" role="alert" class="flex items-center justify-between gap-2 px-5 pb-4 text-sm text-red-600 dark:text-red-400">{{ label('readFailed') }}
        <button type="button" class="btn btn-secondary" @click="plansPage()">{{ label('retry') }}</button></div>
      <p v-else-if="plans && !plans.items.length" role="status" class="px-5 pb-4 text-sm text-muted">{{ label('empty') }}</p>
      <div v-else-if="plans" class="overflow-x-auto">
        <table class="w-full min-w-[42rem] text-left text-sm">
          <thead class="bg-elevated text-toned"><tr><th v-for="column in ['plan', 'account', 'state', 'nextExecution', 'actions']" :key="column" scope="col" class="px-4 py-2">{{ label(column) }}</th></tr></thead>
          <tbody class="divide-y divide-default">
            <tr v-for="item in plans.items" :key="item.id">
              <td class="px-4 py-3">{{ label(item.kind) }} <span class="text-xs text-muted">#{{ item.id }}</span>
                <p v-if="item.probe_model" class="text-xs text-muted">{{ item.probe_model }} · {{ item.probe_bank_ids?.map(id => `#${id}`).join(', ') }}</p></td>
              <td class="px-4 py-3">#{{ item.account_id }}<p v-if="item.group_ids.length" class="text-xs text-muted">{{ item.group_ids.map(id => `#${id}`).join(', ') }}</p></td>
              <td class="px-4 py-3">{{ label(item.state) }}<p v-if="item.reason" class="text-xs text-muted">{{ label(item.reason) }}</p></td>
              <td class="px-4 py-3">{{ date(item.execute_at, item.schedule?.time_zone) }} <span v-if="item.execute_at && item.schedule" class="text-xs text-muted">{{ item.schedule.time_zone }}</span></td>
              <td class="px-4 py-3">
                <button v-if="item.kind === 'timer' && item.state === 'scheduled'" type="button" class="btn btn-secondary" @click="begin(item, 'cancel')">{{ label('cancel') }}</button>
                <button v-if="item.kind === 'timer' && item.state === 'paused'" type="button" class="btn btn-secondary" @click="begin(item, 'restore')">{{ label('restore') }}</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination v-if="plans && plans.pages > 1" :total="plans.total" :page="planQuery.page" :page-size="pageSize" :show-page-size-selector="false" :show-jump="false" @update:page="plansPage" />
    </section>
    <BaseDialog :show="!!action" :title="label(action?.type ?? 'cancel')" width="narrow" @close="close">
      <p v-if="action" class="text-sm">{{ label(action.type === 'cancel' ? 'cancelPrompt' : 'restorePrompt') }} <span class="font-medium">#{{ action.item.account_id }}</span></p>
      <p v-if="error" role="alert" class="mt-2 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <template #footer><div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" :disabled="pending" @click="close">{{ label('close') }}</button>
        <button type="button" class="btn btn-primary" :disabled="pending" @click="commit">{{ pending ? label('loading') : label('confirm') }}</button></div></template>
    </BaseDialog>
  </div>
</template>
