<script setup lang="ts">
import { reactive } from 'vue'
import { teams, teamAPI, type Team } from './api'
import { useTeamText } from './text'
import ActionDialog from './ActionDialog.vue'

const props = defineProps<{ team?: Team; admin?: boolean }>()
const emit = defineEmits<{ done: [id: number]; close: [] }>()
const t = useTeamText()
const form = reactive({
  name: props.team?.name || '',
  description: props.team?.description || '',
  allow_member_key_creation: props.team?.allow_member_key_creation ?? false,
  daily_limit_usd: props.team?.daily_limit_usd ?? 0,
  monthly_limit_usd: props.team?.monthly_limit_usd ?? 0,
})
const limits = reactive({ max_members: props.team?.max_members, max_api_keys: props.team?.max_api_keys })
let saved: number
async function save() {
  const data = { ...form, ...(props.admin ? limits : {}) }
  if (props.team) {
    const original = props.team
    const changes = Object.fromEntries(Object.entries(data).filter(([field, value]) => original[field as keyof Team] !== value))
    if (Object.keys(changes).length) await teamAPI(original.id, props.admin).update(changes)
    saved = original.id
  } else {
    saved = (await teams.create(form)).id
  }
}
</script>

<template>
  <ActionDialog :title="team ? t.settings : t.create" :submit="save" :confirm="team ? t.save : t.create" :disabled="!form.name.trim()" @close="emit('close')" @done="emit('done', saved)">
    <label>{{ t.name }}<input v-model.trim="form.name" class="input" required maxlength="80" /></label>
    <label>{{ t.description }}<input v-model.trim="form.description" class="input" maxlength="500" /></label>
    <label><input v-model="form.allow_member_key_creation" type="checkbox" />{{ t.allowKeys }}</label>
    <p v-if="team" class="team-muted">{{ t.keySwitch }}</p>
    <div class="grid gap-3 sm:grid-cols-2">
      <label>{{ t.dailyBudget }}<input v-model.number="form.daily_limit_usd" class="input" type="number" min="0" step="0.00000001" required /></label>
      <label>{{ t.monthlyBudget }}<input v-model.number="form.monthly_limit_usd" class="input" type="number" min="0" step="0.00000001" required /></label>
      <template v-if="admin">
        <label>{{ t.maxMembers }}<input v-model.number="limits.max_members" class="input" type="number" min="1" max="10000" required /></label>
        <label>{{ t.maxKeys }}<input v-model.number="limits.max_api_keys" class="input" type="number" min="1" max="10000" required /></label>
      </template>
    </div>
    <p class="team-muted">{{ t.budgetHint }}</p>
  </ActionDialog>
</template>
