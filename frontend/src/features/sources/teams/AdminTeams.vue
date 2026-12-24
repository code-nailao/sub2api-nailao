<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { teams, type TeamSettings } from './api'
import { useResource, useTeams } from './state'
import { money, useTeamText } from './text'
import ActionDialog from './ActionDialog.vue'
import ReadState from './ReadState.vue'
import Pager from './Pager.vue'

const t = useTeamText()
const auth = useAuthStore()
const directory = useTeams()
const settings = useResource(teams.settings)
const draft = ref<TeamSettings>()
const page = ref(1)
const form = reactive({ search: '', status: '', user_id: undefined as number | undefined })
let filters = { ...form }
const list = useResource(() => teams.search(page.value, filters))
onMounted(settings.load)
onMounted(list.load)

function search() {
  filters = { ...form, user_id: form.user_id || undefined }
  page.value = 1
  void list.load()
}
function updated() {
  draft.value = undefined
  void settings.load()
  void directory.refresh(true)
}
</script>

<template>
  <section class="team-panel">
    <ReadState :source="settings">
      <div v-if="settings.value" class="team-row">
        <div>
          <div class="team-actions"><h3>{{ t.system }}</h3><span class="team-badge">{{ !auth.isSimpleMode && settings.value.enabled ? t.active : t.disabled }}</span></div>
          <p v-if="auth.isSimpleMode" class="team-muted mt-2">{{ t.simpleAdmin }}</p>
          <p class="team-muted mt-2">{{ t.maxTeams }} {{ settings.value.max_owned_teams }} · {{ t.maxMembers }} {{ settings.value.default_max_members }} · {{ t.maxKeys }} {{ settings.value.default_max_api_keys }}</p>
        </div>
        <button v-if="!auth.isSimpleMode" class="btn btn-secondary" @click="draft = {...settings.value}">{{ t.edit }}</button>
      </div>
    </ReadState>
  </section>
  <section class="team-panel">
    <form class="team-filters mb-4" @submit.prevent="search">
      <label>{{ t.search }}<input v-model.trim="form.search" type="search" maxlength="100" class="input" /></label>
      <label>{{ t.status }}<select v-model="form.status" class="input">
        <option value="">{{ t.all }}</option><option value="active">{{ t.active }}</option><option value="disabled">{{ t.disabled }}</option>
      </select></label>
      <label>{{ t.id }}<input v-model.number="form.user_id" class="input" type="number" min="1" /></label>
      <button class="btn btn-primary" :disabled="list.loading">{{ t.filter }}</button>
    </form>
    <ReadState :source="list" :empty="!list.value?.items.length">
      <div class="team-stack">
        <div v-for="team in list.value?.items" :key="team.id" class="team-row">
          <div>
            <div class="team-actions"><strong>{{ team.name }} · #{{ team.id }}</strong><span class="team-badge">{{ t[team.status] }}</span></div>
            <p class="team-muted mt-1">{{ t.owner }} #{{ team.owner_user_id }} · {{ t.memberCount }} {{ team.member_count }}/{{ team.max_members }} · {{ t.balance }} {{ money(team.balance) }}</p>
          </div>
          <RouterLink class="btn btn-secondary btn-sm" :to="'/admin/teams/' + team.id">{{ t.manage }} →</RouterLink>
        </div>
      </div>
      <Pager v-if="list.value" :page="page" :total="list.value.total" :pages="list.value.pages" @change="page = $event; list.load()" />
    </ReadState>
  </section>
  <ActionDialog v-if="draft && !auth.isSimpleMode" :title="t.system" :submit="() => teams.configure(draft!)" :confirm="t.save" @close="draft = undefined" @done="updated">
    <label><input v-model="draft.enabled" type="checkbox" />{{ t.enabled }}</label>
    <label>{{ t.maxTeams }}<input v-model.number="draft.max_owned_teams" class="input" type="number" min="1" max="10000" required /></label>
    <label>{{ t.maxMembers }}<input v-model.number="draft.default_max_members" class="input" type="number" min="1" max="10000" required /></label>
    <label>{{ t.maxKeys }}<input v-model.number="draft.default_max_api_keys" class="input" type="number" min="1" max="10000" required /></label>
  </ActionDialog>
</template>
