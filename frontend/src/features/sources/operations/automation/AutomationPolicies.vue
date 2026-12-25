<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { isStepUpCancelled, type StepUpController } from '@/composables/useStepUp'
import { authTypes, automationAPI, type AutomationConfig } from './api'
import AutomationScopeSelect from './AutomationScopeSelect.vue'
import { useAutomationText } from './messages'
import { useAutomationRead } from './useAutomationRead'

const props = defineProps<{ stepUp: StepUpController }>()
const { label, errorText } = useAutomationText()
const configRead = useAutomationRead<AutomationConfig>()
const optionsRead = useAutomationRead<Awaited<ReturnType<typeof automationAPI.options>>>()
const { loading: loadingConfig, failed: configFailed } = configRead
const { data: options, loading: loadingOptions, failed: optionsFailed } = optionsRead
const editor = ref<AutomationConfig>()
const latest = ref('')
const saving = ref(false)
const message = ref('')
const error = ref('')
const revisionChanged = computed(() => !!editor.value && latest.value !== JSON.stringify(editor.value))
const fields = [
  ['concurrency', 'concurrency', 1, 100], ['priority', 'priority', 1, 10000], ['load_factor', 'loadFactor', 1, 10000],
] as const
const promotionFields = [
  ['successes', 'successes', 1, 500], ['step', 'step', 1, 10], ['maximum', 'maximum', 2, 100], ['cooldown_minutes', 'cooldown', 1, 1440],
] as const
const rankingFields = [
  ['window_minutes', 'window', 5, 180], ['minimum_samples', 'samples', 1, 500], ['effect_weight', 'effect', 0, 100],
  ['rate_weight', 'rate', 0, 100], ['minimum_quota_percent', 'quota', 1, 100], ['maximum_load_percent', 'load', 1, 100],
] as const

function fill(source: AutomationConfig) {
  const draft = JSON.parse(JSON.stringify(source)) as AutomationConfig
  draft.templates = authTypes.map(type => draft.templates.find(item => item.auth_type === type)
    ?? { auth_type: type, enabled: false, concurrency: 3, priority: 50, load_factor: 3 })
  editor.value = draft
  latest.value = JSON.stringify(draft)
}
watch(configRead.data, value => { if (value) fill(value) })

function load() {
  message.value = ''
  error.value = ''
  void configRead.load(automationAPI.config)
  void optionsRead.load(automationAPI.options)
}

async function save() {
  if (!editor.value || !revisionChanged.value || saving.value) return
  const draft = JSON.parse(JSON.stringify(editor.value)) as AutomationConfig
  saving.value = true
  error.value = ''
  message.value = ''
  try {
    fill(await props.stepUp.run(() => automationAPI.saveConfig(draft)))
    message.value = label('saved')
  } catch (err) {
    if (!isStepUpCancelled(err)) error.value = errorText(err, 'writeFailed')
  } finally {
    saving.value = false
  }
}
onMounted(load)
</script>

