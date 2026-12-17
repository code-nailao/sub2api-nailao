import { computed, inject, provide, ref, watch, type ComputedRef, type InjectionKey } from 'vue'
import { useAppStore } from '@/stores/app'
import type { SupportMode } from '@/types'

interface SupportAccess {
  mode: ComputedRef<SupportMode>
  handleAccessError: (error: unknown) => boolean
}

const accessKey: InjectionKey<SupportAccess> = Symbol('supportAccess')

// A tab can outlive the settings it loaded. Apply an explicit denial to this page
// immediately, even if refreshing the site settings fails. Never replay the request.
export function provideSupportAccess(
  feature: 'TICKET' | 'INVOICE', setting: ComputedRef<SupportMode>, admin: ComputedRef<boolean>
) {
  const app = useAppStore()
  const denied = ref<'paused' | 'disabled'>()
  watch(setting, () => { denied.value = undefined })
  const mode = computed(() => {
    if (admin.value) return 'enabled'
    return setting.value === 'disabled' ? 'disabled' : denied.value ?? setting.value
  })
  function handleAccessError(error: unknown) {
    const failure = error as { status?: number; reason?: string } | null
    if (admin.value || failure?.status !== 403) return false
    if (failure.reason === `${feature}_DISABLED`) denied.value = 'disabled'
    else if (failure.reason === `${feature}_PAUSED`) denied.value ??= 'paused'
    else {
      // Attachment responses can be blobs without a JSON reason.
      if (!failure.reason) void app.fetchPublicSettings(true)
      return false
    }
    void app.fetchPublicSettings(true)
    return true
  }
  provide(accessKey, { mode, handleAccessError })
  return mode
}

// File components can also be mounted outside the page, e.g. in the notification dialog.
export function useSupportAccess() {
  return inject(accessKey, { mode: computed(() => 'enabled' as const), handleAccessError: () => false })
}
