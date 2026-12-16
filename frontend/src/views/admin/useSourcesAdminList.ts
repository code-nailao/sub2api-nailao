import { onScopeDispose, ref } from 'vue'

interface AdminListOptions<T> {
  request: (signal: AbortSignal) => Promise<T>
  apply: (result: T) => void
  onError?: (error: unknown) => void
}

// A superseded read must not replace newer rows or show an obsolete retry prompt.
// Some list endpoints do not support cancellation, so also check after awaiting them.
export function useSourcesAdminList<T>({ request, apply, onError }: AdminListOptions<T>) {
  const loading = ref(false)
  const failed = ref(false)
  let current: AbortController | undefined
  let disposed = false

  function cancel() {
    current?.abort()
    current = undefined
    failed.value = false
    loading.value = false
  }

  async function load() {
    if (disposed) return
    current?.abort()
    const controller = new AbortController()
    current = controller
    loading.value = true
    failed.value = false
    try {
      const result = await request(controller.signal)
      if (!controller.signal.aborted) apply(result)
    } catch (error) {
      const cause = error as { name?: string; code?: string } | null
      if (controller.signal.aborted || cause?.name === 'AbortError' ||
        cause?.name === 'CanceledError' || cause?.code === 'ERR_CANCELED') return
      failed.value = true
      onError?.(error)
    } finally {
      if (current === controller) {
        current = undefined
        loading.value = false
      }
    }
  }

  onScopeDispose(() => {
    disposed = true
    cancel()
  })
  return { loading, failed, load, cancel }
}
