import { onScopeDispose, shallowRef } from 'vue'
import { useClipboard } from '@/composables/useClipboard'

// Only the latest copy should show feedback, even when writes finish out of order.
export function useKeyCopy<Id extends number | string>(duration: number) {
  const { copyToClipboard } = useClipboard()
  const copied = shallowRef<Id | null>(null)
  let timer: ReturnType<typeof setTimeout> | undefined
  let sequence = 0

  function clear() {
    sequence++
    clearTimeout(timer)
    copied.value = null
  }

  async function copy(text: string, id: Id, message: string) {
    clear()
    const request = sequence
    const success = await copyToClipboard(text, message)
    if (!success || request !== sequence) return
    copied.value = id
    timer = setTimeout(clear, duration)
  }

  onScopeDispose(clear)
  return { copied, copy, clear }
}
