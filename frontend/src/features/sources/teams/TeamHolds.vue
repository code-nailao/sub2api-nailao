<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { isStepUpBlocked, isStepUpRequired } from '@/composables/useStepUp'
import { useAuthStore } from '@/stores/auth'
import { holdAPI, type HoldState } from './api'
import { phaseLabel, resolution } from './holds'
import { date, errorKey, money, useTeamText } from './text'
import { useResource } from './state'
import ReadState from './ReadState.vue'
import ActionDialog from './ActionDialog.vue'
import Pager from './Pager.vue'

const props = defineProps<{ teamId: number }>()
const emit = defineEmits<{ reconciled: [] }>()
const auth = useAuthStore()
const api = holdAPI(props.teamId)
const t = useTeamText()
const state = ref<HoldState>('held')
const page = ref(1)
const selected = ref('')
const confirming = ref(false)
const notice = ref<ReturnType<typeof errorKey> | 'reviewBlocked' | 'reviewUnknown'>()
const records = useResource(() => api.list(state.value, page.value))
const detail = useResource(async () => {
  const id = selected.value
  const item = await api.detail(id)
  if (item.id !== id || item.team_id !== props.teamId) throw { status: 403 }
  return item
})
const hint = computed(() => detail.value && resolution(detail.value))
onMounted(records.load)

function select(id: string) {
  selected.value = id
  notice.value = undefined
  confirming.value = false
  if (id) void detail.load()
}

function list(target: number) {
  select('')
  page.value = target
  void records.load()
}

async function reconcile() {
  const item = detail.value
  if (!item || item.id !== selected.value || !auth.isAdmin || !resolution(item)) throw {status: 403}
  notice.value = undefined
  try {
    await api.reconcile(item.id)
  } catch (e) {
    if (isStepUpRequired(e) || isStepUpBlocked(e)) throw e
    const status = (e as {status?: number})?.status
    notice.value = status === 409 ? 'reviewBlocked' : !status || status >= 500 ? 'reviewUnknown' : errorKey(e)
  }
  // Always reread the original evidence. A timeout must never replay the POST.
  await Promise.all([detail.load(), records.load()])
  if (detail.value && detail.value.state !== 'held') notice.value = undefined
  if (detail.error) notice.value = 'reviewUnknown'
  emit('reconciled')
}
</script>

<template>
  <div class="team-page">
    <section v-if="selected" class="team-panel space-y-4">
      <div class="team-row">
        <button class="btn btn-secondary btn-sm" @click="select('')">← {{ t.back }}</button>
        <button class="btn btn-secondary btn-sm" :disabled="detail.loading" @click="select(selected)">{{ t.refresh }}</button>
      </div>
      <p v-if="notice" class="text-warning" role="alert">{{ t[notice] }}</p>
      <ReadState :source="detail">
        <template v-if="detail.value">
          <div class="team-row">
            <h3 role="status">{{ t[detail.value.state] }} · {{ money(detail.value.amount) }}</h3>
            <button v-if="hint && !notice" class="btn btn-primary" @click="confirming = true">{{ t.reconcile }}</button>
          </div>
          <p v-if="!hint && !notice && detail.value.state === 'held'" class="text-warning">{{ t.reviewBlocked }}</p>
          <dl class="grid gap-3 sm:grid-cols-2">
            <div><dt class="team-muted">{{ t.holdId }}</dt><dd>{{ detail.value.id }}</dd></div>
            <div><dt class="team-muted">{{ t.phase }}</dt><dd>{{ phaseLabel(detail.value.phase, t) }}</dd></div>
            <div><dt class="team-muted">{{ t.request }}</dt><dd>{{ detail.value.request_id }}</dd></div>
            <div><dt class="team-muted">{{ t.upstream }}</dt><dd>{{ detail.value.upstream_ref || '—' }}</dd></div>
            <div><dt class="team-muted">{{ t.member }} / {{ t.keyId }}</dt><dd>#{{ detail.value.user_id }} / #{{ detail.value.api_key_id }}</dd></div>
            <div><dt class="team-muted">{{ t.reason }}</dt><dd>{{ detail.value.reason || '—' }}</dd></div>
          </dl>
          <h3>{{ t.audit }}</h3>
          <ol class="team-stack">
            <li v-for="(event, index) in detail.value.events" :key="index" class="team-row">
              <span>{{ phaseLabel(event.phase, t) }} · {{ event.reason || '—' }}</span>
              <span class="team-muted">{{ event.actor_user_id ? '#' + event.actor_user_id : t.systemActor }} · {{ date(event.created_at) }}</span>
            </li>
          </ol>
          <p v-if="!detail.value.events?.length" class="team-muted">{{ t.empty }}</p>
        </template>
      </ReadState>
    </section>
    <section v-else class="team-panel space-y-3">
      <div class="team-row">
        <select v-model="state" class="input max-w-48!" :aria-label="t.status" @change="list(1)">
          <option v-for="value in (['held', 'settled', 'released'] as const)" :key="value" :value="value">{{ t[value] }}</option>
        </select>
        <button class="btn btn-secondary" :disabled="records.loading" @click="list(page)">{{ t.refresh }}</button>
      </div>
      <ReadState :source="records">
        <div v-if="records.value" class="team-stack">
          <div v-for="row in records.value.items" :key="row.id" class="team-row">
            <div>
              <strong>{{ money(row.amount) }}</strong> · {{ phaseLabel(row.phase, t) }}
              <p class="team-muted">{{ t.request }} · {{ row.request_id }}</p>
              <p class="team-muted">{{ t.member }} #{{ row.user_id }} · {{ date(row.updated_at) }}</p>
            </div>
            <button class="btn btn-secondary btn-sm" @click="select(row.id)">{{ t.detail }}</button>
          </div>
          <p v-if="!records.value.items.length" class="py-6 text-center text-muted">{{ t.empty }}</p>
          <Pager :page="page" :pages="records.value.pages" :total="records.value.total" @change="list" />
        </div>
      </ReadState>
    </section>
    <ActionDialog v-if="confirming" :title="t.reconcile" :submit="reconcile" :disabled="!hint" @close="confirming = false" @done="confirming = false">
      <p v-if="hint">{{ t[hint] }}</p>
      <strong>{{ t.holdId }} · {{ selected }}</strong>
      <p>{{ money(detail.value?.amount) }}</p>
    </ActionDialog>
  </div>
</template>
