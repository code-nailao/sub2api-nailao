import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { getModelsByPlatform } from '@/composables/useModelWhitelist'
import {
  defaultProbeMinutes, qualityAPI, type ProbeBank, type ProbeBatchInput, type ProbeDefaults
} from './api'
import { maxProbeBanks } from './useProbeAccount'
import { previewProbeBatches, type ProbeReview } from './probeBatches'

const preferredModel = 'gpt-6.3-astra'
const nonText = /(^|[._:/-])(images?|imagine|dall-?e|audio|speech|tts|stt|whisper|transcribe|realtime|voice|video|sora|veo|seedance|embeddings?|moderation|search|tools?)([._:/-]|$)/i
const textModels = getModelsByPlatform('openai').filter(name => !nonText.test(name))

type Notice = 'saved' | 'applied' | 'saveFailed' | 'previewFailed' | 'applyUnknown' | 'previewExpired' |
  'invalidModel' | 'missingBank' | 'partial' | 'partialUnknown' | 'completed'

function makeDraft(saved?: ProbeDefaults, banks?: ProbeBank[]) {
  if (!saved?.revision) return {
    minutes: String(defaultProbeMinutes), bank_ids: banks?.slice(0, 1).map(bank => bank.id) ?? [],
    model: preferredModel, guard_enabled: false
  }
  return {
    minutes: String(saved.interval_minutes), bank_ids: [...saved.bank_ids],
    model: saved.model, guard_enabled: saved.guard_enabled
  }
}

function batchFailure(error: unknown, applying: boolean): Notice {
  const failure = error as { status?: number; reason?: string }
  if (failure?.status === 409) return 'previewExpired'
  if (failure?.reason === 'PROBE_MODEL_INVALID') return 'invalidModel'
  if (failure?.reason === 'PROBE_BANK_NOT_FOUND') return 'missingBank'
  return applying ? 'applyUnknown' : 'previewFailed'
}

