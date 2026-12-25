<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { teamAPI, type Team, type Member } from './api'
import { canEditMember, canManage, useResource } from './state'
import { date, money, useTeamText } from './text'
import ActionDialog from './ActionDialog.vue'
import ReadState from './ReadState.vue'

const props = defineProps<{ team: Team; admin?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const auth = useAuthStore()
const api = teamAPI(props.team.id, props.admin)
const t = useTeamText()
const members = useResource(api.members)
const visible = computed(() => members.value?.filter(member =>
  props.admin || canManage(props.team.my_role) || member.status === 'active'))
onMounted(members.load)
const selected = ref<Member>()
const mode = ref<'edit' | 'remove' | 'reset' | 'pause' | 'resume' | 'ownership'>('edit')
const password = ref('')

function open(member: Member, action: typeof mode.value) {
  mode.value = action
  selected.value = { ...member }
}
function close() {
  selected.value = undefined
  password.value = ''
}
async function submit() {
  const member = selected.value!
  const id = member.user_id
  switch (mode.value) {
    case 'ownership': return api.transfer(id, password.value)
    case 'reset': return api.reset(id)
    case 'remove': return api.remove(id)
    case 'pause': case 'resume': return api.editMember(id, { status: mode.value === 'pause' ? 'suspended' : 'active' })
    case 'edit': {
      const original = members.value?.find(row => row.user_id === id)
      if (!original) throw { status: 404 }
      const changes: Partial<Pick<Member, 'role' | 'quota_limit' | 'quota_period'>> = {}
      if (props.team.my_role === 'owner' && member.role !== original.role) changes.role = member.role
      if (member.quota_limit !== original.quota_limit) changes.quota_limit = member.quota_limit
      if (member.quota_period !== original.quota_period) changes.quota_period = member.quota_period
      if (Object.keys(changes).length) return api.editMember(id, changes)
    }
  }
}
</script>

<template>
  <section class="team-panel team-stack">
    <h3>{{ t.members }}<span v-if="visible"> · {{ visible.length }}</span></h3>
    <ReadState :source="members" :empty="!visible?.length">
      <div v-for="member in visible" :key="member.user_id" class="team-row">
        <div class="space-y-1">
          <div class="team-actions">
            <strong>{{ member.username || '#' + member.user_id }}</strong>
            <span v-if="member.user_id === auth.user?.id" class="team-muted">{{ t.you }}</span>
            <span class="team-badge">{{ t[member.role] }}</span>
            <span v-if="member.status === 'suspended'" class="text-warning">{{ t.suspended }}</span>
          </div>
          <p class="team-muted">#{{ member.user_id }} · {{ date(member.joined_at) }}</p>
          <template v-if="admin || canManage(team.my_role) || auth.user?.id === member.user_id">
            <p v-if="member.email" class="team-muted">{{ member.email }}</p>
            <p v-if="member.quota_period">{{ t.quota }} · {{ money(member.quota_used) }} / {{ member.quota_limit ? money(member.quota_limit) : t.unlimited }} · {{ t[member.quota_period] }}</p>
          </template>
        </div>
        <div v-if="admin ? member.role !== 'owner' : canEditMember(team.my_role, member.role) && member.user_id !== auth.user?.id" class="team-actions">
          <template v-if="!admin">
            <button class="btn btn-secondary btn-sm" @click="open(member, 'edit')">{{ t.edit }}</button>
            <button class="btn btn-secondary btn-sm" @click="open(member, 'reset')">{{ t.reset }}</button>
            <button class="btn btn-secondary btn-sm" @click="open(member, member.status === 'active' ? 'pause' : 'resume')">{{ member.status === 'active' ? t.pause : t.resume }}</button>
            <button v-if="team.my_role === 'owner' && member.status === 'active'" class="btn btn-secondary btn-sm" @click="open(member, 'ownership')">{{ t.ownership }}</button>
          </template>
          <button class="btn btn-secondary btn-sm text-error" @click="open(member, 'remove')">{{ t.remove }}</button>
        </div>
      </div>
    </ReadState>
    <ActionDialog v-if="selected" :title="t[mode] + ' · ' + (selected.username || '#' + selected.user_id)" :submit="submit"
      :danger="!['edit', 'resume'].includes(mode)" @close="close" @done="close(); emit('changed')">
      <template v-if="mode === 'edit'">
        <label v-if="team.my_role === 'owner'">{{ t.role }}
          <select v-model="selected.role" class="input"><option value="member">{{ t.member }}</option><option value="admin">{{ t.admin }}</option></select>
        </label>
        <label>{{ t.quota }}<input v-model.number="selected.quota_limit" class="input" type="number" required min="0" step="0.00000001" /></label>
        <label>{{ t.period }}
          <select v-model="selected.quota_period" class="input">
            <option v-for="period in (['none','daily','weekly','monthly'] as const)" :key="period" :value="period">{{ t[period] }}</option>
          </select>
        </label>
        <p class="team-muted">{{ t.budgetHint }}</p>
        <p v-if="selected.quota_period === 'none'" class="team-muted">{{ t.cumulativeQuotaHint }}</p>
      </template>
      <template v-else-if="mode === 'ownership'">
        <p>{{ t.zeroBalance }} {{ t.irreversible }}</p>
        <p>{{ t.transferHint }}</p>
        <label>{{ t.password }}<input v-model="password" class="input" type="password" required autocomplete="current-password" /></label>
      </template>
      <p v-else-if="mode === 'reset'">{{ t.resetHint }}</p>
      <p v-else-if="mode !== 'resume'">{{ t.disableKeys }}</p>
    </ActionDialog>
  </section>
</template>
