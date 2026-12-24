import { qualityAPI, type ProbeBatchInput, type ProbeBatchPreview, type ProbeBatchSummary } from './api'

// The per-transaction size is deliberately independent of the visible table
// page size. Neither is a cap on the selection or on the cost summary.
export const probeBatchSize = 10_000

type Batch = { input: ProbeBatchInput; result: ProbeBatchPreview }
export type ProbeReview = { input: ProbeBatchInput; result: ProbeBatchSummary; batches: Batch[] }

function validBatch({ input, result }: Batch) {
  const { items, creates, updates, skips, daily_runs, change_id, next_after_id } = result
  if (items.length > probeBatchSize || !items.every(item => Number.isSafeInteger(item.account_id) && item.account_id > 0)) return false
  if (input.all_openai) {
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
  return Number.isSafeInteger(daily_runs) && daily_runs >= 0 &&
    creates + updates + skips === items.length &&
    creates === items.filter(row => row.action === 'create').length &&
    updates === items.filter(row => row.action === 'update').length &&
    skips === items.filter(row => row.action === 'skip').length &&
    (!creates || input.create_missing) && (!(creates || updates) || !!change_id?.trim())
}

// Freeze all parts before requesting a single approval. An edit or a closed
// dialog retires the read and prevents fetching or publishing any more pages.
export async function previewProbeBatches(input: ProbeBatchInput, active: () => boolean, progress: (n: number) => void) {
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
    batches.push(batch)
    result.items.push(...part.items)
    result.creates += part.creates
    result.updates += part.updates
    result.skips += part.skips
    result.daily_runs += part.daily_runs
    after = part.next_after_id
  } while (input.all_openai ? after : result.items.length < input.account_ids.length)
  return { input, result, batches }
}
