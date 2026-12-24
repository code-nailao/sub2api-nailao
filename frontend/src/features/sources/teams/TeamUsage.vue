<script setup lang="ts">
import { onMounted, onScopeDispose, reactive, ref } from 'vue'
import MetricGrid from '../console/metrics/MetricGrid.vue'
import MetricCell from '../console/metrics/MetricCell.vue'
import { teamAPI, type Filter, type Team } from './api'
import { useResource, canManage } from './state'
import { date, errorKey, money, useTeamText } from './text'
import { usageCsv } from './usage'
import ReadState from './ReadState.vue'
import Pager from './Pager.vue'

const props = defineProps<{ team: Team; admin?: boolean }>()
const api = teamAPI(props.team.id, props.admin)
const t = useTeamText()
const manager = props.admin || canManage(props.team.my_role)
const form = reactive<Filter>({})
let filters: Filter = {}
const page = ref(1)
const downloading = ref(false)
const exportError = ref<ReturnType<typeof errorKey>>()
let generation = 0
onScopeDispose(() => { generation++ })
const results = useResource(async () => {
  generation++
  exportError.value = undefined
  downloading.value = false
  const [log, summary] = await Promise.all([api.usage(page.value, filters), api.summary(filters)])
  return { log, summary }
})
onMounted(results.load)

function search() {
  page.value = 1
  filters = {
    start_date: form.start_date || undefined, end_date: form.end_date || undefined,
    api_key_id: form.api_key_id || undefined, model: form.model || undefined,
    user_id: manager ? form.user_id || undefined : undefined,
  }
  void results.load()
}
async function download() {
  if (!results.value || downloading.value) return
  const request = generation
  downloading.value = true
  exportError.value = undefined
  try {
    const fresh = await api.usage(page.value, filters)
    if (request !== generation) return
    const file = new Blob(['\ufeff', usageCsv(fresh.items)], { type: 'text/csv;charset=utf-8' })
    const link = document.createElement('a')
    link.href = URL.createObjectURL(file)
    link.download = 'team-usage-' + props.team.id + '-' + page.value + '.csv'
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 1000)
  } catch (e) {
    if (request === generation) exportError.value = errorKey(e)
  } finally {
    if (request === generation) downloading.value = false
  }
}
</script>

<template>
  <section class="team-page">
    <div class="team-panel">
      <form class="team-filters" @submit.prevent="search">
        <label>{{ t.start }}<input v-model="form.start_date" type="date" class="input" :max="form.end_date" /></label>
        <label>{{ t.end }}<input v-model="form.end_date" type="date" class="input" :min="form.start_date" /></label>
        <label v-if="manager">{{ t.id }}<input v-model.number="form.user_id" type="number" min="1" class="input" /></label>
        <label>{{ t.keyId }}<input v-model.number="form.api_key_id" type="number" min="1" class="input" /></label>
        <label>{{ t.model }}<input v-model.trim="form.model" class="input" /></label>
        <button class="btn btn-primary" :disabled="results.loading">{{ t.filter }}</button>
      </form>
      <p class="team-muted mt-2">{{ manager ? '' : t.onlyMine }} {{ t.rangeHint }}</p>
    </div>
    <ReadState :source="results">
      <template v-if="results.value">
        <MetricGrid>
          <MetricCell :label="t.requests" :value="results.value.summary.requests" />
          <MetricCell :label="t.cost" :value="money(results.value.summary.actual_cost)" tone="accent" />
          <MetricCell :label="t.input" :value="results.value.summary.input_tokens" />
          <MetricCell :label="t.output" :value="results.value.summary.output_tokens" />
        </MetricGrid>
        <div v-if="manager && results.value.summary.members?.length" class="team-panel">
          <h3 class="mb-3">{{ t.breakdown }}</h3>
          <div class="team-table">
            <table>
              <thead><tr><th>{{ t.member }}</th><th>{{ t.requests }}</th><th>{{ t.input }}</th><th>{{ t.output }}</th><th>{{ t.cost }}</th></tr></thead>
              <tbody><tr v-for="row in results.value.summary.members" :key="row.user_id">
                <td>{{ row.username }} #{{ row.user_id }}</td><td>{{ row.requests }}</td><td>{{ row.input_tokens }}</td><td>{{ row.output_tokens }}</td><td>{{ money(row.actual_cost) }}</td>
              </tr></tbody>
            </table>
          </div>
        </div>
        <div class="team-panel">
          <div class="team-row mb-3">
            <h3>{{ t.usage }}</h3>
            <button class="btn btn-secondary btn-sm" :disabled="downloading || !results.value.log.items.length" @click="download">{{ t.export }}</button>
          </div>
          <p v-if="exportError" role="alert" class="text-error">{{ t[exportError] }}</p>
          <div v-if="results.value.log.items.length" class="team-table">
            <table>
              <thead><tr><th>{{ t.time }}</th><th>{{ t.member }}</th><th>{{ t.keyId }}</th><th>{{ t.model }}</th><th>{{ t.input }}</th><th>{{ t.output }}</th><th>{{ t.cost }}</th></tr></thead>
              <tbody><tr v-for="row in results.value.log.items" :key="row.id">
                <td>{{ date(row.created_at) }}</td><td>{{ row.username }} #{{ row.user_id }}</td><td>{{ row.api_key_id }}</td><td>{{ row.model }}</td>
                <td>{{ row.input_tokens }}</td><td>{{ row.output_tokens }}</td><td>{{ money(row.actual_cost) }}</td>
              </tr></tbody>
            </table>
          </div>
          <p v-else class="py-6 text-center text-muted">{{ t.empty }}</p>
          <Pager :page="page" :pages="results.value.log.pages" :total="results.value.log.total" @change="page = $event; results.load()" />
        </div>
      </template>
    </ReadState>
  </section>
</template>
