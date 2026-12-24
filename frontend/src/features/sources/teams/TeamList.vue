<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { teams, type Invitation } from './api'
import { active, canManage, useTeams, useResource } from './state'
import { date, money, useTeamText, errorKey } from './text'
import { invitationCode } from './invite'
import TeamEditor from './TeamEditor.vue'
import ReadState from './ReadState.vue'
import ActionDialog from './ActionDialog.vue'

const props = defineProps<{ invitation: string }>()
const emit = defineEmits<{ consumed: [] }>()
const t = useTeamText()
const router = useRouter()
const directory = useTeams()
const inbox = useResource(teams.invitations)
const creating = ref(false)
const joining = ref(false)
const raw = ref('')
const preview = ref<Invitation>()
const invalid = ref(false)
const checking = ref(false)
const busy = ref(false)
const error = ref<ReturnType<typeof errorKey>>()
let joined = 0

onMounted(inbox.load)
watch(() => props.invitation, value => {
  if (!value) return
  raw.value = value
  joining.value = true
  emit('consumed')
  void inspect()
}, { immediate: true })

async function inspect() {
  if (checking.value) return
  invalid.value = false
  error.value = undefined
  const code = invitationCode(raw.value)
  if (!code) { invalid.value = true; return }
  checking.value = true
  try {
    const result = await teams.preview(code)
    if (!joining.value || code !== invitationCode(raw.value)) return
    if (result.status !== 'pending') invalid.value = true
    else preview.value = result
  } catch (e) {
    if (errorKey(e) === 'failed') {
      error.value = 'failed'
    } else invalid.value = true
  }
  finally { checking.value = false }
}

async function submit() {
  if (!preview.value) return inspect()
  joined = (await teams.join(invitationCode(raw.value))).team_id
}

function close() {
  joining.value = invalid.value = false
  error.value = undefined
  raw.value = ''
  preview.value = undefined
}

async function enter(id: number) {
  if (!id) return
  creating.value = false
  close()
  await directory.refresh(true)
  await router.push('/teams/' + id)
}

async function respond(invite: Invitation, action: 'accept' | 'decline') {
  if (busy.value) return
  busy.value = true
  error.value = undefined
  try {
    const result = await teams.respond(invite.id, action)
    if (action === 'accept') await enter(result.team_id)
    else await inbox.load()
  } catch (e) { error.value = errorKey(e) }
  finally { busy.value = false }
}
</script>

<template>
  <div class="team-row">
    <div class="team-actions">
      <RouterLink class="btn btn-secondary btn-sm" to="/dashboard">← {{ t.personal }}</RouterLink>
      <span class="team-muted">{{ t.joined }} · {{ directory.data.length }}</span>
    </div>
    <div class="team-actions">
      <button class="btn btn-secondary" @click="directory.refresh(); inbox.load()">{{ t.refresh }}</button>
      <button class="btn btn-secondary" @click="joining = true">{{ t.join }}</button>
      <button class="btn btn-primary" @click="creating = true">＋ {{ t.create }}</button>
    </div>
  </div>

  <section v-if="inbox.error || inbox.value?.length" class="team-panel team-stack">
    <h3>{{ t.received }}</h3>
    <p v-if="error && !joining" role="alert" class="text-error">{{ t[error] }}</p>
    <ReadState :source="inbox">
      <div v-for="item in inbox.value" :key="item.id" class="team-row">
        <div>
          <strong>{{ item.team_name }}</strong> · {{ t[item.role] }}
          <p class="team-muted">{{ item.inviter_name }} · {{ t.expires }} {{ date(item.expires_at) }}</p>
        </div>
        <div v-if="item.status === 'pending'" class="team-actions">
          <button class="btn btn-secondary btn-sm" :disabled="busy" @click="respond(item, 'decline')">{{ t.decline }}</button>
          <button class="btn btn-primary btn-sm" :disabled="busy" @click="respond(item, 'accept')">{{ t.accept }}</button>
        </div>
        <span v-else>{{ t[item.status] }}</span>
      </div>
    </ReadState>
  </section>

  <div v-if="directory.data.length" class="team-grid">
    <article v-for="team in directory.data" :key="team.id" class="team-panel flex flex-col gap-4">
      <div class="team-row">
        <h3>{{ team.name }}</h3>
        <div class="team-actions">
          <span v-if="directory.current?.id === team.id" class="text-primary">{{ t.current }}</span>
          <span v-if="team.my_role" class="team-badge">{{ t[team.my_role] }}</span>
        </div>
      </div>
      <p v-if="team.description" class="team-muted">{{ team.description }}</p>
      <dl class="mt-auto grid gap-2">
        <div v-if="active(team) && canManage(team.my_role)" class="team-row"><dt class="team-muted">{{ t.balance }}</dt><dd class="font-semibold tabular-nums">{{ money(team.balance) }}</dd></div>
        <div class="team-row"><dt class="team-muted">{{ t.memberCount }}</dt><dd>{{ team.member_count }} / {{ team.max_members }}</dd></div>
        <div class="team-row"><dt class="team-muted">{{ t.allowKeys }}</dt><dd>{{ team.allow_member_key_creation ? t.yes : t.no }}</dd></div>
      </dl>
      <RouterLink v-if="active(team)" class="btn btn-secondary" :to="'/teams/' + team.id">{{ t.enter }} →</RouterLink>
      <p v-else class="text-center text-warning">{{ team.status === 'disabled' ? t.disabled : t.suspended }}</p>
    </article>
  </div>
  <section v-else class="team-panel space-y-2 py-12 text-center">
    <h3>{{ t.newHere }}</h3><p class="team-muted">{{ t.emptyHint }}</p>
  </section>

  <TeamEditor v-if="creating" @close="creating = false" @done="enter" />
  <ActionDialog v-if="joining" :title="t.join" :submit="submit" :confirm="preview ? t.accept : t.preview" :disabled="!raw.trim() || checking" @close="close" @done="enter(joined)">
    <template v-if="preview">
      <strong>{{ preview.team_name }} · {{ t[preview.role] }}</strong>
      <p>{{ t.inviter }} · {{ preview.inviter_name }}</p>
      <p>{{ t.expires }} · {{ date(preview.expires_at) }}</p>
    </template>
    <label v-else>{{ t.paste }}<input v-model.trim="raw" :disabled="checking" class="input" type="password" autocomplete="off" required /></label>
    <p v-if="invalid" role="alert" class="text-error">{{ t.invalidLink }}</p>
    <p v-else-if="!preview && error" role="alert" class="text-error">{{ t[error] }}</p>
  </ActionDialog>
</template>
