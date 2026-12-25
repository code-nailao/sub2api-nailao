<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import TeamKeyCreate from './TeamKeyCreate.vue'
import { teamAPI, type Team, type TeamKey } from './api'
import { canManage, useResource } from './state'
import { money, useTeamText } from './text'
import ActionDialog from './ActionDialog.vue'
import SecretDialog from './SecretDialog.vue'
import ReadState from './ReadState.vue'
import Pager from './Pager.vue'

const props = defineProps<{ team: Team }>()
const auth = useAuthStore()
const api = computed(() => teamAPI(props.team.id))
const t = useTeamText()
const manager = computed(() => canManage(props.team.my_role))
const mayCreate = computed(() => manager.value || (props.team.my_role === 'member' && props.team.allow_member_key_creation))
const page = ref(1)
const records = useResource(() => api.value.keys(page.value))
const mode = ref<'issue' | 'rotate' | 'edit' | 'enable' | 'disable' | 'deleteKey'>()
const selected = ref<TeamKey>()
const name = ref('')
const quota = ref(0)
const secret = ref('')
const restrictedLimit = computed(() => !manager.value && selected.value?.quota ? selected.value.quota : undefined)

function open(action: typeof mode.value, key?: TeamKey) {
  mode.value = action
  selected.value = key
  name.value = key?.name || ''
  quota.value = key?.quota ?? 0
  secret.value = ''
}

watch([() => props.team.id, () => auth.user?.id], () => {
  open(undefined)
  page.value = 1
  void records.load()
}, { immediate: true })
watch(mayCreate, allowed => {
  if (!allowed && mode.value === 'issue') open(undefined)
})

function created() {
  page.value = 1
  void records.load()
}

async function submit() {
  const key = selected.value!
  if (mode.value === 'rotate') {
    secret.value = (await api.value.rotate(key.id)).key
  } else if (mode.value === 'deleteKey') {
    await api.value.deleteKey(key.id)
    if (page.value > 1 && records.value?.items.length === 1) page.value--
  } else if (mode.value === 'edit') {
    if (name.value !== key.name || quota.value !== key.quota) {
      await api.value.editKey(key.id, {
        name: name.value !== key.name ? name.value : undefined,
        quota: quota.value !== key.quota ? quota.value : undefined,
      })
    }
  } else {
    await api.value.editKey(key.id, { status: mode.value === 'enable' ? 'active' : 'inactive' })
  }
}
</script>

<template>
  <section class="team-panel">
    <div class="team-row mb-2">
      <div><h3>{{ t.keys }}</h3><p v-if="!manager" class="team-muted">{{ t.onlyMine }} · {{ t.allowKeys }} · {{ team.allow_member_key_creation ? t.yes : t.no }}</p></div>
      <button v-if="mayCreate" class="btn btn-primary" @click="open('issue')">{{ t.issue }}</button>
    </div>
    <ReadState :source="records" :empty="!records.value?.items.length">
      <div v-if="records.value" class="team-stack">
        <div v-for="key in records.value.items" :key="key.id" class="team-row">
          <div class="space-y-1">
            <div class="team-actions">
              <strong>{{ key.name }}</strong>
              <span class="team-badge">{{ t[key.status] }}</span>
              <code class="team-muted">{{ key.key_prefix }}…</code>
            </div>
            <p class="team-muted">#{{ key.id }} · {{ key.username || '#' + key.user_id }} · {{ t.group }} #{{ key.group_id }}</p>
            <p>{{ t.quota }} · {{ money(key.quota_used) }} / {{ key.quota ? money(key.quota) : t.unlimited }}</p>
          </div>
          <div v-if="(manager || auth.user?.id === key.user_id) && (key.can_edit || key.can_delete || key.can_rotate)" class="team-actions">
            <template v-if="key.can_edit && key.status !== 'disabled'">
              <button class="btn btn-secondary btn-sm" @click="open('edit', key)">{{ t.edit }}</button>
              <button class="btn btn-secondary btn-sm" @click="open(key.status === 'active' ? 'disable' : 'enable', key)">{{ key.status === 'active' ? t.disable : t.enable }}</button>
            </template>
            <button v-if="key.can_rotate && key.status !== 'disabled'" class="btn btn-secondary btn-sm" @click="open('rotate', key)">{{ t.rotate }}</button>
            <button v-if="key.can_delete" class="btn btn-secondary btn-sm text-error" @click="open('deleteKey', key)">{{ t.deleteKey }}</button>
          </div>
        </div>
        <Pager :page="page" :pages="records.value.pages" :total="records.value.total" @change="page = $event; records.load()" />
      </div>
    </ReadState>

    <TeamKeyCreate v-if="mode === 'issue' && mayCreate" :key="team.id" :team="team"
      @close="mode = undefined" @created="created" />
    <ActionDialog v-else-if="mode && mode !== 'issue'" :title="t[mode]" :submit="submit" :disabled="mode === 'edit' && !name.trim()"
      :danger="mode === 'deleteKey' || mode === 'rotate'" @close="mode = undefined" @done="mode = undefined; records.load()">
      <template v-if="mode === 'edit'">
        <label>{{ t.keyName }}<input v-model.trim="name" class="input" required maxlength="100" /></label>
        <label>{{ t.quota }}<input v-model.number="quota" class="input" type="number" required :min="restrictedLimit ? 0.00000001 : 0" :max="restrictedLimit" step="0.00000001" /></label>
        <p class="team-muted">{{ restrictedLimit ? t.quotaRestriction : t.keyQuota }}</p>
      </template>
      <template v-else>
        <strong>{{ selected?.name }} · #{{ selected?.id }}</strong>
        <p v-if="mode === 'deleteKey'">{{ t.irreversible }}</p>
        <p v-if="mode === 'rotate'">{{ t.rotateHint }}</p>
      </template>
    </ActionDialog>
    <SecretDialog v-if="secret" :title="t.keys" :value="secret" @close="secret = ''" />
  </section>
</template>
