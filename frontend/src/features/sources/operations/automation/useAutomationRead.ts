import { onBeforeUnmount, ref, shallowRef } from 'vue'

export function useAutomationRead<T>() {
  const data = shallowRef<T>()
  const loading = ref(false)
  const failed = ref(false)
  let current: AbortController | undefined

  function cancel() {
    current?.abort()
    current = undefined
    loading.value = false
  }

  async function load(read: (signal: AbortSignal) => Promise<T>) {
    cancel()
    const controller = new AbortController()
    current = controller
    loading.value = true
    failed.value = false
    data.value = undefined
    try {
      const result = await read(controller.signal)
      if (current === controller) data.value = result
    } catch {
      if (current === controller) failed.value = true
    } finally {
      if (current === controller) loading.value = false
    }
  }

  onBeforeUnmount(cancel)
  return { data, loading, failed, load }
}

export function optionalAccountID(value: string) {
  if (!value.trim()) return undefined
  if (!/^\d+$/.test(value.trim())) return null
  const id = Number(value)
  return Number.isSafeInteger(id) && id > 0 ? id : null
}
