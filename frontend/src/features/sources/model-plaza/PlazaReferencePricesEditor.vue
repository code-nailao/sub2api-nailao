<template>
  <details ref="editor" class="reference-editor min-w-0 border-t border-default pt-4" data-test="reference-price-editor" @toggle="onToggle">
    <summary class="cursor-pointer rounded-[var(--su-control-radius)] py-2 text-sm font-medium text-highlighted">
      {{ t('modelPlaza.referenceEditor.title') }}
    </summary>
    <div class="space-y-4 pt-3" :aria-busy="loading || saving">
      <p class="text-xs leading-5 text-muted">{{ t('modelPlaza.referenceEditor.hint') }}</p>
      <p v-if="loading" role="status" class="text-sm text-muted">{{ t('common.loading') }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="saved && !dirty" role="status" class="text-sm text-emerald-700 dark:text-emerald-400">{{ t('modelPlaza.referenceEditor.saved') }}</p>

      <div v-if="ready" class="reference-list">
        <table v-if="drafts.length" class="w-full text-left text-xs" :aria-label="t('modelPlaza.referenceEditor.title')">
          <thead><tr class="text-muted">
            <th scope="col" class="w-36 py-2 pr-2">{{ t('modelPlaza.referenceEditor.platform') }}</th>
            <th scope="col" class="min-w-44 py-2 pr-2">{{ t('modelPlaza.referenceEditor.model') }}</th>
            <th scope="col" class="w-28 py-2 pr-2">{{ t('modelPlaza.referenceEditor.currency') }}</th>
            <th v-for="key in mainPrices" scope="col" :key="key" class="w-28 py-2 pr-2">{{ t(`modelPlaza.referenceEditor.${key}`) }}</th>
            <th scope="col" class="w-24"><span class="sr-only">{{ t('common.actions') }}</span></th>
          </tr></thead>
          <tbody>
            <template v-for="(draft, index) in drafts" :key="draft.id">
              <tr class="reference-row border-t border-default align-top">
                <td class="py-2 pr-2">
                  <span class="field-name" aria-hidden="true">{{ t('modelPlaza.referenceEditor.platform') }}</span>
                  <Select v-model="draft.platform" :options="platformOptions(draft.platform)" :disabled="saving || loading" :aria-label="rowLabel(index, 'platform')" />
                </td>
                <td class="py-2 pr-2">
                  <label class="sr-only" :for="`reference-model-${draft.id}`">{{ rowLabel(index, 'model') }}</label>
                  <span class="field-name" aria-hidden="true">{{ t('modelPlaza.referenceEditor.model') }}</span>
                  <Input :id="`reference-model-${draft.id}`" v-model="draft.model" :disabled="saving || loading" />
                </td>
                <td class="py-2 pr-2">
                  <span class="field-name" aria-hidden="true">{{ t('modelPlaza.referenceEditor.currency') }}</span>
                  <Select v-model="draft.currency" :options="currencyOptions" :disabled="saving || loading" :aria-label="rowLabel(index, 'currency')" />
                </td>
                <td v-for="key in mainPrices" :key="key" class="py-2 pr-2">
                  <label class="sr-only" :for="`reference-${draft.id}-${key}`">{{ rowLabel(index, key) }}</label>
                  <span class="field-name" aria-hidden="true">{{ t(`modelPlaza.referenceEditor.${key}`) }}</span>
                  <Input :id="`reference-${draft.id}-${key}`" v-model="draft[key]" :disabled="saving || loading" />
                </td>
                <td class="py-2">
                  <div class="flex justify-end gap-1">
                    <button
                      type="button" class="btn btn-ghost btn-sm !px-2"
                      :disabled="saving || loading" :aria-expanded="draft.expanded"
                      :aria-controls="draft.expanded ? `reference-extra-${draft.id}` : undefined"
                      :aria-label="rowLabel(index, 'more')" @click="draft.expanded = !draft.expanded"
                    >{{ t('modelPlaza.referenceEditor.more') }}</button>
                    <button
                      type="button" class="btn btn-ghost btn-sm !px-2 text-red-600 dark:text-red-400"
                      :disabled="saving || loading" :aria-label="rowLabel(index, 'remove')" @click="removeDraft(index)"
                    >×</button>
                  </div>
                </td>
              </tr>
              <tr v-if="draft.expanded" :id="`reference-extra-${draft.id}`"><td colspan="7" class="pb-4">
                <div class="reference-extras grid gap-3">
                  <Input v-for="key in extraPrices" :id="`reference-${draft.id}-${key}`" :key="key" v-model="draft[key]" :label="t(`modelPlaza.referenceEditor.${key}`)" :disabled="saving || loading" />
                  <Input :id="`reference-source-${draft.id}`" v-model="draft.source_url" :label="t('modelPlaza.referenceEditor.source')" :disabled="saving || loading" />
                  <Input :id="`reference-date-${draft.id}`" v-model="draft.verified_at" :label="t('modelPlaza.referenceEditor.date')" :disabled="saving || loading" placeholder="YYYY-MM-DD" />
                  <Input :id="`reference-basis-${draft.id}`" v-model="draft.basis" :label="t('modelPlaza.referenceEditor.basis')" :disabled="saving || loading" />
                </div>
                <label :for="`reference-intervals-${draft.id}`" class="mt-3 block text-xs font-medium text-default">{{ t('modelPlaza.referenceEditor.intervals') }}</label>
                <p :id="`reference-hint-${draft.id}`" class="mb-1 text-xs text-muted">{{ t('modelPlaza.referenceEditor.intervalsHint') }}</p>
                <textarea :id="`reference-intervals-${draft.id}`" v-model="draft.intervalsText" :aria-describedby="`reference-hint-${draft.id}`" class="input min-h-24 font-mono text-xs" :disabled="saving || loading" rows="3" placeholder="[]"></textarea>
              </td></tr>
            </template>
          </tbody>
        </table>
        <p v-else class="py-3 text-sm text-muted">{{ t('modelPlaza.referenceEditor.empty') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <UButton v-if="ready" type="button" color="neutral" variant="outline" size="sm" :disabled="saving || loading || drafts.length >= 1000" data-test="reference-add" @click="addDraft">
          {{ t('modelPlaza.referenceEditor.add') }}
        </UButton>
        <UButton type="button" color="neutral" variant="outline" size="sm" :disabled="saving || loading" data-test="reference-reload" @click="requestReload">
          {{ t('modelPlaza.referenceEditor.reload') }}
        </UButton>
        <UButton v-if="ready" type="button" size="sm" :disabled="saving || loading || conflicted || !dirty" data-test="reference-save" @click="save">
          {{ t(saving ? 'common.saving' : 'modelPlaza.referenceEditor.save') }}
        </UButton>
      </div>
      <div v-if="confirmReload" class="flex flex-wrap items-center gap-2 text-xs text-default">
        <span role="alert">{{ t('modelPlaza.referenceEditor.discardHint') }}</span>
        <UButton type="button" color="neutral" variant="outline" size="sm" data-test="reference-confirm-reload" @click="load">
          {{ t('modelPlaza.referenceEditor.discardReload') }}
        </UButton>
        <UButton type="button" color="neutral" variant="ghost" size="sm" @click="confirmReload = false">{{ t('common.cancel') }}</UButton>
      </div>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { useI18n } from 'vue-i18n'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import { referencePriceDraft, referencePricePayload, ReferencePriceValidationError, referencePricesAPI, type ReferencePriceDraft, type ReferencePriceKey } from './referencePrices'

const { t } = useI18n()
const editor = ref<HTMLDetailsElement | null>(null)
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
function focusDraft(draft?: ReferencePriceDraft) {
  const selector = draft ? `#reference-model-${draft.id}` : '[data-test="reference-add"]'
  void nextTick(() => editor.value?.querySelector<HTMLElement>(selector)?.focus())
}
function addDraft() {
  const draft = referencePriceDraft()
  drafts.value.push(draft)
  focusDraft(draft)
}
function removeDraft(index: number) {
  drafts.value.splice(index, 1)
  focusDraft(drafts.value[index] ?? drafts.value[index - 1])
}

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

<style scoped>
.reference-list { container-type: inline-size; overflow-wrap: anywhere; }
.field-name { display: none; }
.reference-extras { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.reference-editor summary:focus-visible {
  outline: 2px solid var(--color-primary-700);
  outline-offset: 2px;
}
.dark .reference-editor summary:focus-visible { outline-color: var(--color-primary-300); }
@container (max-width: 52rem) {
  table, tbody, tr, td { display: block; }
  thead { display: none; }
  .reference-row, .reference-extras {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(9rem, 100%), 1fr));
    gap: 0.75rem;
  }
  .reference-row { padding-block: 0.75rem; }
  .reference-row td { min-width: 0; padding: 0; }
  .reference-row td:last-child { grid-column: 1 / -1; }
  .field-name { display: block; margin-bottom: 0.375rem; color: var(--console-muted); }
}
@media (max-width: 767px) {
  .reference-editor :deep(button) { min-height: 44px; min-width: 44px; }
}
@media (prefers-reduced-motion: reduce) {
  .reference-editor :deep(button) { transition: none; }
}
</style>
