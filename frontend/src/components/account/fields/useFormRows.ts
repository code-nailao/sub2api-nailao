import { toRaw, type Ref } from 'vue'

// Key by row, never by position or editable text. An immutable edit inherits its
// previous key so typing, IME composition and moving a row keep the same input.
export function useFormRows<T extends object>(rows: Ref<T[]>) {
  const keys = new WeakMap<T, number>()
  let nextKey = 0

  function keyFor(row: T): number {
    const raw = toRaw(row)
    const key = keys.get(raw)
    if (key !== undefined) return key
    keys.set(raw, ++nextKey)
    return nextKey
  }

  function patchRow(index: number, patch: Partial<T>) {
    const next = [...rows.value]
    const row = next[index]
    next[index] = { ...row, ...patch }
    keys.set(next[index], keyFor(row))
    rows.value = next
  }

  function removeRow(index: number) {
    rows.value = rows.value.filter((_, i) => i !== index)
  }

  return { keyFor, patchRow, removeRow }
}
