import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { getAll as getAdminGroups } from '@/api/admin/groups'
import { getModelsByPlatform } from '@/composables/useModelWhitelist'
import { sortGroupsByAdminOrder } from '@/utils/recommendedGroups'
import {
  defaultProbeMinutes, qualityAPI, type ProbeBank, type ProbeBatchInput, type ProbeDefaults, type ProbeExistingAction
} from './api'
import { maxProbeBanks } from './useProbeAccount'
import { changesInterval, previewProbeBatches, sameGroupScope, type ProbeReview } from './probeBatches'

export const probePolicyModes = ['interval', 'replace', 'schedule', 'guard'] as const
export const probePolicyTabs = ['defaults', 'groups', 'all'] as const
export type ProbePolicyGroup = { id: number; name: string }
const preferredModel = 'gpt-6.3-astra'
const nonText = /(^|[._:/-])(images?|imagine|dall-?e|audio|speech|tts|stt|whisper|transcribe|realtime|voice|video|sora|veo|seedance|embeddings?|moderation|search|tools?)([._:/-]|$)/i
const textModels = getModelsByPlatform('openai').filter(name => !nonText.test(name))

type Notice = 'saved' | 'applied' | 'saveFailed' | 'previewFailed' | 'applyUnknown' | 'previewExpired' |
  'invalidModel' | 'missingBank' | 'partial' | 'partialUnknown' | 'completed' | 'groupConflict' | 'groupUnknown'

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