<template>
  <div class="space-y-4">
    <div v-if="loadingConfig || loadingOptions" role="status" class="card p-5 text-sm text-muted">{{ label('loading') }}</div>
    <div v-if="configFailed || optionsFailed" role="alert" class="card flex items-center justify-between gap-3 p-4 text-sm text-red-600 dark:text-red-400">
      {{ label('readFailed') }} <button type="button" class="btn btn-secondary" @click="load">{{ label('retry') }}</button>
    </div>
    <form v-if="editor && !loadingConfig && !loadingOptions && !configFailed" class="space-y-4" @submit.prevent="save">
      <fieldset :disabled="saving" class="grid min-w-0 gap-4 xl:grid-cols-2">
        <section class="card min-w-0 space-y-3 p-4 sm:p-5 xl:col-span-2">
          <h2 class="font-semibold text-highlighted">{{ label('templates') }}</h2>
          <p class="text-sm text-muted">{{ label('templateHelp') }}</p>
          <div class="overflow-x-auto">
            <table class="w-full min-w-[32rem] text-left text-sm">
              <thead class="bg-elevated text-toned">
                <tr><th scope="col" class="px-3 py-2">{{ label('auth') }}</th><th scope="col" class="px-3 py-2">{{ label('enabled') }}</th>
                  <th v-for="[, text] in fields" :key="text" scope="col" class="px-3 py-2">{{ label(text) }}</th></tr>
              </thead>
              <tbody class="divide-y divide-default">
                <tr v-for="template in editor.templates" :key="template.auth_type">
                  <th scope="row" class="px-3 py-2 font-medium">{{ label(template.auth_type) }}</th>
                  <td class="px-3 py-2"><input v-model="template.enabled" type="checkbox" :aria-label="`${label(template.auth_type)} · ${label('enabled')}`" /></td>
                  <td v-for="[field, text, min, max] in fields" :key="field" class="px-3 py-2">
                    <input v-model.number="template[field]" type="number" :min="min" :max="max" required class="input w-full min-w-16"
                      :aria-label="`${label(template.auth_type)} · ${label(text)}`" />
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
        <section class="card min-w-0 space-y-3 p-4 sm:p-5">
          <h2 class="font-semibold text-highlighted">{{ label('promotion') }}</h2>
          <p class="text-sm text-muted">{{ label('promotionHelp') }}</p>
          <label class="flex items-center gap-2 text-sm"><input v-model="editor.promotion.enabled" type="checkbox" />{{ label('enabled') }} · {{ label('promotion') }}</label>
          <AutomationScopeSelect v-model="editor.promotion.group_ids" :title="label('groups')" :options="options?.groups ?? []" :limit="50" :disabled="saving || optionsFailed" />
          <div class="grid gap-3 sm:grid-cols-2">
            <label v-for="[field, text, min, max] in promotionFields" :key="field" class="space-y-1 text-sm">
              <span>{{ label(text) }}</span><input v-model.number="editor.promotion[field]" class="input" type="number" :min="min" :max="max" required />
            </label>
          </div>
        </section>
        <section class="card min-w-0 space-y-3 p-4 sm:p-5">
          <h2 class="font-semibold text-highlighted">{{ label('ranking') }}</h2>
          <p class="text-sm text-muted">{{ label('rankingHelp') }}</p>
          <label class="flex items-center gap-2 text-sm"><input v-model="editor.ranking.enabled" type="checkbox" />{{ label('enabled') }} · {{ label('ranking') }}</label>
          <label class="flex items-center gap-2 text-sm"><input v-model="editor.ranking.fallback_enabled" type="checkbox" />{{ label('fallback') }}</label>
          <p class="text-sm text-muted">{{ label('fallbackHelp') }}</p>
          <AutomationScopeSelect v-model="editor.ranking.group_ids" :title="label('groups')" :options="options?.groups ?? []" :limit="50" :disabled="saving || optionsFailed" />
          <div class="grid gap-3 sm:grid-cols-2">
            <label v-for="[field, text, min, max] in rankingFields" :key="field" class="space-y-1 text-sm">
              <span>{{ label(text) }}</span><input v-model.number="editor.ranking[field]" class="input" type="number" :min="min" :max="max" required />
            </label>
          </div>
        </section>
        <section class="card min-w-0 space-y-3 p-4 sm:p-5">
          <h2 class="font-semibold text-highlighted">{{ label('admission') }}</h2>
          <p class="text-sm text-muted">{{ label('admissionHelp') }}</p>
          <label class="flex items-center gap-2 text-sm"><input v-model="editor.admission.enabled" type="checkbox" />{{ label('enabled') }} · {{ label('admission') }}</label>
          <AutomationScopeSelect v-model="editor.admission.group_ids" :title="label('groups')" :options="options?.groups ?? []" :limit="50" :disabled="saving || optionsFailed" />
          <AutomationScopeSelect v-model="editor.admission.bank_ids" :title="label('banks')" :options="options?.banks ?? []" :limit="40" :disabled="saving || optionsFailed" />
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="space-y-1 text-sm"><span>{{ label('model') }}</span>
              <input v-model.trim="editor.admission.model" class="input" :required="editor.admission.enabled" maxlength="160" /></label>
            <label class="space-y-1 text-sm"><span>{{ label('age') }}</span>
              <input v-model.number="editor.admission.maximum_age_minutes" class="input" type="number" min="5" max="1440" required /></label>
          </div>
        </section>
        <section class="card min-w-0 space-y-3 p-4 sm:p-5">
          <h2 class="font-semibold text-highlighted">{{ label('timers') }}</h2>
          <p class="text-sm text-muted">{{ label('timerHelp') }}</p>
          <label class="flex items-center gap-2 text-sm"><input v-model="editor.timer_enabled" type="checkbox" />{{ label('enabled') }} · {{ label('timers') }}</label>
        </section>
      </fieldset>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div aria-live="polite">
          <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
          <p v-if="message" role="status" class="text-sm text-green-700 dark:text-green-300">{{ message }}</p>
        </div>
        <button type="submit" class="btn btn-primary" :disabled="saving || !revisionChanged">{{ saving ? label('loading') : label('savePolicies') }}</button>
      </div>
    </form>
  </div>
</template>
