import type { Direction, Receipt, Transfer } from './api'

// Keep an ambiguous transfer immutable. A password is supplied only at submission.
export function transferAttempt(action: Direction, amount: number, note: string, ref_id: string = crypto.randomUUID()) {
  return {
    action, amount, note, ref_id,
    payload: (password: string): Transfer => ({ amount, note, ref_id, password }),
  }
}

export type PendingTransfer = Pick<Transfer, 'ref_id' | 'amount'> & {
  action: Direction
  noteHash?: string
  retried?: true
}

export function validReceipt(receipt: Receipt, replay = false) {
  return Number.isFinite(receipt?.team_balance) && Number.isFinite(receipt?.user_balance) &&
    typeof receipt?.idempotent_replay === 'boolean' && (!replay || receipt.idempotent_replay)
}

// Never persist free text. The server can look up a receipt without a note.
// A manual resubmission must reproduce the original note, including after reload.
export async function noteHash(id: string, note: string) {
  if (!note) return undefined
  const bytes = new TextEncoder().encode(id + ':' + note)
  const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))
  return Array.from(hash, byte => byte.toString(16).padStart(2, '0')).join('')
}

export function transferJournal(account: number, team: number) {
  const key = 'sources.teamTransfer.v1.' + account + '.' + team

  function read(): PendingTransfer | undefined {
    const raw = localStorage.getItem(key)
    if (raw === null) return
    const value = JSON.parse(raw)
    if (!value || !['deposit', 'withdraw'].includes(value.action) ||
      !Number.isFinite(value.amount) || value.amount <= 0 ||
      typeof value.ref_id !== 'string' || !/^[a-f0-9-]{36}$/i.test(value.ref_id) ||
      (value.noteHash !== undefined && !/^[a-f0-9]{64}$/.test(value.noteHash))) {
      throw new Error('Invalid pending transfer')
    }
    return value
  }

  // Claim the reference before dispatch. Never overwrite a pending reference
  // from a different tab, or remove it on a late response to an older request.
  function claim(record: PendingTransfer, retry: boolean, resumingChallenge = false) {
    const current = read()
    const { ref_id, action, amount, noteHash } = record
    if (retry) {
      if (current?.ref_id !== record.ref_id || current.action !== record.action ||
        current.amount !== record.amount || current.noteHash !== record.noteHash) return false
      // A different tab may explicitly retry a prior 404 while the original
      // tab is waiting for step-up. Cancelling that challenge no longer proves
      // that the operation was never submitted.
      if (!resumingChallenge && !current.retried) {
        localStorage.setItem(key, JSON.stringify({ ref_id, action, amount, noteHash, retried: true }))
      }
      return true
    }
    if (current) return false
    localStorage.setItem(key, JSON.stringify({ ref_id, action, amount, noteHash }))
    return read()?.ref_id === ref_id
  }
  function clear(refId: string, onlyFresh = false) {
    const entry = read()
    if (entry?.ref_id === refId && !(onlyFresh && entry.retried)) localStorage.removeItem(key)
  }
  async function exclusive<T>(work: () => Promise<T>) {
    if (!navigator.locks) return work()
    return navigator.locks.request(key, { ifAvailable: true }, lock => {
      if (!lock) throw { reason: 'TEAM_TRANSFER_PENDING' }
      return work()
    })
  }
  return { read, claim, clear, key, exclusive }
}

export function uncertain(error: unknown) {
  const status = (error as {status?: number})?.status
  return !status || status === 408 || status >= 500
}
