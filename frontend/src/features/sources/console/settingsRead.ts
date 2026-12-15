import { provide, type InjectionKey } from 'vue'
import type { SystemSettings } from '@/api/admin/settings'

type SettingsReader = () => Promise<SystemSettings>
export const settingsReaderKey: InjectionKey<SettingsReader> = Symbol('settingsReader')

// Only the sidebar and its containing settings page share the cold read. Never
// retain a complete settings payload on the store or across page instances.
export function provideSettingsReader(read: SettingsReader): SettingsReader {
  let pending: ReturnType<SettingsReader> | undefined
  function current() {
    pending ??= read().finally(() => { pending = undefined })
    return pending
  }
  provide(settingsReaderKey, current)
  return current
}
