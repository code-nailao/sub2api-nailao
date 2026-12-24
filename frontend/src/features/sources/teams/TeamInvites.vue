<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { teamAPI, type Team, type Invitation, type InviteInput } from './api'
import { useResource } from './state'
import { date, useTeamText } from './text'
import ActionDialog from './ActionDialog.vue'
import SecretDialog from './SecretDialog.vue'
import ReadState from './ReadState.vue'

const props = defineProps<{ team: Team }>()
const api = teamAPI(props.team.id)
const t = useTeamText()
const records = useResource(api.invitations)
onMounted(records.load)
const form = ref<InviteInput>()
const target = ref<Invitation>()
const link = ref('')

function open() {
  form.value = { invite_type: 'direct', role: 'member', expires_in_hours: 168, max_uses: 1 }
}
async function invite() {
  const input = form.value!
  const result = await api.invite({
    role: input.role,
    invite_type: input.invite_type,
    expires_in_hours: input.expires_in_hours,
    ...(input.invite_type === 'direct' ? { invitee_email: input.invitee_email } : { max_uses: input.max_uses }),
  })
  if (input.invite_type === 'link') link.value = location.origin + '/teams#invite=' + encodeURIComponent(result.token)
}
</script>

<template>
  <section class="team-panel team-stack">
    <div class="team-row">
      <h3>{{ t.invites }}</h3>
      <button class="btn btn-primary" @click="open">{{ t.invite }}</button>
    </div>
    <ReadState :source="records" :empty="!records.value?.length">
      <div v-for="invitee in records.value" :key="invitee.id" class="team-row">
        <div>
          <strong>{{ invitee.invitee_email || t.link }}</strong> · {{ t[invitee.role] }} · {{ invitee.used_count }}/{{ invitee.max_uses }}
          <p class="team-muted mt-1">{{ t.inviter }} · {{ invitee.inviter_name }} · {{ t.expires }} {{ date(invitee.expires_at) }}</p>
        </div>
        <div class="team-actions">
          <span class="team-badge">{{ t[invitee.status] }}</span>
          <button v-if="invitee.status === 'pending' && (team.my_role === 'owner' || invitee.role === 'member')" class="btn btn-secondary btn-sm" @click="target = invitee">{{ t.revoke }}</button>
        </div>
      </div>
    </ReadState>
    <ActionDialog v-if="form" :title="t.invite" :submit="invite" @close="form = undefined" @done="form = undefined; records.load()">
      <label>{{ t.invite }}
        <select v-model="form.invite_type" class="input"><option value="direct">{{ t.direct }}</option><option value="link">{{ t.link }}</option></select>
      </label>
      <label v-if="form.invite_type === 'direct'">{{ t.email }}<input v-model.trim="form.invitee_email" type="email" class="input" required autocomplete="off" /></label>
      <label v-else>{{ t.accepts }}<input v-model.number="form.max_uses" class="input" type="number" required min="1" max="1000" /></label>
      <label v-if="team.my_role === 'owner'">{{ t.role }}
        <select v-model="form.role" class="input"><option value="member">{{ t.member }}</option><option value="admin">{{ t.admin }}</option></select>
      </label>
      <label>{{ t.hours }}<input v-model.number="form.expires_in_hours" class="input" type="number" required min="1" max="720" /></label>
    </ActionDialog>
    <ActionDialog v-if="target" :title="t.revoke" danger :submit="() => api.revoke(target!.id)" @close="target = undefined" @done="target = undefined; records.load()">
      {{ target.invitee_email || t.link }} · {{ t[target.role] }} · {{ date(target.expires_at) }}
    </ActionDialog>
    <SecretDialog v-if="link" :title="t.link" :value="link" @close="link = ''" />
  </section>
</template>
