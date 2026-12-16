import { computed, ref, shallowRef, watch } from 'vue'
import type { TicketCategory, TicketUpload } from '@/api/tickets'

export const fieldLimits = { contact: 128, occurred_at: 16, model: 128, request_id: 128, error_code: 64, order_no: 128 }
export type TicketField = keyof typeof fieldLimits

export function ticketFields(category: TicketCategory | ''): TicketField[] {
  switch (category) {
    case 'api': return ['contact', 'occurred_at', 'model', 'request_id', 'error_code']
    case 'billing': return ['contact', 'occurred_at', 'order_no']
    default: return ['contact']
  }
}

// The server counts Unicode code points, including a single character for a surrogate pair.
export const characters = (value: string) => Array.from(value).length

export function useTicketUpload(payload: () => unknown) {
  const files = ref<File[]>([])
  const progress = ref<number | null>(null)
  const previous = shallowRef<{ body: string; files: File[]; id: string; error: unknown }>()
  watch(files, selected => {
    // Release removed images even when the user continues with a text-only reply.
    if (previous.value?.files.some(file => !selected.includes(file))) previous.value = undefined
  })
  const retry = computed(() => {
    const last = previous.value
    // File objects are immutable. A replacement can have exactly the same name, size and date.
    return last && last.files.length === files.value.length &&
      last.files.every((file, index) => file === files.value[index]) && last.body === JSON.stringify(payload())
      ? last : undefined
  })

  function reset() {
    files.value = []
    progress.value = null
    previous.value = undefined
  }

  async function submit<T>(signal: AbortSignal, send: (upload?: TicketUpload) => Promise<T>) {
    if (!files.value.length) return send()
    const body = JSON.stringify(payload())
    const snapshot = files.value.slice()
    const id = retry.value?.id ?? crypto.randomUUID()
    let pending = true
    progress.value = 0
    try {
      const result = await send({
        files: snapshot, clientId: id, signal,
        onProgress: percent => {
          if (pending && !signal.aborted) progress.value = percent
        }
      })
      if (!signal.aborted) reset()
      return result
    } catch (error) {
      if (!signal.aborted) previous.value = { body, files: snapshot, id, error }
      throw error
    } finally {
      pending = false
      if (!signal.aborted) progress.value = null
    }
  }

  return { files, progress, retry, submit, reset }
}
