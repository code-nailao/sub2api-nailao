<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { isStepUpRequired } from '@/composables/useStepUp'
import { teamAPI, type Direction, type Team } from './api'
import { useResource } from './state'
import { date, errorKey, money, useTeamText } from './text'
import { noteHash, transferAttempt, transferJournal, uncertain, validReceipt, type PendingTransfer } from './wallet'
import ActionDialog from './ActionDialog.vue'
import ReadState from './ReadState.vue'
import Pager from './Pager.vue'

const props = defineProps<{ team: Team; admin?: boolean }>()
const emit = defineEmits<{ changed: [isCurrent: () => boolean] }>()
const t = useTeamText()
const auth = useAuthStore()
const app = useAppStore()
const api = teamAPI(props.team.id, props.admin)
const page = ref(1)
const ledger = useResource(() => api.ledger(page.value))
const action = ref<Direction>()
const amount = ref<number>()
const note = ref('')
const password = ref('')
const pending = shallowRef<PendingTransfer>()
const checking = ref(false)
const unavailable = ref(false)
const receiptError = ref<ReturnType<typeof errorKey>>()
const account = auth.user?.id
const teamId = props.team.id
const journal = account && !props.admin ? transferJournal(account, props.team.id) : undefined
const mayRetry = computed(() => receiptError.value === 'noReceipt' && !checking.value &&
  (pending.value?.action === 'deposit' || props.team.my_role === 'owner'))
let current: ReturnType<typeof transferAttempt> | undefined
let balanceRequest: AbortController | undefined
let disposed = false
onScopeDispose(() => {
  disposed = true
  balanceRequest?.abort()
})
watch([() => auth.user?.id, () => props.team.id], invalidate, { flush: 'sync' })

function sameAccount() {
  if (disposed || !account || auth.user?.id !== account || props.team.id !== teamId) return false
  try { return JSON.parse(localStorage.getItem('auth_user') || 'null')?.id === account }
  catch { return false }
}

function close() {
  current = undefined
  action.value = amount.value = undefined
  note.value = password.value = ''
}

// Keep the wallet mounted while these reads run. The journal can change in
// another tab before any of the three independently fetched views returns.
function refreshBalances() {
  if (!sameAccount()) return invalidate()
  balanceRequest?.abort()
  balanceRequest = new AbortController()
  const { signal } = balanceRequest
  page.value = 1
  void ledger.load()
  void auth.refreshUser(signal).catch(() => {
    if (!signal.aborted && sameAccount()) app.showError(t.value.failed)
  })
  emit('changed', () => !signal.aborted && sameAccount())
}

function done() {
  if (!sameAccount()) return
  close()
  app.showSuccess(t.value.transferDone)
  void checkReceipt()
}

function invalidate() {
  balanceRequest?.abort()
  close()
  pending.value = undefined
  receiptError.value = undefined
  unavailable.value = true
}

let requested = false
async function checkReceipt() {
  if (!journal || disposed) return
  requested = true
  if (checking.value) return
  checking.value = true
  close()
  try {
    do {
      requested = false
      if (!sameAccount()) return invalidate()
      unavailable.value = false
      receiptError.value = undefined
      const saved = journal.read()
      pending.value = saved
      if (!saved) break

      let error: ReturnType<typeof errorKey> | undefined
      try {
        const receipt = await api.receipt(saved)
        if (!validReceipt(receipt, true)) error = 'failed'
      } catch (e) {
        error = errorKey(e)
      }
      if (!sameAccount()) return invalidate()
      // A 404 is a snapshot taken before a concurrent transfer committed.
      // Discard both successes and errors for an obsolete journal entry.
      if (journal.read()?.ref_id !== saved.ref_id) {
        requested = true
        continue
      }
      if (error) {
        receiptError.value = error
      } else {
        journal.clear(saved.ref_id)
        pending.value = undefined
        app.showSuccess(t.value.transferDone)
      }
    } while (requested)
    refreshBalances()
  } catch {
    invalidate()
  } finally {
    checking.value = false
  }
}

onMounted(() => {
  if (journal) void checkReceipt()
  else void ledger.load()
})
useEventListener(window, 'storage', event => {
  if (!journal) return
  if (event.key === 'auth_user') {
    if (!sameAccount()) invalidate()
    else if (unavailable.value) void checkReceipt()
  } else if (event.key === journal.key || event.key === null) {
    balanceRequest?.abort()
    void checkReceipt()
  }
})

defineExpose({ refresh: checkReceipt })

// A cancelled challenge was definitively rejected before execution. Only
// release a fresh claim, never a pre-existing transfer under investigation.
async function cancel() {
  const challenged = current
  close()
  if (!challenged || pending.value || !journal || !sameAccount()) return
  try {
    await journal.exclusive(async () => {
      if (sameAccount()) journal.clear(challenged.ref_id, true)
    })
  } catch {
    // A peer has acquired this operation. Read its receipt below.
  } finally {
    void checkReceipt()
  }
}

