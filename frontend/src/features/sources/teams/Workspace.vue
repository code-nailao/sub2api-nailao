<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import MetricGrid from '../console/metrics/MetricGrid.vue'
import MetricCell from '../console/metrics/MetricCell.vue'
import { teamAPI } from './api'
import { active, canManage, useResource, useTeams } from './state'
import { errorKey, money, useTeamText } from './text'
import ReadState from './ReadState.vue'
import TeamEditor from './TeamEditor.vue'
import TeamMembers from './TeamMembers.vue'
import TeamInvites from './TeamInvites.vue'
import TeamKeys from './TeamKeys.vue'
import TeamUsage from './TeamUsage.vue'
import TeamWallet from './TeamWallet.vue'
import TeamHolds from './TeamHolds.vue'
import ActionDialog from './ActionDialog.vue'

const props = defineProps<{ id: number; admin?: boolean }>()
const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const t = useTeamText()
const directory = useTeams()
const api = teamAPI(props.id, props.admin)
async function readDetail() {
  if (!Number.isSafeInteger(props.id) || props.id <= 0) throw { status: 404 }
  const record = await api.detail()
  if (record.id !== props.id || (!props.admin && (!active(record) || !record.my_role))) throw { status: 403 }
  return record
}
const detail = useResource(readDetail)
const wallet = ref<InstanceType<typeof TeamWallet>>()
const team = computed(() => detail.value)
const manager = computed(() => props.admin || canManage(team.value?.my_role))
const owner = computed(() => !props.admin && team.value?.my_role === 'owner')
const list = props.admin ? '/admin/teams' : '/teams'
const tabs = computed(() => (['members', 'invites', 'keys', 'budget', 'wallet', 'holds', 'settings'] as const)
  .filter(tab => {
    if (tab === 'holds') return props.admin && auth.isAdmin
    if (tab === 'invites') return manager.value && !props.admin
    if (tab === 'wallet') return manager.value
    if (tab === 'keys') return !props.admin
    return true
  }))
const tab = computed(() => tabs.value.find(item => item === route.query.tab) || 'members')
const editing = ref(false)
const action = ref<'dissolve' | 'leave' | 'enable' | 'disable'>()
const password = ref('')

async function refresh() {
  await Promise.all([detail.load(), directory.refresh(true)])
  if (!props.admin && team.value) directory.choose(props.id)
}
async function refreshBalance(isCurrent: () => boolean = () => true) {
  const before = detail.value
  try {
    const updated = await readDetail()
    if (isCurrent() && before === detail.value) detail.value = updated
  } catch (error) {
    if (isCurrent() && before === detail.value) {
      detail.error = errorKey(error)
      detail.value = undefined
    }
  }
}
onMounted(async () => {
  await detail.load()
  if (!props.admin && team.value) directory.choose(props.id)
})

function switchTeam(e: Event) {
  const id = Number((e.target as HTMLSelectElement).value)
  if (directory.choices.some(item => item.id === id)) void router.push('/teams/' + id)
}

function clearAction() {
  action.value = undefined
  password.value = ''
}

async function execute() {
  switch (action.value) {
    case 'dissolve': return api.dissolve(password.value)
    case 'leave': return api.leave()
    case 'enable': return api.update({ status: 'active' })
    case 'disable': return api.update({ status: 'disabled' })
  }
}

async function finished() {
  const exit = action.value === 'dissolve' || action.value === 'leave'
  if (action.value === 'dissolve') void auth.refreshUser().catch(() => {})
  clearAction()
  if (exit) {
    await directory.refresh(true)
    await router.replace(list)
  } else await refresh()
}
</script>

