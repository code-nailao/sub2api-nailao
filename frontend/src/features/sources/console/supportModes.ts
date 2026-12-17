import { computed } from 'vue'
import { useAppStore } from '@/stores/app'
import type { PublicSettings, SupportMode } from '@/types'
import type { RouteMeta } from 'vue-router'

export function useSupportModes() {
  const app = useAppStore()
  return {
    invoiceMode: computed<SupportMode>(() => app.cachedPublicSettings?.invoice_mode ?? 'enabled'),
    ticketMode: computed<SupportMode>(() => app.cachedPublicSettings?.ticket_mode ?? 'enabled'),
  }
}

// Only personal routes carry this metadata. Staff must be able to finish pending work.
export function supportRedirect(meta: RouteMeta, settings?: PublicSettings | null, dashboard = '/dashboard') {
  if (!meta.supportMode || !settings) return
  const mode = settings[meta.supportMode]
  if (mode === 'disabled') return dashboard
  if (mode === 'paused') return meta.pausedDestination
}
