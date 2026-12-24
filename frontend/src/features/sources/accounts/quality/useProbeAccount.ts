import { computed, onScopeDispose, reactive, ref, shallowRef, watch } from 'vue'
import { localTimeout } from './probeDiagnostics'
import { defaultProbeMinutes, qualityAPI, type PlanInput, type ProbeBank, type ProbeDetails, type ProbePlan, type ProbeRun } from './api'

interface AccountProps {
  accountId: number
  schedulable?: boolean
  view: 'run' | 'schedule'
  banks?: ProbeBank[]
  bankDirty: boolean
}

export const maxProbeBanks = 40
type Target = { bank_ids: number[]; model: string }
type PlanDraft = Pick<PlanInput, 'enabled' | 'guard_enabled' | 'revision'> & Target & { minutes: string }

// The draft owns one canonical set. Only the wire format also needs a primary ID.
function sortedIds(ids: number[]) {
  return [...new Set(ids)].sort((a, b) => a - b)
}
function savedIds(plan: ProbePlan) {
  return sortedIds(plan.bank_ids?.length ? plan.bank_ids : [plan.bank_id])
}
function sameIds(a: number[], b: number[]) {
  return a.length === b.length && a.every((id, i) => id === b[i])
}
function poolInput(ids: number[]) {
  return ids.length > 1 ? { bank_id: ids[0], bank_ids: [...ids] } : { bank_id: ids[0] }
}

const preferredModel = 'gpt-6.3-astra'
// Mirror the transport's obvious non-text names for free entry. The server
// still validates the account's model mapping and actual upstream model.
const nonText = /(^|[._:/-])(images?|imagine|dall-?e|audio|speech|tts|stt|whisper|transcribe|realtime|voice|video|sora|veo|seedance|embeddings?|moderation|search|tools?)([._:/-]|$)/i

