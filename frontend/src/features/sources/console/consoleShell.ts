import type { InjectionKey, ShallowRef } from 'vue'
import type { RouteLocationNormalizedLoaded } from 'vue-router'
import type { adminOverviewKey } from './adminMetrics'

export function isConsoleLayoutRoute(
  route: Pick<RouteLocationNormalizedLoaded, 'name' | 'meta' | 'path' | 'query'>,
  authenticated: boolean,
) {
  if (!authenticated || route.name === 'MCPOAuthAuthorize') return false
  if (route.meta.requiresAuth === true) return true
  return (route.name === 'ModelPlaza' || route.path === '/model-plaza') && route.query.embedded === '1'
}

export type ConsoleMode = 'default' | 'studio' | 'studio-standalone'

// The view still owns its layout mode, width and page-scoped data providers.
// Only its AppLayout registers here. Never put page state in a shared store.
type Provided<T> = T extends InjectionKey<infer V> ? V : never
export interface ConsolePage {
  readonly mode: ConsoleMode
  readonly attrs: Record<string, unknown>
  readonly overview?: Provided<typeof adminOverviewKey>
}

export const consolePageKey: InjectionKey<ShallowRef<ConsolePage | undefined>> = Symbol('consolePage')