function makeBatchDraft(saved?: ProbeDefaults, banks?: ProbeBank[]) {
  return {
    ...makeDraft(saved, banks),
    mode: 'interval' as typeof probePolicyModes[number],
    scheduleEnabled: true,
    guardOnlyEnabled: true,
    // Replacing settings must not implicitly start new billable schedules.
    createFor: { interval: true, replace: false }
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
  const tab = ref<typeof probePolicyTabs[number]>('defaults')
  const scope = computed(() => selected.value ? 'selected' : tab.value)
  const batch = computed(() => scope.value !== 'defaults')
  const grouped = computed(() => scope.value === 'groups')
  const groups = shallowRef<ProbePolicyGroup[]>()
  const loadingGroups = ref(false)
  const groupIds = ref<number[]>([])
  const chosenGroups = computed(() => {
    const wanted = new Set(groupIds.value)
    return groups.value?.filter(group => wanted.has(group.id)) ?? []
  })
  const saved = shallowRef<ProbeDefaults>()
  const banks = shallowRef<ProbeBank[]>()
  const defaultsDraft = ref(makeDraft())
  // Switching from one group to the entire fleet must never carry an
  // explicit replacement, enable or isolation action over to that scope.
  const groupDraft = ref(makeBatchDraft())
  const batchDraft = ref(makeBatchDraft())
  const policy = computed(() => grouped.value ? groupDraft.value : batchDraft.value)
  const draft = computed(() => batch.value ? policy.value : defaultsDraft.value)
  const existingAction = computed<ProbeExistingAction>(() => {
    const { mode, scheduleEnabled, guardOnlyEnabled } = policy.value
    if (mode === 'schedule') return scheduleEnabled ? 'enable' : 'disable'
    if (mode === 'guard') return guardOnlyEnabled ? 'guard_on' : 'guard_off'
    return mode
  })
  const createMissing = computed({
    get: () => {
      const { mode, createFor } = policy.value
      return mode === 'interval' || mode === 'replace' ? createFor[mode] : false
    },
    set: (create: boolean) => {
      const { mode, createFor } = policy.value
      if (mode === 'interval' || mode === 'replace') createFor[mode] = create
    }
  })
  const needsInterval = computed(() => !batch.value || changesInterval(existingAction.value))
  const needsTarget = computed(() => !batch.value || policy.value.mode === 'replace' || createMissing.value)
  const pending = ref<'load' | 'save' | 'preview' | 'apply'>()
  const writing = computed(() => pending.value === 'save' || pending.value === 'apply')
  const notice = ref<Notice>()
  const saveConflict = ref(false)
  const review = shallowRef<ProbeReview>()
  const remaining = shallowRef<{ ids: number[]; processed: number }>()
  const batchNumber = ref(0)
  const completed = ref(0)
  let request = 0
  let groupRequest = 0

  const scopeError = computed(() => {
    if (grouped.value && groupIds.value.length !== chosenGroups.value.length) return 'invalidGroups'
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
  const ready = computed(() => props.open && !pending.value && !scopeError.value &&
    (!grouped.value || (!loadingGroups.value && !!chosenGroups.value.length)) &&
    (!needsInterval.value || (!!saved.value && validMinutes.value)) &&
    (!needsTarget.value || (!modelError.value && !bankError.value)))
  const canSave = computed(() => ready.value && !batch.value && !saveConflict.value)
  const canPreview = computed(() => ready.value && batch.value && !review.value)
  const canApply = computed(() => ready.value && batch.value && !!(review.value?.result.creates || review.value?.result.updates))

  function invalidate() {
    if (pending.value === 'preview' || pending.value === 'apply') {
      request++
      pending.value = undefined
    }
    review.value = undefined
    notice.value = undefined
  }
  // A draft edit, even one immediately reversed, retires any in-flight preview.
  const selectionKey = computed(() => ids.value.join(','))
  watch([draft, groupIds], invalidate, { deep: true, flush: 'sync' })
  watch([scope, selectionKey], ([, key], [, previous]) => {
    if (key !== previous) batchDraft.value = makeBatchDraft(saved.value, banks.value)
    remaining.value = undefined
    invalidate()
  }, { flush: 'sync' })

  function seed(settings: ProbeDefaults) {
    saved.value = settings
    defaultsDraft.value = makeDraft(settings, banks.value)
    batchDraft.value = makeBatchDraft(settings, banks.value)
    groupDraft.value = makeBatchDraft(settings, banks.value)
    saveConflict.value = false
  }

  async function loadGroups() {
    if (!props.open || !grouped.value || loadingGroups.value || writing.value) return
    const id = ++groupRequest
    loadingGroups.value = true
    groupIds.value = []
    groups.value = undefined
    try {
      const list = await getAdminGroups('openai')
      if (id !== groupRequest) return
      const eligible = list.filter(group => group.platform === 'openai' && group.status === 'active' &&
        Number.isSafeInteger(group.id) && group.id > 0 && group.name.trim())
      if (new Set(eligible.map(group => group.id)).size !== eligible.length) return
      groups.value = sortGroupsByAdminOrder(eligible).map(({ id, name }) => ({ id, name }))
    } catch {
      // Keep failed reads distinct from a successfully loaded empty list.
    } finally {
      if (id === groupRequest) loadingGroups.value = false
    }
  }
  watch(grouped, active => { if (active && !groups.value) void loadGroups() })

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
    groupRequest++
    pending.value = undefined
    tab.value = 'defaults'
    groups.value = undefined
    loadingGroups.value = false
    groupIds.value = []
    remaining.value = undefined
    groupDraft.value = makeBatchDraft()
    batchDraft.value = makeBatchDraft()
    invalidate()
    if (props.open) void load()
  }, { immediate: true })
  onScopeDispose(() => { request++; groupRequest++ })

  function fields() {
    const { minutes, bank_ids, model, guard_enabled } = draft.value
    return {
      // Required by the wire format even for actions that retain each plan's interval.
      interval_minutes: needsInterval.value ? Number(minutes) : defaultProbeMinutes,
      bank_ids: needsTarget.value ? [...bank_ids].sort((a, b) => a - b) : [],
      model: needsTarget.value ? model : '',
      guard_enabled: needsTarget.value ? guard_enabled : existingAction.value === 'guard_on'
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
      ...fields(), all_openai: !rest && scope.value === 'all', account_ids: [...(rest?.ids ?? ids.value)],
      ...(grouped.value && { group_ids: chosenGroups.value.map(group => group.id) }),
      create_missing: createMissing.value,
      // Older servers reject unknown JSON fields. Never retry a new action as an interval edit.
      ...(existingAction.value !== 'interval' && { existing_action: existingAction.value })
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
    if (!canApply.value || !review.value) return
    const { input, batches, result } = review.value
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
          if (ack?.change_id !== batch.result.change_id ||
              (result.group_scope && !sameGroupScope(result.group_scope, ack.group_scope))) throw new Error('Unconfirmed probe batch')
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
      if (input.group_ids) {
        // Membership can change between pages. Pin the group filter and
        // require a complete new review, never a retry by stale member IDs.
        completed.value = processed
        notice.value = failure === 'applyUnknown' ? 'groupUnknown' : 'groupConflict'
      } else if (batches.length > 1 || remaining.value) {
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
    selected, ids, tab, batch, grouped, groupIds, groups, loadingGroups, loadGroups, saved, banks, draft, policy, existingAction,
    createMissing, needsTarget, needsInterval, pending, writing, notice, saveConflict,
    review, remaining, batchNumber, completed, scopeError, validMinutes, modelOptions, modelError, bankById, bankError,
    canSave, canPreview, canApply, invalidate, load, save, preview, apply
  }
}