async function move() {
  if (!journal || !sameAccount() || unavailable.value || checking.value) throw { reason: 'TEAM_STORAGE' }
  const saved = pending.value
  if (saved && !mayRetry.value) throw { reason: 'TEAM_TRANSFER_PENDING' }
  // Preserve the exact reference during a TOTP challenge. Never send credentials
  // or begin a fresh transfer as a side effect of looking up an earlier result.
  const challenge = current
  const attempt = challenge ?? transferAttempt(saved?.action || action.value!, saved?.amount ?? amount.value!, note.value, saved?.ref_id)
  const { action: direction, amount: total, ref_id } = attempt
  const hash = await noteHash(ref_id, attempt.note).catch(() => { throw { reason: 'TEAM_STORAGE' } })
  if (saved && hash !== saved.noteHash) throw { reason: 'TEAM_NOTE_MISMATCH' }
  const record = { ref_id, action: direction, amount: total, noteHash: hash }
  current = undefined
  try {
    await journal.exclusive(async () => {
      if (!sameAccount() || action.value !== direction || checking.value) throw { reason: 'TEAM_STORAGE' }
      let claimed: boolean
      try {
        claimed = journal.claim(record, !!saved || !!challenge, !!challenge)
      } catch {
        unavailable.value = true
        close()
        throw { reason: 'TEAM_STORAGE' }
      }
      if (!claimed) throw { reason: 'TEAM_TRANSFER_PENDING' }
      try {
        const result = await api.move(direction, attempt.payload(password.value))
        if (!validReceipt(result)) throw { status: 0 }
      } catch (e) {
        if (!sameAccount()) throw e
        if (isStepUpRequired(e)) current = attempt
        else if (!uncertain(e) && !saved) journal.clear(ref_id, true)
        throw e
      }
      if (!sameAccount()) return
      journal.clear(ref_id)
      pending.value = undefined
    })
  } catch (e) {
    if (uncertain(e) && !current && !unavailable.value) {
      // Includes storage failure, a competing tab and a lost response.
      // Only the receipt endpoint may run automatically.
      await checkReceipt()
    }
    throw e
  } finally {
    if (!current) password.value = ''
  }
}
</script>

<template>
  <div class="team-panel space-y-4">
    <div class="team-row">
      <div>
        <h3>{{ t.ledger }}</h3>
        <p v-if="!admin && !unavailable" class="team-muted mt-1">{{ t.personalBalance }} {{ money(auth.user?.balance) }}
          <span v-if="team.my_role === 'owner'"> · {{ t.withdrawable }} {{ money(team.withdrawable_balance) }}</span>
        </p>
      </div>
      <div v-if="journal && !pending && !unavailable && !checking" class="team-actions">
        <button class="btn btn-primary" @click="action = 'deposit'">{{ t.deposit }}</button>
        <button v-if="team.my_role === 'owner'" class="btn btn-secondary" :disabled="!team.withdrawable_balance || !!team.frozen_balance" @click="action = 'withdraw'">{{ t.withdraw }}</button>
      </div>
    </div>
    <p v-if="checking" role="status">{{ t.checkingReceipt }}</p>
    <div v-else-if="unavailable" role="alert" class="team-row text-error">
      {{ t.storage }} <button class="btn btn-secondary" @click="checkReceipt">{{ t.retry }}</button>
    </div>
    <div v-else-if="pending" class="team-row" role="alert">
      <div>
        <strong>{{ t[pending.action] }} · {{ money(pending.amount) }}</strong>
        <p class="text-warning">{{ t.uncertain }}</p>
        <p v-if="receiptError" class="team-muted">{{ t[receiptError] }}</p>
      </div>
      <div class="team-actions">
        <button class="btn btn-secondary" @click="checkReceipt">{{ t.checkReceipt }}</button>
        <button v-if="mayRetry" class="btn btn-secondary" @click="action = pending.action">{{ t.retryTransfer }}</button>
      </div>
    </div>
    <ReadState v-if="!unavailable" :source="ledger" :empty="!ledger.value?.items.length">
      <div class="team-table">
        <table>
          <thead><tr>
            <th>{{ t.time }}</th><th>{{ t.actor }}</th><th>{{ t.amount }}</th><th>{{ t.after }}</th><th>{{ t.note }}</th>
          </tr></thead>
          <tbody><tr v-for="record in ledger.value?.items" :key="record.id">
            <td>{{ date(record.created_at) }}</td>
            <td>{{ record.actor_username || '#' + record.actor_user_id }}</td>
            <td><span class="team-muted">{{ record.action === 'usage' ? t.consumption : t[record.action] }}</span> {{ money(record.amount) }}</td>
            <td>{{ money(record.team_balance_after) }}</td><td class="max-w-64 whitespace-normal!">{{ record.note || '—' }}</td>
          </tr></tbody>
        </table>
      </div>
      <Pager v-if="ledger.value" :page="page" :pages="ledger.value.pages" :total="ledger.value.total" @change="page = $event; ledger.load()" />
    </ReadState>
    <ActionDialog v-if="action" :title="t[action] + ' · ' + team.name" :submit="move" :confirm="pending ? t.retryTransfer : t[action]" @done="done" @close="cancel">
      <p>{{ action === 'deposit' ? t.depositHint : t.withdrawHint }}</p>
      <template v-if="pending">
        <p class="text-warning" role="alert">{{ t.uncertain }}</p>
        <strong>{{ t[pending.action] }} · {{ money(pending.amount) }}</strong>
        <label v-if="pending.noteHash">{{ t.originalNote }}<input v-model.trim="note" required maxlength="500" class="input" autocomplete="off" /></label>
      </template>
      <template v-else>
        <label>{{ t.amount }}<input v-model.number="amount" type="number" required min="0.00000001" :max="action === 'withdraw' ? team.withdrawable_balance : auth.user?.balance" step="0.00000001" class="input" /></label>
        <label>{{ t.note }}<input v-model.trim="note" maxlength="500" class="input" /></label>
      </template>
      <label>{{ t.password }}<input v-model="password" type="password" autocomplete="current-password" class="input" required /></label>
    </ActionDialog>
  </div>
</template>
