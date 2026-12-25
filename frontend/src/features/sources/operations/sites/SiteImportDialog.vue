<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { StepUpController } from '@/composables/useStepUp'
import { sitesAPI, type SiteImportResult } from './api'
import { useSiteRead, useSiteText, useSiteWrite } from './console'

const props = defineProps<{ stepUp: StepUpController }>()
const emit = defineEmits<{ close: []; applied: [] }>()
const { copy, errorText } = useSiteText()
const { data: previewRows, pending, error, load, clear } = useSiteRead<SiteImportResult[]>()
const { write, busy, failure } = useSiteWrite(props.stepUp)
const input = ref('')
const invalid = ref<'importInvalid' | 'importTooLarge'>()
interface CatalogInput { sites: unknown[] }
const reviewed = shallowRef<CatalogInput>()
const applied = shallowRef<SiteImportResult[]>()
const maxBytes = 192 * 1024
const rows = computed(() => applied.value ?? previewRows.value)
const canApply = computed(() => !busy.value && !pending.value && !applied.value && reviewed.value !== undefined &&
  previewRows.value?.some(row => row.status === 'ready') && previewRows.value?.every(row => ['ready', 'existing'].includes(row.status)))

watch(input, () => {
  clear()
  invalid.value = undefined
  reviewed.value = undefined
  applied.value = undefined
}, { flush: 'sync' })

async function loadFile(event: Event) {
  const field = event.target as HTMLInputElement
  const file = field.files?.[0]
  field.value = ''
  if (!file) return
  invalid.value = undefined
  if (file.size > maxBytes) {
    invalid.value = 'importTooLarge'
    return
  }
  try { input.value = await file.text() }
  catch { invalid.value = 'importInvalid' }
}

async function preview() {
  if (busy.value || pending.value) return
  clear()
  invalid.value = undefined
  reviewed.value = undefined
  applied.value = undefined
  if (new TextEncoder().encode(input.value).length > maxBytes) {
    invalid.value = 'importTooLarge'
    return
  }
  let parsed: CatalogInput
  try {
    const value: unknown = JSON.parse(input.value)
    if (!value || typeof value !== 'object' || !('sites' in value) ||
        !Array.isArray(value.sites) || !value.sites.length) throw new Error('invalid import')
    parsed = value as CatalogInput
  } catch {
    invalid.value = 'importInvalid'
    return
  }
  const result = await load(signal => sitesAPI.previewImport(parsed, signal))
  if (result) reviewed.value = parsed
}

async function apply() {
  const payload = reviewed.value
  const expected = previewRows.value
  if (!canApply.value || !payload || !expected) return
  const result = await write(() => sitesAPI.applyImport(payload, expected))
  if (result) {
    reviewed.value = undefined
    applied.value = result
    emit('applied')
  } else if (failure.value) {
    reviewed.value = undefined
  }
}
</script>

<template>
  <BaseDialog
    :show="true" :title="copy.import" width="wide" :close-on-escape="!busy" :close-button-disabled="busy" @close="emit('close')"
  >
    <form id="site-import-form" class="space-y-3" @submit.prevent="preview">
      <p class="text-sm text-muted">{{ copy.importHelp }}</p>
      <label class="block text-sm font-medium">
        {{ copy.chooseFile }}
        <input type="file" class="mt-1 block text-sm" accept=".json,application/json" :disabled="busy" @change="loadFile" />
      </label>
      <label class="block text-sm font-medium">
        {{ copy.importText }}
        <textarea
          v-model="input" rows="7" class="input mt-1 w-full resize-y font-mono text-sm" :disabled="busy"
          spellcheck="false" placeholder='{"sites":[{"name":"Site name","origin":"https://your-site.example","category":"Category","wallet_ids":[],"account_ids":[]}]}'
        />
      </label>

      <p v-if="invalid || error || failure" role="alert" class="text-sm text-red-700 dark:text-red-300">
        {{ invalid ? copy[invalid] : errorText(error || failure, Boolean(failure)) }}
      </p>
      <p v-if="pending" role="status" class="text-sm text-muted">{{ copy.loading }}</p>
      <p v-if="applied" role="status" class="text-sm font-medium text-green-700 dark:text-green-300">{{ copy.importComplete }}</p>
      <div v-if="rows?.length" class="max-h-64 overflow-auto rounded-md border border-default">
        <table class="w-full text-left text-sm">
          <thead class="sticky top-0 bg-elevated text-toned">
            <tr>
              <th scope="col" class="p-2">{{ copy.importRow }}</th>
              <th scope="col" class="p-2">{{ copy.origin }}</th>
              <th scope="col" class="p-2">{{ copy.result }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-default">
            <tr v-for="row in rows" :key="row.index">
              <td class="p-2 tabular-nums">{{ row.index }}</td>
              <td class="p-2 [overflow-wrap:anywhere]">{{ row.origin ?? '—' }}</td>
              <td class="p-2">{{ copy.importStatus[row.status] }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ copy.cancel }}</button>
      <button type="submit" form="site-import-form" class="btn btn-secondary" :disabled="!input.trim() || busy || pending">{{ copy.preview }}</button>
      <button type="button" class="btn btn-primary" :disabled="!canApply" @click="apply">{{ busy ? copy.working : copy.applyImport }}</button>
    </template>
  </BaseDialog>
</template>