export function useProbePolicy(props: { open: boolean; accountIds?: number[] }, changed: () => void) {
  // An explicitly empty selection must never fall through to all accounts.
  const selected = computed(() => props.accountIds !== undefined)
  const ids = computed(() => [...new Set(props.accountIds ?? [])])
  const all = ref(false)
  const batch = computed(() => selected.value || all.value)
  const saved = shallowRef<ProbeDefaults>()
  const banks = shallowRef<ProbeBank[]>()
  const defaultsDraft = ref(makeDraft())
  const batchDraft = ref(makeDraft())
  const draft = computed(() => batch.value ? batchDraft.value : defaultsDraft.value)
  const createMissing = ref(true)
  const needsTarget = computed(() => !batch.value || createMissing.value)
  const pending = ref<'load' | 'save' | 'preview' | 'apply'>()
  const writing = computed(() => pending.value === 'save' || pending.value === 'apply')
  const notice = ref<Notice>()
  const saveConflict = ref(false)
  const review = shallowRef<ProbeReview>()
  const remaining = shallowRef<{ ids: number[]; processed: number }>()
  const batchNumber = ref(0)
  const completed = ref(0)
  const confirming = ref(false)
  let request = 0

  const scopeError = computed(() => {
    if (!selected.value) return undefined
    if (!ids.value.length || ids.value.some(id => !Number.isSafeInteger(id) || id <= 0)) return 'emptySelection'
    return undefined
  })
  const validMinutes = computed(() => /^\d+$/.test(draft.value.minutes.trim()) &&
    Number(draft.value.minutes) >= 3 && Number(draft.value.minutes) <= 1440)
  const modelOptions = computed(() => {
    const current = saved.value?.revision && saved.value.model ? saved.value.model : preferredModel
    return [...new Set([current, preferredModel, ...textModels])].map(value => ({ value, label: value }))
  })
  const modelError = computed(() => {
    const name = draft.value.model
    return !/^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,119}$/.test(name) || nonText.test(name) || /:\/|\/\/|\.\./.test(name)
  })
  const bankById = computed(() => new Map(banks.value?.map(bank => [bank.id, bank])))
  const bankError = computed(() => {
    if (!banks.value) return 'banksFailed'
    if (!banks.value.length) return 'noBanks'
    const chosen = draft.value.bank_ids
    if (!chosen.length || chosen.length > maxProbeBanks || chosen.some(id => !bankById.value.has(id))) return 'missingBank'
    return undefined
  })
  const ready = computed(() => props.open && !!saved.value && !pending.value && !scopeError.value && validMinutes.value &&
    (!needsTarget.value || (!modelError.value && !bankError.value)))
  const canSave = computed(() => ready.value && !batch.value && !saveConflict.value)
  const canPreview = computed(() => ready.value && batch.value && !review.value)
  const canConfirm = computed(() => ready.value && batch.value && !!(review.value?.result.creates || review.value?.result.updates))

  function invalidate() {
    if (pending.value === 'preview' || pending.value === 'apply') {
      request++
      pending.value = undefined
    }
    review.value = undefined
    confirming.value = false
    notice.value = undefined
  }
  // A draft edit, even one immediately reversed, retires any in-flight preview.
  const selectionKey = computed(() => ids.value.join(','))
  watch([draft, createMissing], invalidate, { deep: true, flush: 'sync' })
  watch([batch, selectionKey], () => {
    remaining.value = undefined
    invalidate()
  }, { flush: 'sync' })

  function seed(settings: ProbeDefaults) {
    saved.value = settings
    defaultsDraft.value = makeDraft(settings, banks.value)
    batchDraft.value = makeDraft(settings, banks.value)
    saveConflict.value = false
  }

  async function load() {
    if (!props.open || writing.value) return
    invalidate()
    const id = ++request
    pending.value = 'load'
    saved.value = undefined
    banks.value = undefined
    const [settings, list] = await Promise.allSettled([qualityAPI.defaults(), qualityAPI.banks()])
    if (id !== request) return
    if (list.status === 'fulfilled') banks.value = list.value
    if (settings.status === 'fulfilled') seed(settings.value)
    pending.value = undefined
  }

  watch([() => props.open, selected], () => {
    request++
    pending.value = undefined
    all.value = false
    remaining.value = undefined
    createMissing.value = true
    invalidate()
    if (props.open) void load()
  }, { immediate: true })
  onScopeDispose(() => { request++ })

  function fields() {
    const { minutes, bank_ids, model, guard_enabled } = draft.value
    return {
      interval_minutes: Number(minutes),
      bank_ids: needsTarget.value ? [...bank_ids].sort((a, b) => a - b) : [],
      model: needsTarget.value ? model : '',
      guard_enabled: needsTarget.value && guard_enabled
    }
  }

  async function save() {
    if (!canSave.value || !saved.value) return
    const id = ++request
    pending.value = 'save'
    notice.value = undefined
    try {
      const settings = await qualityAPI.saveDefaults({ ...fields(), revision: saved.value.revision })
      if (id !== request) return
      seed(settings)
      notice.value = 'saved'
      changed()
    } catch (error) {
      if (id !== request) return
      if ((error as { status?: number })?.status === 409) saveConflict.value = true
      else notice.value = 'saveFailed'
    } finally {
      if (id === request) pending.value = undefined
    }
  }

  async function preview() {
    if (!canPreview.value) return
    const id = ++request
    pending.value = 'preview'
    notice.value = undefined
    const rest = remaining.value
    const input: ProbeBatchInput = {
      ...fields(), all_openai: !rest && !selected.value, account_ids: [...(rest?.ids ?? ids.value)], create_missing: createMissing.value
    }
    try {
      const snapshot = await previewProbeBatches(input, () => id === request, n => { batchNumber.value = n })
      if (id === request) review.value = snapshot
    } catch (error) {
      if (id === request) notice.value = batchFailure(error, false)
    } finally {
      if (id === request) pending.value = undefined
    }
  }

  async function apply() {
    if (!confirming.value || !canConfirm.value || !review.value) return
    const { batches, result } = review.value
    confirming.value = false
    pending.value = 'apply'
    const id = ++request
    let processed = 0
    let wrote = false
    try {
      for (const [index, batch] of batches.entries()) {
        if (id !== request) return
        batchNumber.value = index + 1
        if (batch.result.creates || batch.result.updates) {
          const ack = await qualityAPI.applyPlans(batch.input, batch.result.change_id)
          if (id !== request) return
          if (ack?.change_id !== batch.result.change_id) throw new Error('Unconfirmed probe batch')
          wrote = true
        }
        processed += batch.result.items.length
      }
      completed.value = (remaining.value?.processed ?? 0) + processed
      notice.value = batches.length > 1 || remaining.value ? 'completed' : 'applied'
      remaining.value = undefined
    } catch (error) {
      if (id !== request) return
      const failure = batchFailure(error, true)
      if (batches.length > 1 || remaining.value) {
        // Never replay a write on a timeout. The next action only reads the
        // unconfirmed IDs and requires new consent for its revised estimate.
        remaining.value = {
          ids: result.items.slice(processed).map(item => item.account_id),
          processed: (remaining.value?.processed ?? 0) + processed
        }
        notice.value = failure === 'applyUnknown' ? 'partialUnknown' : 'partial'
      } else notice.value = failure
    } finally {
      if (id === request) {
        review.value = undefined
        pending.value = undefined
        if (wrote) changed()
      }
    }
  }

  return {
    selected, ids, all, batch, saved, banks, draft, createMissing, needsTarget, pending, writing, notice, saveConflict,
    review, remaining, batchNumber, completed, confirming, scopeError, validMinutes, modelOptions, modelError, bankById, bankError,
    canSave, canPreview, canConfirm, invalidate, load, save, preview, apply
  }
}
