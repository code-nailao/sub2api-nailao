const pendingUpdates = new Map<number, Promise<unknown>>()

// The native account update reads and rewrites the whole row. Send the next
// update from this client only after the previous response has settled.
export function enqueueAccountUpdate<T>(id: number, send: () => Promise<T>): Promise<T> {
  const current = (pendingUpdates.get(id) ?? Promise.resolve()).then(send, send)
  pendingUpdates.set(id, current)

  const clearIfLast = () => {
    if (pendingUpdates.get(id) === current) pendingUpdates.delete(id)
  }
  void current.then(clearIfLast, clearIfLast)
  return current
}

// Callers of each update own its error. A reader only needs to wait until all
// writes queued for this account have settled, including any added meanwhile.
export async function drainAccountUpdates(id: number): Promise<void> {
  let pending = pendingUpdates.get(id)
  while (pending) {
    await pending.then(() => undefined, () => undefined)
    pending = pendingUpdates.get(id)
  }
}