export function useProbeAccount(props: AccountProps, changed: () => void) {
  // The dialog keys this panel by account. Requests are serial within a panel;
  // retired panels must not notify the list or start a follow-up read.
  let retired = false
  onScopeDispose(() => { retired = true })
  const details = shallowRef<ProbeDetails>()
  const pending = ref<'load' | 'run' | 'save' | 'review'>()
  const loadFailed = ref(false)
  const planUnverified = ref(false)
  const runError = ref<'runFailed' | 'runBlocked' | 'reviewFailed' | 'groupExcluded'>()
  const reviewSent = ref<number>()
  const planMessage = ref<'saved' | 'planFailed' | 'planConflict' | 'invalidTextModel' | 'unavailable' | 'missingBank'>()

  const manual = reactive<Target>({ bank_ids: [], model: '' })
  const draft = reactive<PlanDraft>({
    bank_ids: [], model: '', minutes: String(defaultProbeMinutes), enabled: false, guard_enabled: false, revision: 0
  })
  const initial = ref<PlanDraft>({ ...draft })
  const dirty = computed(() => {
    const saved = initial.value
    return !sameIds(draft.bank_ids, saved.bank_ids) || draft.model !== saved.model || draft.minutes !== saved.minutes ||
      draft.enabled !== saved.enabled || (draft.enabled && draft.guard_enabled !== saved.guard_enabled)
  })
  const target = computed(() => props.view === 'run' ? manual : draft)
  const selectedBankIds = computed(() => target.value.bank_ids)
  const bankById = computed(() => new Map(props.banks?.map(bank => [bank.id, bank])))
  const selectedBanks = computed(() => selectedBankIds.value.map(id => bankById.value.get(id)).filter((b): b is ProbeBank => !!b))
  const missingBank = computed(() => !!props.banks && selectedBanks.value.length !== selectedBankIds.value.length)
  const defaults = computed(() => {
    const config = details.value?.defaults
    return !details.value?.plan && config && config.revision > 0 ? config : undefined
  })
  const models = computed(() => [...new Set(details.value?.models ?? [])])
  const unlistedDefault = computed(() => !!defaults.value?.model && target.value.model === defaults.value.model &&
    !models.value.includes(target.value.model))
  const invalidModel = computed(() => {
    const name = target.value.model
    if (!name) return ''
    if (!/^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,119}$/.test(name)) return 'invalidModel'
    return nonText.test(name) || /:\/|\/\/|\.\./.test(name) ? 'invalidTextModel' : ''
  })
  const validMinutes = computed(() => /^\d+$/.test(draft.minutes.trim()) && +draft.minutes >= 3 && +draft.minutes <= 1440)
  const plan = computed(() => details.value?.plan ?? null)
  const routingStopped = computed(() => props.schedulable === false)
  const planEnabled = computed(() => !!plan.value?.enabled && !routingStopped.value)
  const planBankIds = computed(() => plan.value ? savedIds(plan.value) : [])
  const matchesPlan = (value: Target) => plan.value?.model === value.model && sameIds(planBankIds.value, value.bank_ids)
  const guardApplies = computed(() => planEnabled.value && plan.value?.guard_enabled && !plan.value.paused_reason && matchesPlan(manual))
  const history = computed(() => details.value?.history ?? [])
  const unresolved = computed(() => history.value.find(r => r.status === 'unknown' && !r.reviewed_at))
  const needsReview = computed(() => !!unresolved.value || plan.value?.paused_reason === 'unknown_result')
  const heldIsolation = computed(() => !!plan.value?.isolated && !planEnabled.value && !needsReview.value)
  const releaseGuard = computed(() => {
    const current = plan.value
    if (!current || (!current.guard_enabled && !current.isolated)) return false
    return !draft.enabled || !draft.guard_enabled || (current.isolated && !matchesPlan(draft))
  })
  const inProgress = computed(() => history.value.some(r => r.status === 'running'))
  const planState = computed(() => {
    if (!details.value || planUnverified.value) return
    if (needsReview.value || plan.value?.paused_reason) return 'paused'
    return planEnabled.value ? 'on' : 'off'
  })
  const busy = computed(() => !!pending.value && pending.value !== 'load')
  const ready = computed(() => !!details.value && !pending.value)
  const hasTarget = computed(() => selectedBanks.value.length > 0 && selectedBankIds.value.length <= maxProbeBanks &&
    !missingBank.value && !!target.value.model && !invalidModel.value)
  const canStart = computed(() => !needsReview.value && !inProgress.value && !runError.value && !loadFailed.value)
  const canEnableSchedule = computed(() => !routingStopped.value && canStart.value)
  const canRun = computed(() => props.view === 'run' && ready.value && hasTarget.value && canStart.value)
  function canReview(row: ProbeRun) {
    return props.view === 'run' && ready.value && !loadFailed.value && !runError.value &&
      row.account_id === props.accountId && !row.reviewed_at && reviewSent.value !== row.id &&
      (row.id === unresolved.value?.id || localTimeout(row))
  }
  const canSave = computed(() => props.view === 'schedule' && ready.value && !planUnverified.value && (dirty.value || heldIsolation.value) &&
    hasTarget.value && validMinutes.value && !needsReview.value && planMessage.value !== 'planConflict' &&
    (draft.enabled ? canEnableSchedule.value : !releaseGuard.value || canStart.value))

  function chooseBanks(ids: number[]) {
    const next = sortedIds(ids)
    if (!ready.value || !next.length || next.length > maxProbeBanks || next.some(id => !bankById.value.has(id))) return
    if (!sameIds(next, selectedBankIds.value)) target.value.bank_ids = next
  }

  // Keep the manager's single-bank shortcut, but append instead of replacing
  // a combination, an unavailable selection, or a bank with unsaved edits.
  function chooseBank(id: number) {
    const ids = selectedBankIds.value
    if (!ready.value || !bankById.value.has(id) || ids.includes(id) || ids.length >= maxProbeBanks) return
    target.value.bank_ids = ids.length > 1 || missingBank.value || props.bankDirty ? sortedIds([...ids, id]) : [id]
  }

  // Banks and account details load independently. Only seed a missing default;
  // never silently substitute a different bank for a removed selection.
  watch(() => props.banks, (banks, previous) => {
    // Editing an in-use bank resets its streaks. Deleting one can remove a dormant plan.
    if (previous && planBankIds.value.some(id => previous.find(b => b.id === id)?.revision !== bankById.value.get(id)?.revision)) {
      void load()
    }
    const first = banks?.[0]
    if (!first || defaults.value) return
    if (!manual.bank_ids.length) manual.bank_ids = [first.id]
    if (!draft.bank_ids.length) {
      draft.bank_ids = [first.id]
      initial.value.bank_ids = [first.id]
    }
  })

  watch(draft, () => {
    if (planMessage.value !== 'planConflict') planMessage.value = undefined
  }, { flush: 'sync' })

  // Turning isolation on as the first action also drafts the schedule it needs.
  // Reversing that click must not leave a new recurring charge selected.
  const linkedSchedule = ref(false)
  // A preference is not permission to schedule probes. Keep it apart from
  // the disabled switches, including when toggling a saved schedule off and on.
  let guardOnEnable = false
  function toggleSchedule(enabled: boolean) {
    if (!ready.value || (enabled && !canEnableSchedule.value)) return
    linkedSchedule.value = false
    draft.enabled = enabled
    draft.guard_enabled = enabled && guardOnEnable
  }

  function toggleGuard(enabled: boolean) {
    if (!ready.value || (enabled && !canEnableSchedule.value)) return
    if (enabled && !draft.enabled) {
      linkedSchedule.value = true
      draft.enabled = true
    } else if (!enabled && linkedSchedule.value) {
      linkedSchedule.value = false
      draft.enabled = false
    }
    guardOnEnable = enabled
    draft.guard_enabled = enabled
  }

  function setDraft(saved: ProbePlan | null) {
    linkedSchedule.value = false
    const config = defaults.value
    guardOnEnable = saved?.guard_enabled ?? config?.guard_enabled ?? false
    const fallback = models.value.includes(preferredModel) ? preferredModel : models.value[0]
    const enabled = !!saved?.enabled && !saved.paused_reason && !needsReview.value && !routingStopped.value
    const previous = initial.value.bank_ids
    const first = props.banks?.[0]
    const fallbackIds = previous.length || !first ? previous : [first.id]
    initial.value = {
      bank_ids: saved ? savedIds(saved) : sortedIds(config ? config.bank_ids : fallbackIds),
      model: saved?.model ?? config?.model ?? fallback ?? '',
      minutes: String(saved?.interval_minutes ?? config?.interval_minutes ?? defaultProbeMinutes),
      enabled,
      guard_enabled: enabled && !!saved?.guard_enabled,
      revision: saved?.revision ?? 0
    }
    Object.assign(draft, initial.value, { bank_ids: [...initial.value.bank_ids] })
    planMessage.value = undefined
  }

  function clearScheduleDraft() {
    linkedSchedule.value = false
    draft.enabled = initial.value.enabled = false
    draft.guard_enabled = initial.value.guard_enabled = false
  }

  watch(routingStopped, stopped => {
    if (!stopped) return
    clearScheduleDraft()
    guardOnEnable = plan.value?.guard_enabled ?? defaults.value?.guard_enabled ?? false
    void load()
  })

  function keepResult(result: ProbeRun) {
    if (!details.value) return
    details.value = { ...details.value, history: [result, ...history.value.filter(r => r.id !== result.id)].slice(0, 30) }
    if (needsReview.value) clearScheduleDraft()
  }

  async function load(reset = false, recent?: ProbeRun) {
    if (retired || (pending.value && !(recent && pending.value === 'run'))) return
    // Keep the previous verdict and its plan together until the server
    // reports the new streaks. Do not flash a mixed old-plan/new-run frame.
    if (!recent) pending.value = 'load'
    if (!details.value) loadFailed.value = false
    try {
      const data = await qualityAPI.details(props.accountId)
      if (retired) return
      const first = !details.value
      if (recent && !data.history.some(r => r.id === recent.id)) {
        keepResult(recent)
        planUnverified.value = loadFailed.value = true
        return
      }
      details.value = data
      planUnverified.value = loadFailed.value = false
      runError.value = undefined
      if (needsReview.value) clearScheduleDraft()
      if (first || reset || !dirty.value) setDraft(data.plan)
      else if ((data.plan?.revision ?? 0) !== draft.revision) {
        // Acknowledgement itself advances the revision. Carry edits across
        // that change only if no other admin changed the underlying fields.
        const current = data.plan
        if (reviewSent.value && !needsReview.value && current && !current.enabled && (!current.guard_enabled || current.isolated) &&
          matchesPlan(initial.value) &&
          String(current.interval_minutes) === initial.value.minutes) {
          draft.revision = initial.value.revision = current.revision
          guardOnEnable = current.guard_enabled
          planMessage.value = undefined
        } else planMessage.value = 'planConflict'
      }
      if (!needsReview.value) reviewSent.value = undefined
      if (first) Object.assign(manual, { bank_ids: [...draft.bank_ids], model: draft.model })
    } catch {
      if (retired) return
      loadFailed.value = true
      if (recent) {
        keepResult(recent)
        planUnverified.value = true
      }
    } finally {
      if (!recent) pending.value = undefined
    }
  }

  async function run() {
    if (retired || !canRun.value || !details.value) return
    pending.value = 'run'
    try {
      const result = await qualityAPI.run(props.accountId, { ...poolInput(manual.bank_ids), model: manual.model })
      if (retired) return
      changed()
      if (plan.value && result.status !== 'unknown') await load(false, result)
      else keepResult(result)
    } catch (error) {
      const failure = error as { status?: number; reason?: string }
      if (failure?.reason === 'PROBE_GROUP_EXCLUDED') runError.value = 'groupExcluded'
      else runError.value = failure?.status && [400, 403, 404, 409, 429].includes(failure.status) ? 'runBlocked' : 'runFailed'
      return
    } finally {
      pending.value = undefined
    }
  }

  async function acknowledge(runId: number) {
    // A late click may belong to a row replaced by a refresh. Never retarget it.
    const row = history.value.find(r => r.id === runId)
    if (retired || !row || !canReview(row)) return
    pending.value = 'review'
    try {
      await qualityAPI.acknowledge(props.accountId, runId)
      if (retired) return
      if (row.status === 'unknown') {
        reviewSent.value = runId
        clearScheduleDraft()
      }
      changed()
    } catch {
      runError.value = 'reviewFailed'
      return
    } finally {
      pending.value = undefined
    }
    await load()
  }

  async function savePlan() {
    if (retired || !canSave.value || !details.value) return
    pending.value = 'save'
    const { minutes, bank_ids, ...input } = draft
    try {
      const saved = await qualityAPI.savePlan(props.accountId, {
        ...input, ...poolInput(bank_ids), interval_minutes: Number(minutes), guard_enabled: input.enabled && input.guard_enabled
      })
      if (retired) return
      details.value = { ...details.value, plan: saved }
      setDraft(saved)
      planMessage.value = 'saved'
      changed()
    } catch (error) {
      const failure = error as { status?: number; reason?: string }
      switch (failure?.reason) {
        case 'PROBE_MODEL_INVALID': planMessage.value = 'invalidTextModel'; break
        case 'PROBE_ACCOUNT_UNAVAILABLE': planMessage.value = 'unavailable'; break
        case 'PROBE_GROUP_EXCLUDED': runError.value = 'groupExcluded'; break
        case 'PROBE_BANK_NOT_FOUND': planMessage.value = 'missingBank'; break
        case 'PROBE_BUSY':
        case 'PROBE_UNRESOLVED': runError.value = 'runBlocked'; break
        default: planMessage.value = failure?.status === 409 ? 'planConflict' : 'planFailed'
      }
    } finally {
      pending.value = undefined
    }
  }

  void load()
  return {
    details, pending, loadFailed, planUnverified, runError, planMessage, draft, dirty, target, selectedBankIds,
    missingBank, bankById, planBankIds, chooseBanks, guardApplies, heldIsolation, releaseGuard,
    models, invalidModel, unlistedDefault, validMinutes, plan, history, unresolved, needsReview, inProgress,
    planState, planEnabled, routingStopped, busy, ready, canEnableSchedule, canRun, canReview, canSave,
    chooseBank, load, run, acknowledge, savePlan,
    linkedSchedule, toggleSchedule, toggleGuard
  }
}