<template>
  <div class="team-row">
    <div class="team-actions">
      <RouterLink class="btn btn-secondary btn-sm" :to="list">← {{ t.back }}</RouterLink>
      <RouterLink v-if="!admin" class="btn btn-secondary btn-sm" to="/dashboard">{{ t.personal }}</RouterLink>
    </div>
    <div class="team-actions">
      <select v-if="!admin && directory.choices.length > 1" :value="id" class="input max-w-56! flex-1" :aria-label="t.switch" @change="switchTeam">
        <option v-for="item in directory.choices" :key="item.id" :value="item.id">{{ item.name }}</option>
      </select>
      <button class="btn btn-secondary btn-sm" :disabled="detail.loading" @click="wallet && !admin ? wallet.refresh() : refresh()">{{ t.refresh }}</button>
    </div>
  </div>
  <ReadState :source="detail">
    <template v-if="team">
      <div class="team-row">
        <div>
          <div class="team-actions">
            <h2>{{ team.name }}</h2>
            <span class="team-badge">{{ admin ? t[team.status] : team.my_role && t[team.my_role] }}</span>
          </div>
          <p v-if="team.description" class="team-muted mt-1">{{ team.description }}</p>
        </div>
        <button v-if="admin && !(auth.isSimpleMode && team.status === 'disabled')" class="btn btn-secondary" @click="action = team.status === 'active' ? 'disable' : 'enable'">
          {{ team.status === 'active' ? t.disable : t.enable }}
        </button>
      </div>
      <MetricGrid v-if="manager">
        <MetricCell :label="t.balance" :value="money(team.balance)" tone="accent"><template #detail>{{ t.frozen }} {{ money(team.frozen_balance) }}</template></MetricCell>
        <MetricCell :label="t.memberCount" :value="team.member_count + ' / ' + team.max_members"><template #detail>{{ t.maxKeys }} {{ team.max_api_keys }}</template></MetricCell>
        <MetricCell :label="t.dailyBudget" :value="team.daily_limit_usd ? money(team.daily_limit_usd) : t.unlimited"><template #detail>{{ t.used }} {{ money(team.daily_usage_usd) }}</template></MetricCell>
        <MetricCell :label="t.monthlyBudget" :value="team.monthly_limit_usd ? money(team.monthly_limit_usd) : t.unlimited"><template #detail>{{ t.used }} {{ money(team.monthly_usage_usd) }}</template></MetricCell>
      </MetricGrid>
      <div v-if="!admin" class="team-row text-sm">
        <span>{{ t.mine }} · {{ money(team.my_quota_used) }} / {{ team.my_quota_limit ? money(team.my_quota_limit) : t.unlimited }}
          <span v-if="team.my_quota_period" class="team-muted"> · {{ t[team.my_quota_period] }}</span>
        </span>
        <span class="team-muted">{{ t.keyHint }}</span>
      </div>
      <div class="team-tabs">
        <button v-for="item in tabs" :key="item" :aria-pressed="item === tab" @click="router.replace({query: {tab: item}})">{{ t[item] }}</button>
      </div>
      <TeamMembers v-if="tab === 'members'" :team="team" :admin="admin" @changed="refresh" />
      <TeamInvites v-else-if="tab === 'invites'" :team="team" />
      <TeamKeys v-else-if="tab === 'keys'" :team="team" />
      <TeamUsage v-else-if="tab === 'budget'" :team="team" :admin="admin" />
      <TeamWallet v-else-if="tab === 'wallet'" ref="wallet" :team="team" :admin="admin" @changed="refreshBalance" />
      <TeamHolds v-else-if="tab === 'holds' && admin && auth.isAdmin" :team-id="team.id" @reconciled="refreshBalance" />
      <section v-else-if="tab === 'settings'" class="team-panel space-y-5">
        <div class="team-row">
          <div>
            <h3>{{ t.settings }}</h3>
            <p class="team-muted mt-1">{{ t.allowKeys }} · {{ team.allow_member_key_creation ? t.yes : t.no }}</p>
          </div>
          <button v-if="owner || admin" class="btn btn-secondary" @click="editing = true">{{ t.edit }}</button>
        </div>
        <div class="team-row border-t border-default pt-4">
          <p class="team-muted">{{ owner || admin ? t.dissolveHint : t.disableKeys }}</p>
          <button v-if="owner || admin" class="btn btn-danger" @click="action = 'dissolve'">{{ t.dissolve }}</button>
          <button v-else class="btn btn-danger" @click="action = 'leave'">{{ t.leave }}</button>
        </div>
      </section>
      <TeamEditor v-if="editing" :team="team" :admin="admin" @close="editing = false" @done="editing = false; refresh()" />
      <ActionDialog v-if="action" :title="t[action] + ' · ' + team.name" :submit="execute" :danger="action !== 'enable'" @close="clearAction" @done="finished">
        <p v-if="action !== 'enable'">{{ action === 'dissolve' ? t.dissolveHint : t.disableKeys }}</p>
        <label v-if="action === 'dissolve' && owner">{{ t.password }}<input v-model="password" class="input" type="password" required autocomplete="current-password" /></label>
      </ActionDialog>
    </template>
  </ReadState>
</template>
