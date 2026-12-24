import {
  qualityAPI, type ProbeBatchInput, type ProbeBatchPreview, type ProbeBatchSummary, type ProbeExistingAction, type ProbeGroupScope
} from './api'

// The per-transaction size is deliberately independent of the visible table
// page size. Neither is a cap on the selection or on the cost summary.
export const probeBatchSize = 10_000

type Batch = { input: ProbeBatchInput; result: ProbeBatchPreview }
export type ProbeReview = { input: ProbeBatchInput; result: ProbeBatchSummary; batches: Batch[] }

export function changesInterval(action: ProbeExistingAction = 'interval') {
  return action === 'interval' || action === 'replace'
}

export function probeRunsPerDay(minutes: number) {
  return Math.ceil(1440 / minutes)
}

function validIDs(ids: number[]) {
  return ids.length > 0 && ids.every(id => Number.isSafeInteger(id) && id > 0) && new Set(ids).size === ids.length
}

// A fresh review starts at the beginning of exactly one scope. Only the
// preview loop may introduce a cursor, and only the server resolves members.
function validScope({ all_openai, account_ids, group_ids, after_account_id }: ProbeBatchInput) {
  if (after_account_id !== undefined) return false
  if (all_openai) return !account_ids.length && group_ids === undefined
  if (group_ids !== undefined) return !account_ids.length && validIDs(group_ids)
  return validIDs(account_ids)
}

function usesCursor(input: ProbeBatchInput) {
  return input.all_openai || input.group_ids !== undefined
}

export function sameGroupScope(expected: ProbeGroupScope, current?: ProbeGroupScope) {
  return current?.scope_id === expected.scope_id && current.account_count === expected.account_count &&
    current.groups.length === expected.groups.length && expected.groups.every((group, i) =>
      group.id === current.groups[i].id && group.name === current.groups[i].name)
}

function matchesGroups(ids: number[], scope: ProbeGroupScope) {
  if (typeof scope.scope_id !== 'string' || !scope.scope_id.trim() ||
      !Number.isSafeInteger(scope.account_count) || scope.account_count < 0 ||
      !Array.isArray(scope.groups) || scope.groups.length !== ids.length) return false
  const wanted = new Set(ids)
  return scope.groups.every(group => wanted.delete(group.id) && typeof group.name === 'string' && group.name.trim())
}

function validBatch({ input, result }: Batch) {
  const { items, creates, updates, skips, daily_runs, change_id, next_after_id } = result
  if (items.length > probeBatchSize || !items.every(item => Number.isSafeInteger(item.account_id) && item.account_id > 0)) return false
  if (usesCursor(input)) {
    // The server owns ordering and cursor selection. Never follow a repeated,
    // backwards or unbound cursor, or accept an incomplete continuation.
    if (input.after_account_id && !items.length) return false
    if (items.some((item, i) => item.account_id <= (i ? items[i - 1].account_id : input.after_account_id ?? 0))) return false
    if (next_after_id != null && (items.length !== probeBatchSize || next_after_id !== items.at(-1)?.account_id)) return false
  } else {
    const ids = new Set(items.map(item => item.account_id))
    if (next_after_id != null || ids.size !== items.length || ids.size !== input.account_ids.length ||
      !input.account_ids.every(id => ids.has(id))) return false
  }
  const action = input.existing_action ?? 'interval'
  const changeMinutes = changesInterval(action)
  let expectedRuns = 0
  let created = 0
  let updated = 0
  for (const item of items) {
    if (item.action === 'skip') continue
    if (item.reason || typeof item.enabled !== 'boolean') return false
    if (item.action === 'create') {
      if (!input.create_missing || !changeMinutes || !item.enabled) return false
      created++
    } else if (item.action === 'update') {
      if (item.existing_action && item.existing_action !== action) return false
      if (!Number.isInteger(item.interval_minutes) || item.interval_minutes < 3 || item.interval_minutes > 1440) return false
      // Only the legacy interval update can also target a disabled schedule.
      if (action !== 'interval' && item.enabled !== (action !== 'disable')) return false
      updated++
    } else return false
    if (item.enabled) expectedRuns += probeRunsPerDay(changeMinutes ? input.interval_minutes : item.interval_minutes)
  }
  // A placeholder wire interval must never be approved as the cost of a
  // switch-only operation. Keep the server's total bound to the visible rows.
  return Number.isSafeInteger(daily_runs) && daily_runs >= 0 && daily_runs === expectedRuns &&
    creates === created && updates === updated && skips === items.length - created - updated &&
    (!(creates || updates) || !!change_id?.trim())
}

// Freeze all parts before requesting a single approval. An edit or a closed
// dialog retires the read and prevents fetching or publishing any more pages.
export async function previewProbeBatches(input: ProbeBatchInput, active: () => boolean, progress: (n: number) => void) {
  if (!validScope(input) || (input.create_missing && !changesInterval(input.existing_action))) {
    throw new Error('Invalid probe batch scope')
  }
  const batches: Batch[] = []
  const result: ProbeBatchSummary = { items: [], creates: 0, updates: 0, skips: 0, daily_runs: 0 }
  let after: number | undefined
  do {
    const start = result.items.length
    const page: ProbeBatchInput = { ...input, account_ids: input.account_ids.slice(start, start + probeBatchSize) }
    if (after) page.after_account_id = after
    progress(batches.length + 1)
    const part = await qualityAPI.previewPlans(page)
    if (!active()) return
    const batch = { input: page, result: part }
    if (!validBatch(batch)) throw new Error('Invalid probe batch preview')
    if (input.group_ids) {
      const scope = part.group_scope
      // Strict cursor ordering above guarantees that each counted member is
      // unique across the whole review, not just within a single page.
      const seen = start + part.items.length
      if (!scope || !matchesGroups(input.group_ids, scope) ||
          (result.group_scope && !sameGroupScope(result.group_scope, scope)) ||
          (part.next_after_id != null ? seen >= scope.account_count : seen !== scope.account_count)) {
        throw new Error('Invalid probe group scope')
      }
      result.group_scope ??= scope
    } else if (part.group_scope != null) throw new Error('Unexpected probe group scope')
    batches.push(batch)
    result.items.push(...part.items)
    result.creates += part.creates
    result.updates += part.updates
    result.skips += part.skips
    result.daily_runs += part.daily_runs
    after = part.next_after_id
  } while (usesCursor(input) ? after : result.items.length < input.account_ids.length)
  return { input, result, batches }
}
