<template>
  <details class="border-t border-gray-100 pt-4 dark:border-dark-700" data-test="reference-price-editor" @toggle="onToggle">
    <summary class="cursor-pointer text-sm font-medium text-gray-700 dark:text-gray-200">
      {{ t('modelPlaza.referenceEditor.title') }}
    </summary>
    <div class="space-y-4 pt-3">
      <p class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t('modelPlaza.referenceEditor.hint') }}</p>
      <p v-if="loading" role="status" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="saved && !dirty" role="status" class="text-sm text-emerald-600">{{ t('modelPlaza.referenceEditor.saved') }}</p>

      <div v-if="ready" class="overflow-x-auto">
        <table class="w-full min-w-[780px] text-left text-xs">
          <thead><tr class="text-gray-500 dark:text-dark-400">
            <th class="w-36 py-2 pr-2">{{ t('modelPlaza.referenceEditor.platform') }}</th>
            <th class="min-w-44 py-2 pr-2">{{ t('modelPlaza.referenceEditor.model') }}</th>
            <th class="w-28 py-2 pr-2">{{ t('modelPlaza.referenceEditor.currency') }}</th>
            <th v-for="key in mainPrices" :key="key" class="w-28 py-2 pr-2">{{ t(`modelPlaza.referenceEditor.${key}`) }}</th>
            <th class="w-24"><span class="sr-only">{{ t('common.actions') }}</span></th>
          </tr></thead>
          <tbody>
            <template v-for="(draft, index) in drafts" :key="draft.id">
              <tr class="border-t border-gray-100 align-top dark:border-dark-700">
                <td class="py-2 pr-2"><Select v-model="draft.platform" :options="platformOptions(draft.platform)" :disabled="saving || loading" :aria-label="rowLabel(index, 'platform')" /></td>
                <td class="py-2 pr-2"><label class="sr-only" :for="`reference-model-${draft.id}`">{{ rowLabel(index, 'model') }}</label><Input :id="`reference-model-${draft.id}`" v-model="draft.model" :disabled="saving || loading" /></td>
                <td class="py-2 pr-2"><Select v-model="draft.currency" :options="currencyOptions" :disabled="saving || loading" :aria-label="rowLabel(index, 'currency')" /></td>
                <td v-for="key in mainPrices" :key="key" class="py-2 pr-2">
                  <label class="sr-only" :for="`reference-${draft.id}-${key}`">{{ rowLabel(index, key) }}</label>
                  <Input :id="`reference-${draft.id}-${key}`" v-model="draft[key]" :disabled="saving || loading" />
                </td>
                <td class="py-2"><div class="flex gap-1">
                  <button type="button" class="btn btn-ghost btn-sm !px-2" :disabled="saving || loading" :aria-expanded="draft.expanded" :aria-label="rowLabel(index, 'more')" @click="draft.expanded = !draft.expanded">{{ t('modelPlaza.referenceEditor.more') }}</button>
                  <button type="button" class="btn btn-ghost btn-sm !px-2 text-red-600" :disabled="saving || loading" :aria-label="rowLabel(index, 'remove')" @click="drafts.splice(index, 1)">×</button>
                </div></td>
              </tr>
              <tr v-if="draft.expanded"><td colspan="7" class="pb-4">
                <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
                  <Input v-for="key in extraPrices" :id="`reference-${draft.id}-${key}`" :key="key" v-model="draft[key]" :label="t(`modelPlaza.referenceEditor.${key}`)" :disabled="saving || loading" />
                  <Input :id="`reference-source-${draft.id}`" v-model="draft.source_url" :label="t('modelPlaza.referenceEditor.source')" :disabled="saving || loading" />
                  <Input :id="`reference-date-${draft.id}`" v-model="draft.verified_at" :label="t('modelPlaza.referenceEditor.date')" :disabled="saving || loading" placeholder="YYYY-MM-DD" />
                  <Input :id="`reference-basis-${draft.id}`" v-model="draft.basis" :label="t('modelPlaza.referenceEditor.basis')" :disabled="saving || loading" />
                </div>
                <label :for="`reference-intervals-${draft.id}`" class="mt-3 block text-xs font-medium text-gray-600 dark:text-dark-300">{{ t('modelPlaza.referenceEditor.intervals') }}</label>
                <p class="mb-1 text-xs text-gray-500">{{ t('modelPlaza.referenceEditor.intervalsHint') }}</p>
                <textarea :id="`reference-intervals-${draft.id}`" v-model="draft.intervalsText" class="input min-h-24 font-mono text-xs" :disabled="saving || loading" rows="3" placeholder="[]"></textarea>
              </td></tr>
            </template>
          </tbody>
        </table>
        <p v-if="drafts.length === 0" class="py-3 text-sm text-gray-500">{{ t('modelPlaza.referenceEditor.empty') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button v-if="ready" type="button" class="btn btn-secondary btn-sm" :disabled="saving || loading || drafts.length >= 1000" data-test="reference-add" @click="drafts.push(referencePriceDraft())">{{ t('modelPlaza.referenceEditor.add') }}</button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="saving || loading" data-test="reference-reload" @click="requestReload">{{ t('modelPlaza.referenceEditor.reload') }}</button>
        <button v-if="ready" type="button" class="btn btn-primary btn-sm" :disabled="saving || loading || conflicted || !dirty" data-test="reference-save" @click="save">{{ t(saving ? 'common.saving' : 'modelPlaza.referenceEditor.save') }}</button>
      </div>
      <div v-if="confirmReload" class="flex flex-wrap items-center gap-2 text-xs text-gray-600 dark:text-dark-300">
        <span>{{ t('modelPlaza.referenceEditor.discardHint') }}</span>
        <button type="button" class="btn btn-secondary btn-sm" data-test="reference-confirm-reload" @click="load">{{ t('modelPlaza.referenceEditor.discardReload') }}</button>
        <button type="button" class="btn btn-ghost btn-sm" @click="confirmReload = false">{{ t('common.cancel') }}</button>
      </div>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import { referencePriceDraft, referencePricePayload, ReferencePriceValidationError, referencePricesAPI, type ReferencePriceDraft, type ReferencePriceKey } from './referencePrices'

const { t } = useI18n()
const drafts = ref<ReferencePriceDraft[]>([])
const revision = ref('')
const ready = ref(false), loading = ref(false), saving = ref(false), conflicted = ref(false)
const attemptedLoad = ref(false)
const saved = ref(false), error = ref(''), confirmReload = ref(false), baseline = ref('')
const snapshot = () => JSON.stringify(drafts.value.map(({ id: _id, expanded: _expanded, ...entry }) => entry))
const dirty = computed(() => ready.value && snapshot() !== baseline.value)
const mainPrices: ReferencePriceKey[] = ['input_price', 'output_price', 'cache_read_price']
const extraPrices: ReferencePriceKey[] = ['cache_write_price', 'cache_write_1h_price', 'cache_write_12h_price', 'image_input_price', 'image_output_price']
const currencyOptions = [{ value: 'CNY', label: 'CNY · ¥' }, { value: 'USD', label: 'USD · $' }]
const knownPlatforms = ['deepseek', 'zhipu', 'kimi', 'minimax', 'openai', 'anthropic', 'gemini', 'antigravity', 'grok', 'opencode_go', 'typesafe', 'command_code', 'cline']
function platformOptions(current: string) {
  return [...new Set([...knownPlatforms, current].filter(Boolean))].map(value => ({ value, label: value }))
}
function rowLabel(index: number, field: string) { return `${index + 1} · ${t(`modelPlaza.referenceEditor.${field}`)}` }
function onToggle(event: Event) {
  if ((event.target as HTMLDetailsElement).open && !attemptedLoad.value && !loading.value) void load()
}
async function load() {
  if (loading.value || saving.value) return
  attemptedLoad.value = true
  loading.value = true
  error.value = ''
  confirmReload.value = false
  try {
    const document = await referencePricesAPI.get()
    drafts.value = document.entries.map(referencePriceDraft)
    revision.value = document.revision
    ready.value = true
    conflicted.value = false
    saved.value = false
    baseline.value = snapshot()
  } catch { error.value = t('modelPlaza.referenceEditor.loadFailed') }
  finally { loading.value = false }
}
function requestReload() {
  if (dirty.value) confirmReload.value = true
  else void load()
}
async function save() {
  if (!ready.value || saving.value || loading.value || conflicted.value || !dirty.value) return
  error.value = ''
  saved.value = false
  let payload
  try { payload = referencePricePayload(drafts.value, revision.value) }
  catch (reason) {
    error.value = reason instanceof ReferencePriceValidationError
      ? t(`modelPlaza.referenceEditor.${reason.code}`, { row: reason.row })
      : t('modelPlaza.referenceEditor.saveFailed')
    return
  }
  saving.value = true
  try {
    const document = await referencePricesAPI.put(payload)
    drafts.value = document.entries.map(referencePriceDraft)
    revision.value = document.revision
    baseline.value = snapshot()
    saved.value = true
  } catch (reason) {
    const failure = reason as { status?: number; response?: { status?: number } }
    conflicted.value = failure.status === 409 || failure.response?.status === 409
    error.value = t(conflicted.value ? 'modelPlaza.referenceEditor.conflict' : 'modelPlaza.referenceEditor.saveFailed')
  } finally { saving.value = false }
}
</script>
